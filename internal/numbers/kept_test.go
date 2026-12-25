package numbers

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
)

func TestSMSOfABlockedNumberIsPutAside(t *testing.T) {
	e := setup(t)
	acc, line := connectTwilio(t, e)
	ctx := t.Context()
	if err := e.svc.Block(ctx, "+15550188", true); err != nil {
		t.Fatal(err)
	}
	e.twilioIn(t, acc, "SM40", "+15550188", "Your code is 482913")
	e.twilioIn(t, acc, "SM40", "+15550188", "Your code is 482913")
	if e.svc.Unread(ctx) != 0 || len(e.news) != 0 {
		t.Fatalf("unread %d, news %v", e.svc.Unread(ctx), e.news)
	}
	th, err := e.a.Store.Q.TelThreadByPeer(ctx, db.TelThreadByPeerParams{LineID: line.ID, Peer: "+15550188"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.svc.Thread(ctx, ownerView, th.ID)
	if err != nil || len(d.Messages) != 1 || d.Messages[0].Reason != BlockedByOwner || !d.Messages[0].Blocked || d.LastText != "" {
		t.Fatalf("%+v %v", d, err)
	}
	if codes, _ := e.a.Store.Q.CodeSMSRecent(ctx, db.CodeSMSRecentParams{Limit: 10}); len(codes) != 0 {
		t.Fatalf("its code is in the list of codes: %+v", codes)
	}
	for _, read := range []string{ReadCodes, ReadEverything} {
		e.set.set(KeyReadSMS, read)
		if l, err := e.svc.Threads(ctx, Viewer{}, "", "", 0); err != nil || len(l.Items) != 0 {
			t.Errorf("%s: an agent sees %+v %v", read, l, err)
		}
		if _, err := e.svc.Thread(ctx, Viewer{}, th.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", read, err)
		}
	}
	if err := e.svc.Block(ctx, "+15550188", false); err != nil {
		t.Fatal(err)
	}
	e.twilioIn(t, acc, "SM41", "+15550188", "Your code is 771204")
	for _, read := range []string{ReadCodes, ReadEverything} {
		e.set.set(KeyReadSMS, read)
		if d, err := e.svc.Thread(ctx, Viewer{}, th.ID); err != nil || len(d.Messages) != 1 || d.Messages[0].Code != "771204" {
			t.Errorf("%s: %+v %v", read, d, err)
		}
	}
}

func TestBlockedMessagesDoNotPushOutTheOthers(t *testing.T) {
	e := setup(t)
	_, line := connectTwilio(t, e)
	ctx := t.Context()
	l, err := e.a.Store.Q.TelLineGet(ctx, line.ID)
	if err != nil {
		t.Fatal(err)
	}
	put := func(from, text string) {
		t.Helper()
		if ok, err := e.svc.ingest(ctx, l, telephony.Message{Direction: telephony.In, From: from, To: l.Number, Text: text, At: clock}, "poll"); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	put("+15550142", "keep me")
	if err := e.svc.Block(ctx, "+15550188", true); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"one", "two", "three"} {
		put("+15550188", text)
	}
	if err := e.a.Store.Q.TelBlockedPrune(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.a.Store.Q.TelMessageCount(ctx); n != 3 {
		t.Fatal(n)
	}
}

func (e *testEnv) answers(status int) {
	e.fake.mu.Lock()
	e.fake.failStatus = status
	e.fake.mu.Unlock()
}

func TestSendingAgainTakesThePlaceOfTheFailedMessage(t *testing.T) {
	e := setup(t)
	_, line := connectTwilio(t, e)
	ctx := t.Context()
	in := SmsSendInput{Line: line.ID, To: "+15550142", Text: "See you at 19:00"}
	kept := func(status string) string {
		t.Helper()
		th, err := e.a.Store.Q.TelThreadByPeer(ctx, db.TelThreadByPeerParams{LineID: line.ID, Peer: "+15550142"})
		if err != nil {
			t.Fatal(err)
		}
		d, err := e.svc.Thread(ctx, ownerView, th.ID)
		if err != nil || len(d.Messages) != 1 || d.Messages[0].Status != status || d.Messages[0].Text != in.Text {
			t.Fatalf("%+v %v, want one %q", d.Messages, err, status)
		}
		return d.Messages[0].ID
	}
	e.answers(http.StatusBadRequest)
	if _, err := e.svc.Send(ctx, ownerView, in); !errors.Is(err, ErrSend) {
		t.Fatal(err)
	}
	failed := kept(StatusFailed)
	if e.svc.known(ctx, "+15550142") {
		t.Fatal("a message that never left makes the number known")
	}
	in.Replace = failed
	if _, err := e.svc.Send(ctx, ownerView, in); !errors.Is(err, ErrSend) {
		t.Fatal(err)
	}
	again := kept(StatusFailed)
	if again == failed {
		t.Fatal("the message is not the new one")
	}
	in.Replace = again
	e.answers(http.StatusBadGateway)
	if _, err := e.svc.Send(ctx, ownerView, in); !errors.Is(err, ErrUnsure) {
		t.Fatal(err)
	}
	in.Replace = kept(StatusUnsure)
	e.answers(0)
	r, err := e.svc.Send(ctx, ownerView, in)
	if err != nil || r.Status != StatusSent {
		t.Fatalf("%+v %v", r, err)
	}
	done := kept("")
	for name, c := range map[string]struct {
		v    Viewer
		in   SmsSendInput
		want error
	}{
		"a message that was sent": {ownerView, SmsSendInput{Line: line.ID, To: "+15550142", Text: "x", Replace: done}, ErrInvalid},
		"an unknown one":          {ownerView, SmsSendInput{Line: line.ID, To: "+15550142", Text: "x", Replace: "ts_none"}, ErrNotFound},
		"an agent":                {Viewer{TokenID: "t"}, SmsSendInput{Line: line.ID, To: "+15550142", Text: "x", Replace: done}, ErrForbidden},
	} {
		if _, err := e.svc.Send(ctx, c.v, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	kept("")
}

func TestAMessageIsSentAgainOnceAndToItsNumber(t *testing.T) {
	e := setup(t)
	_, line := connectTwilio(t, e)
	ctx := t.Context()
	e.answers(http.StatusBadRequest)
	_, _ = e.svc.Send(ctx, ownerView, SmsSendInput{Line: line.ID, To: "+15550142", Text: "x"})
	th, _ := e.a.Store.Q.TelThreadByPeer(ctx, db.TelThreadByPeerParams{LineID: line.ID, Peer: "+15550142"})
	d, _ := e.svc.Thread(ctx, ownerView, th.ID)
	id := d.Messages[0].ID
	if _, err := e.svc.Send(ctx, ownerView, SmsSendInput{Line: line.ID, To: "+15550199", Text: "x", Replace: id}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	l, _ := e.a.Store.Q.TelLineGet(ctx, line.ID)
	done, err := e.svc.resend(ctx, l, "+15550142", id)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := e.a.Do(http.MethodPost, "/api/v1/numbers/send", `{"line":"`+line.ID+`","to":"+15550142","text":"x","replace":"`+id+`"}`); c != 409 {
		t.Fatal("sent twice at once", c)
	}
	done()
}

func TestDisconnectingTakesTheSIPAccountsOnlyWhenAsked(t *testing.T) {
	for _, sip := range []bool{false, true} {
		e := setup(t)
		acc, line := connectTwilio(t, e)
		ctx := t.Context()
		q := e.a.Store.Q
		for _, id := range []string{"ta_linked", "ta_own"} {
			if err := q.TelAccountInsert(ctx, db.TelAccountInsertParams{ID: id, Provider: "sip", Name: id, HookID: id, CreatedAt: 1}); err != nil {
				t.Fatal(err)
			}
		}
		e.exec(t, `INSERT INTO tel_lines (id, account_id, number, label, created_at) VALUES ('tl_own', 'ta_own', '201@sip.example.net', 'own', 1)`)
		e.exec(t, `INSERT INTO call_trunks (account_id, line_id, host, username, created_at) VALUES ('ta_linked', '`+line.ID+`', 'sip.example.com', 'x', 1), ('ta_own', 'tl_own', 'sip.example.net', '201', 1)`)
		var dropped []string
		e.svc.OnDropSIP(func(_ context.Context, id string) error { dropped = append(dropped, id); return nil })
		path := "/api/v1/numbers/accounts/" + acc.ID
		want := []string(nil)
		if sip {
			path += "?sip=true"
			want = []string{"ta_linked"}
		}
		if c, body := e.a.Do(http.MethodDelete, path, ""); c != 204 {
			t.Fatal(c, body)
		}
		if !slices.Equal(dropped, want) {
			t.Fatalf("sip %v: %v", sip, dropped)
		}
	}
}

func TestAnAccountKnowsThatItsWebhookWorks(t *testing.T) {
	e := setup(t)
	acc, _ := connectTwilio(t, e)
	at := func() int64 {
		a, err := e.svc.Account(t.Context(), acc.ID)
		if err != nil {
			t.Fatal(err)
		}
		return a.HookAt
	}
	if c, _ := e.postHook(t, acc.HookPath, nil, nil); c != 401 || at() != 0 {
		t.Fatal("an unsigned call counts", c, at())
	}
	e.twilioIn(t, acc, "SM50", "+15550142", "hi")
	if at() != clock.Unix() {
		t.Fatal(at())
	}
}

func TestWhatTheOwnerDeletedDoesNotComeBack(t *testing.T) {
	e := setup(t)
	acc, line := connectTwilio(t, e)
	ctx := t.Context()
	e.twilioIn(t, acc, "SM60", "+15550142", "Your code is 482913")
	th, err := e.a.Store.Q.TelThreadByPeer(ctx, db.TelThreadByPeerParams{LineID: line.ID, Peer: "+15550142"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteThread(ctx, th.ID); err != nil {
		t.Fatal(err)
	}
	e.fake.mu.Lock()
	e.fake.inbox = []map[string]string{{"sid": "SM60", "from": "+15550142", "to": "+15550101", "body": "Your code is 482913", "direction": "inbound", "date_sent": clock.UTC().Format("Mon, 02 Jan 2006 15:04:05 -0700")}}
	e.fake.mu.Unlock()
	e.svc.PollAll(ctx)
	if n, _ := e.a.Store.Q.TelMessageCount(ctx); n != 0 || len(e.news) != 1 || e.svc.Unread(ctx) != 0 {
		t.Fatalf("%d messages, told %d times", n, len(e.news))
	}
	e.twilioIn(t, acc, "SM61", "+15550142", "hello")
	if n, _ := e.a.Store.Q.TelMessageCount(ctx); n != 1 {
		t.Fatal("a new message is lost", n)
	}
	call := telephony.Call{From: "+15550142", To: "+15550101", Direction: telephony.In, Status: telephony.CallMissed, RemoteID: "CA60", At: clock}
	if !e.svc.recordCall(ctx, acc.ID, call) {
		t.Fatal("the call is not listed")
	}
	if err := e.a.Store.Q.TelGoneCalls(ctx, db.TelGoneCallsParams{At: clock.Unix(), Line: line.ID, Peer: "+15550142"}); err != nil {
		t.Fatal(err)
	}
	e.exec(t, `DELETE FROM tel_calls`)
	if e.svc.recordCall(ctx, acc.ID, call) {
		t.Fatal("a deleted call came back")
	}
}
