package app

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func (e *sendEnv) exec(q string, args ...any) {
	e.t.Helper()
	r, err := e.a.Store.DB.ExecContext(e.t.Context(), q, args...)
	if err != nil {
		e.t.Fatal(err)
	}
	if n, _ := r.RowsAffected(); n != 1 {
		e.t.Fatalf("%d rows: %s", n, q)
	}
}

// again is the next server over the same data.
func (e *sendEnv) again() {
	e.t.Helper()
	if err := e.a.Close(); err != nil {
		e.t.Fatal(err)
	}
	cfg := e.a.Config
	a, err := Build(context.Background(), config.Config{DataDir: cfg.DataDir, Listen: cfg.Listen}, cfg.DatabasePath(), store.NopLogger(), WithScripts(runnertest.New(e.t)), withQuickPhone, func(a *App) { a.telephony = []telephony.Provider{e.sms} })
	if err != nil {
		e.t.Fatal(err)
	}
	e.a = a
}

func (e *sendEnv) outcome(id string) string {
	e.t.Helper()
	it := e.card(id)
	if it.Result == nil {
		return ""
	}
	return it.Result.State + ": " + it.Result.Reason
}

func TestTheNextServerSaysWhatBecameOfAllowedMails(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.box = newPostBox(t, e.a, sendsNowhere())
	e.limit(sendlimits.Mail, "0")
	cards := map[string]string{}
	for _, status := range []string{mail.OutboxUnsure, mail.OutboxPending, mail.OutboxSent, "waiting"} {
		if _, err := e.a.mailTools(nil).Send(t.Context(), builtinAgent, toolbox.Letter{To: []string{status + "@example.net"}, Subject: "Dinner", Text: "Hello"}); err != nil {
			t.Fatal(err)
		}
		for _, it := range e.waiting() {
			if strings.HasPrefix(it.To, status) {
				cards[status] = it.ID
			}
		}
		if status != "waiting" {
			e.exec(`UPDATE inbox_items SET status = 'allowed' WHERE id = ?`, cards[status])
			e.exec(`UPDATE mail_outbox SET status = ? WHERE approval = ?`, status, cards[status])
		}
	}
	e.again()
	for status, want := range map[string]string{
		mail.OutboxUnsure:  "failed: The mail server did not confirm it, so it may have been sent.",
		mail.OutboxPending: "failed: Popcan stopped before it was sent.",
		mail.OutboxSent:    "done: ",
		"waiting":          "",
	} {
		if got := e.outcome(cards[status]); got != want {
			t.Errorf("%s: %q", status, got)
		}
	}
	told := e.texts()
	for _, want := range []string{
		"A mail you allowed may have been sent: To unsure@example.net. Subject: Dinner\n",
		"A mail you allowed was not sent: To pending@example.net. Subject: Dinner\n",
	} {
		if !strings.Contains(told, want) {
			t.Errorf("not told %q in %q", want, told)
		}
	}
	if n := e.count("mail_outbox WHERE status = 'pending'"); len(e.cards()) != 2 || n != 1 {
		t.Fatal(told, n)
	}
	e.again()
	if e.texts() != told {
		t.Fatal("told twice", e.texts())
	}
}

func TestTheNextServerSaysThatAnAllowedSMSMayHaveBeenSent(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	_, token, err := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.limit(sendlimits.SMS, "0")
	e.asksToText(token, "+15550142", "one")
	cut := e.waiting()[0].ID
	e.exec(`UPDATE inbox_items SET status = 'allowed' WHERE id = ?`, cut)
	e.asksToText(token, "+15550143", "two")
	e.again()
	if got := e.outcome(cut); got != "failed: The provider did not confirm it, so it may have been sent." {
		t.Fatal(got)
	}
	l := e.cards()
	if len(l) != 1 || l[0].Title != "An SMS you allowed may have been sent" || l[0].Conversation == "" {
		t.Fatalf("%+v", l)
	}
	d, err := e.a.Surfaces.Numbers.Thread(t.Context(), numbers.Viewer{Owner: true}, l[0].Conversation)
	if err != nil || len(d.Messages) != 1 || d.Messages[0].Text != "one" || d.Messages[0].Status != numbers.StatusUnsure {
		t.Fatalf("%+v %v", d, err)
	}
	if n := e.count("tel_pending"); n != 1 || len(e.waiting()) != 1 || len(e.sms.all()) != 0 {
		t.Fatal(n, e.waiting(), e.sms.all())
	}
}

