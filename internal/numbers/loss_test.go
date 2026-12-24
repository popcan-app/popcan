package numbers

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/popcan-app/popcan/internal/telephony/twilio"
)

func (e *testEnv) exec(t *testing.T, q string) {
	t.Helper()
	if _, err := e.a.Store.DB.ExecContext(context.Background(), q); err != nil {
		t.Fatal(err)
	}
}

func TestAnSMSThatIsNotStoredIsSentAgain(t *testing.T) {
	for _, c := range []struct{ name, breaks, mends string }{
		{"the message", `CREATE TRIGGER refuse BEFORE INSERT ON tel_messages BEGIN SELECT RAISE(ABORT, 'disk'); END`, `DROP TRIGGER refuse`},
		{"the line", `ALTER TABLE tel_lines RENAME COLUMN number TO gone`, `ALTER TABLE tel_lines RENAME COLUMN gone TO number`},
		{"the block list", `ALTER TABLE tel_blocked RENAME TO gone`, `ALTER TABLE gone RENAME TO tel_blocked`},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t)
			acc, _ := connectTwilio(t, e)
			form := url.Values{"MessageSid": {"SM1"}, "AccountSid": {twSID}, "From": {"+15550142"}, "To": {"+15550101"}, "Body": {"Your code is 739204"}}
			sig := http.Header{"X-Twilio-Signature": {twilio.Signature(twToken, "https://popcan.example.com"+acc.HookPath, form)}}
			e.exec(t, c.breaks)
			if code, _ := e.postHook(t, acc.HookPath, form, sig); code != http.StatusServiceUnavailable {
				t.Fatalf("a lost SMS was answered with %d", code)
			}
			e.exec(t, c.mends)
			for range 2 {
				if code, _ := e.postHook(t, acc.HookPath, form, sig); code != http.StatusOK {
					t.Fatalf("answered %d", code)
				}
			}
			if len(e.news) != 1 || e.news[0].Code != "739204" || e.svc.Unread(context.Background()) != 1 {
				t.Fatalf("arrived %d times, unread %d", len(e.news), e.svc.Unread(context.Background()))
			}
		})
	}
}

func TestAPollStaysAtAnSMSItCouldNotStore(t *testing.T) {
	e := setup(t)
	_, line := connectTwilio(t, e)
	ctx := context.Background()
	e.fake.mu.Lock()
	e.fake.inbox = []map[string]string{{"sid": "SM1", "from": "+15550142", "to": "+15550101", "body": "hi", "direction": "inbound", "date_sent": clock.UTC().Format("Mon, 02 Jan 2006 15:04:05 -0700")}}
	e.fake.mu.Unlock()
	e.exec(t, `CREATE TRIGGER refuse BEFORE INSERT ON tel_messages BEGIN SELECT RAISE(ABORT, 'disk'); END`)
	e.svc.PollAll(ctx)
	if l, _ := e.svc.line(ctx, line.ID); l.PolledAt != 0 {
		t.Fatalf("moved on to %d", l.PolledAt)
	}
	e.exec(t, `DROP TRIGGER refuse`)
	e.svc.PollAll(ctx)
	if l, _ := e.svc.line(ctx, line.ID); l.PolledAt != clock.Unix() || len(e.news) != 1 {
		t.Fatalf("polled at %d, %d messages", l.PolledAt, len(e.news))
	}
}

func TestAnSMSWithAnUnknownOutcomeStaysCounted(t *testing.T) {
	e := setup(t)
	_, line := connectTwilio(t, e)
	ctx := context.Background()
	e.ownerSend(t, line.ID, "+15550142")
	send := func(status int) error {
		e.fake.mu.Lock()
		e.fake.failStatus = status
		e.fake.mu.Unlock()
		_, err := e.svc.Send(ctx, ownerView, SmsSendInput{Line: line.ID, To: "+15550142", Text: "x"})
		return err
	}
	if err := send(http.StatusBadRequest); !errors.Is(err, ErrSend) || len(e.spendRows(t)) != 1 {
		t.Fatalf("a refused SMS: %v, %+v", err, e.spendRows(t))
	}
	if err := send(http.StatusBadGateway); !errors.Is(err, ErrUnsure) {
		t.Fatal(err)
	}
	if r := e.spendRows(t); len(r) != 2 || r[1].Cost != 7_900 || r[1].Currency != "USD" || r[1].Estimated != 1 {
		t.Fatalf("%+v", r)
	}
	e.set.set(KeyStopAtMessages, "2")
	if !e.svc.paused(ctx) {
		t.Fatal("the limit does not see it")
	}
}