func TestAMessageOfARunLeavesATraceWhileItIsOnItsWay(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.limit(sendlimits.SMS, "0")
	var untold atomic.Int32
	e.sms.during = func() {
		if rows, err := e.a.Store.Q.TelPendingUntold(context.Background()); err == nil {
			untold.Store(int32(len(rows))) //nolint:gosec // one row
		}
	}
	r := e.run(t.Context(), "text", map[string]any{"texts": []string{"a"}}, "")
	e.answer(inbox.AllowOnce)
	if r = e.settled(r.ID); r.Status != runs.StatusDone || untold.Load() != 1 || e.count("tel_pending") != 0 {
		t.Fatalf("%+v, %d while it was sent", r, untold.Load())
	}
}

func TestAnAnswerCutOffWhileSendingIsStillTold(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	_, token, err := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.limit(sendlimits.SMS, "0")
	for _, c := range []struct {
		fail error
		want string
		told string
	}{
		{nil, "done: ", ""},
		{telephony.ErrUnsure, "failed: The provider did not confirm it, so it may have been sent.", "An SMS you allowed may have been sent: To +15550142 from +15550100. The provider did not confirm it, so it may have been sent."},
	} {
		e.asksToText(token, "+15550142", "one")
		it := e.waiting()[0]
		ctx, cancel := context.WithCancel(t.Context())
		e.sms.fail(c.fail)
		e.sms.during = cancel
		if err := e.a.Surfaces.Inbox.Decide(ctx, it.ID, it.Nonce, inbox.AllowOnce); err != nil {
			t.Fatal(err)
		}
		if got := e.outcome(it.ID); got != c.want || e.texts() != c.told || e.count("tel_pending") != 0 {
			t.Fatalf("%q %q", got, e.texts())
		}
	}
}

func TestAYesCutOffBeforeTheSendingLeavesNothingWaiting(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.box = newPostBox(t, e.a, sendsNowhere())
	_, token, err := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.limit(sendlimits.SMS, "0")
	e.limit(sendlimits.Mail, "0")
	e.asksToText(token, "+15550142", "one")
	if _, err := e.a.mailTools(nil).Send(t.Context(), builtinAgent, toolbox.Letter{To: []string{"alex@example.net"}, Subject: "Dinner", Text: "Hello"}); err != nil {
		t.Fatal(err)
	}
	cut, cancel := context.WithCancel(t.Context())
	cancel()
	for _, it := range e.waiting() {
		var asker, ref string
		if err := e.a.Store.DB.QueryRowContext(t.Context(), `UPDATE inbox_items SET status = 'allowed' WHERE id = ? RETURNING asker, ref`, it.ID).Scan(&asker, &ref); err != nil {
			t.Fatal(err)
		}
		if asker == mail.ApprovalAsker {
			if err := e.a.Surfaces.Mail.Resolved(cut, ref, true); err == nil {
				t.Error("a mail that was cut off counts as sent")
			}
			continue
		}
		if err := e.a.Surfaces.Numbers.Resolved(cut, inbox.Resolution{ItemID: it.ID, Ref: ref, Kind: inbox.KindApproval, Decision: inbox.AllowOnce}); err != nil {
			t.Error(err)
		}
		if got := e.outcome(it.ID); !strings.HasPrefix(got, "failed: ") {
			t.Error(got)
		}
	}
	if n, m := e.count("tel_pending"), e.count("mail_outbox WHERE status = 'failed'"); n != 0 || m != 1 || len(e.sms.all()) != 0 {
		t.Fatal(n, m, e.sms.all())
	}
}

func TestLongRequestsDoNotHoldTheServer(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		most  time.Duration
		waits func(r *http.Request, free chan struct{})
	}{
		"ends when it is told to": {requestsEnd, func(r *http.Request, _ chan struct{}) { <-r.Context().Done() }},
		"never ends":              {requestsEnd + 2*time.Second, func(_ *http.Request, free chan struct{}) { <-free }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newSignInEnv(t)
			open, free := make(chan struct{}), make(chan struct{})
			defer close(free)
			e.a.API.Mux.HandleFunc("GET /api/v1/test-long", func(_ http.ResponseWriter, r *http.Request) {
				close(open)
				c.waits(r, free)
			})
			ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := ln.Addr().String()
			_ = ln.Close()
			e.a.Config.Listen, e.a.Config.AppLinkOff = addr, true
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			ended := make(chan error, 1)
			go func() { ended <- e.a.Serve(ctx) }()
			go func() {
				for t.Context().Err() == nil {
					req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/api/v1/test-long", nil)
					if res, err := http.DefaultClient.Do(req); err == nil {
						_ = res.Body.Close()
						return
					}
					select {
					case <-open:
						return
					case <-time.After(10 * time.Millisecond):
					}
				}
			}()
			select {
			case <-open:
			case <-time.After(20 * time.Second):
				t.Fatal("the request did not come")
			}
			began := time.Now()
			stop()
			if err := <-ended; err != nil || time.Since(began) > c.most {
				t.Fatalf("the server waited %s: %v", time.Since(began), err)
			}
		})
	}
}
