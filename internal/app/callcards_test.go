package app

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

func (e *sendEnv) cards() []inbox.InboxItem {
	e.t.Helper()
	l, _, err := e.a.Surfaces.Inbox.List(e.t.Context(), inbox.FilterAll, "", 50)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []inbox.InboxItem
	for _, it := range l {
		if it.Kind == inbox.KindMessage {
			out = append(out, it)
		}
	}
	return out
}

func (e *sendEnv) texts() string {
	var out []string
	for _, it := range e.cards() {
		out = append(out, it.Title+": "+it.Body)
	}
	return strings.Join(out, "\n")
}

func (e *sendEnv) count(table string) (n int) {
	e.t.Helper()
	if err := e.a.Store.DB.QueryRowContext(e.t.Context(), "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *sendEnv) missed(id, peer, name, status string) {
	e.t.Helper()
	if err := e.a.Store.Q.CallLogInsert(e.t.Context(), db.CallLogInsertParams{ID: id, LineID: e.line, Peer: peer, Direction: "in", Status: status, At: time.Now().Unix()}); err != nil {
		e.t.Fatal(err)
	}
	e.a.callNotice(e.t.Context(), calls.Notice{Kind: status, Call: id, Line: e.line, Peer: peer, Name: name})
}

func TestACardAboutACallNamesItAndGoesWithIt(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	svc := e.a.Surfaces.Calls
	e.missed("tc_a", "+15550142", "Mira Okafor", "missed")
	if got := e.texts(); got != "Missed call: Mira Okafor (+15550142) called +15550100." {
		t.Fatal(got)
	}
	if it := e.cards()[0]; it.Conversation != "tc_a" {
		t.Fatalf("%+v", it)
	}
	if err := svc.MarkConversation(ctx, "tc_a", false); err != nil {
		t.Fatal(err)
	}
	e.missed("tc_b", "", "", "voicemail")
	if got := e.texts(); got != "New voicemail: A hidden number left you a voicemail on +15550100." {
		t.Fatal(got)
	}
	if err := svc.Heard(ctx, "tc_b"); err != nil {
		t.Fatal(err)
	}
	e.missed("tc_c", "+15550143", "", "missed")
	e.missed("tc_d", "+15550144", "", "missed")
	e.missed("tc_e", "+15550145", "", "missed")
	if err := svc.Delete(ctx, "tc_c"); err != nil {
		t.Fatal(err)
	}
	if err := svc.DropConversation(ctx, "tc_d", calls.DropAll); err != nil {
		t.Fatal(err)
	}
	if got := e.texts(); got != "Missed call: +15550145 called +15550100." {
		t.Fatal(got)
	}
	acc, err := e.a.Store.Q.TelLineGet(ctx, e.line)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.Surfaces.Numbers.Disconnect(ctx, acc.AccountID, false); err != nil {
		t.Fatal(err)
	}
	if got := e.texts(); got != "" || e.count("inbox_items WHERE asker = 'event'") != 0 {
		t.Fatal("a card outlived its line", got)
	}
}

func TestACardAboutAFailedSMSNamesItAndGoesWithIt(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	_, token, err := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.limit(sendlimits.SMS, "0")
	for _, c := range []struct {
		fail  error
		title string
		ends  func(thread string) error
	}{
		{telephony.ErrRejected, "An SMS you allowed was not sent", func(id string) error { return e.a.Surfaces.Calls.MarkConversation(ctx, id, false) }},
		{telephony.ErrUnsure, "An SMS you allowed may have been sent", func(id string) error { return e.a.Surfaces.Calls.DropConversation(ctx, id, calls.DropMessages) }},
		{telephony.ErrPartial, "Only part of an SMS you allowed was sent", func(id string) error { return e.a.Surfaces.Numbers.MarkThread(ctx, id, false) }},
		{telephony.ErrRejected, "An SMS you allowed was not sent", func(id string) error { return e.a.Surfaces.Numbers.DeleteThread(ctx, id) }},
	} {
		if s, b := e.do(token, http.MethodPost, "/api/v1/numbers/send", `{"line":"`+e.line+`","to":"+15550142","text":"one"}`); s != http.StatusOK {
			t.Fatal(s, b)
		}
		e.sms.fail(c.fail)
		e.answer(inbox.AllowOnce)
		l := e.cards()
		if len(l) != 1 || l[0].Title != c.title || !strings.HasPrefix(l[0].Body, "To +15550142 from +15550100. ") || l[0].Conversation == "" {
			t.Fatalf("%+v", l)
		}
		if err := c.ends(l[0].Conversation); err != nil {
			t.Fatal(err)
		}
		if got := e.texts(); got != "" {
			t.Fatal(got)
		}
	}
}

func TestAMailThatFailedAfterAYesIsTold(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.box = newPostBox(t, e.a, sendsNowhere())
	e.limit(sendlimits.Mail, "0")
	if _, err := e.a.mailTools(nil).Send(t.Context(), builtinAgent, toolbox.Letter{To: []string{"bo@example.net"}, Subject: "Dinner", Text: "Hello"}); err != nil {
		t.Fatal(err)
	}
	e.answer(inbox.AllowOnce)
	if got := e.texts(); got != "A mail you allowed was not sent: To bo@example.net. Subject: Dinner\nThe mail server did not take the message." {
		t.Fatal(got)
	}
}

func TestADeletedConversationTakesItsCodes(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	q := e.a.Store.Q
	put := func(id, channel, ref string) {
		t.Helper()
		if n, err := q.SignalInsert(ctx, db.SignalInsertParams{ID: id, Kind: signals.KindOTP, Channel: channel, Ref: ref, At: time.Now().Unix(), Line: e.line, Code: "482913", Addresses: "[]", Hosts: "[]"}); err != nil || n != 1 {
			t.Fatal(n, err)
		}
	}
	for i, peer := range []string{"+15550142", "+15550143", "+15550144"} {
		id := string(rune('a' + i))
		if _, err := q.TelThreadUpsert(ctx, db.TelThreadUpsertParams{ID: "tt_" + id, LineID: e.line, Peer: peer, LastDir: "in", LastAt: 1}); err != nil {
			t.Fatal(err)
		}
		if _, err := q.TelMessageInsert(ctx, db.TelMessageInsertParams{ID: "ts_" + id, ThreadID: "tt_" + id, Direction: "in", Text: "482913", Code: "482913", Source: "poll", At: 1, CreatedAt: 1}); err != nil {
			t.Fatal(err)
		}
		put("sg_"+id, signals.ChannelSMS, "ts_"+id)
		if err := q.CallLogInsert(ctx, db.CallLogInsertParams{ID: "tc_" + id, LineID: e.line, Peer: peer, Direction: "in", Status: "missed", At: 1}); err != nil {
			t.Fatal(err)
		}
		put("sc_"+id, signals.ChannelCall, "tc_"+id)
		put("sh_"+id, signals.ChannelCall, "tc_"+id+":heard_1")
	}
	e.box = newPostBox(t, e.a, sendsNowhere())
	if _, err := e.a.Store.DB.ExecContext(ctx, `INSERT INTO mail_messages (id, account_id, at, created_at) VALUES ('mm_1', ?, 1, 1)`, e.box.id); err != nil {
		t.Fatal(err)
	}
	put("sm", signals.ChannelMail, "mm_1")
	put("sn", signals.ChannelNotification, "n_1")
	put("so", signals.ChannelCall, "heard_2")
	if err := e.a.Surfaces.Calls.DropConversation(ctx, "tt_a", calls.DropMessages); err != nil {
		t.Fatal(err)
	}
	if n := e.count("signals"); n != 11 {
		t.Fatal(n)
	}
	if err := e.a.Surfaces.Calls.DropConversation(ctx, "tt_b", calls.DropAll); err != nil {
		t.Fatal(err)
	}
	if n := e.count("signals"); n != 8 {
		t.Fatal(n)
	}
	if err := e.a.Surfaces.Numbers.DeleteThread(ctx, "tt_c"); err != nil {
		t.Fatal(err)
	}
	if n := e.count("signals"); n != 7 {
		t.Fatal(n)
	}
	if err := e.a.Surfaces.Calls.Delete(ctx, "tc_c"); err != nil {
		t.Fatal(err)
	}
	if n := e.count("signals"); n != 5 {
		t.Fatal(n)
	}
	if err := e.a.Surfaces.Mail.Delete(ctx, e.box.id); err != nil {
		t.Fatal(err)
	}
	if n := e.count("signals"); n != 4 {
		t.Fatal(n)
	}
}

func TestATaskHearsAtOnceThatItsWaitWasStopped(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	svc := e.a.Surfaces.Calls
	line, err := svc.CreateTrunk(ctx, calls.SipTrunkInput{Name: "Home", Host: "sip.invalid", Username: "alex", Password: "pw", Number: "+15550101"})
	if err != nil {
		t.Fatal(err)
	}
	w, err := e.a.Works.Begin(work.KindChat, "chat", "Shop", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	open := func() string {
		t.Helper()
		got, _, err := svc.WaitForTask(ctx, calls.WaitInput{Line: line.Line, Mode: "number"}, calls.ForTask{Work: w.ID})
		if err != nil {
			t.Fatal(err)
		}
		return got.ID
	}
	acc, q := signals.Access{SMS: true}, signals.Query{Channel: signals.ChannelCall}
	id := open()
	if _, err := e.a.Signals.Wait(ctx, w.ID, acc, q, 0); !errors.Is(err, signals.ErrTimeout) {
		t.Fatal(err)
	}
	if err := svc.StopWait(id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.Signals.Wait(ctx, w.ID, acc, q, time.Minute); !errors.Is(err, signals.ErrStopped) {
		t.Fatal(err)
	}
	open()
	if _, err := e.a.Signals.Wait(ctx, w.ID, acc, q, 0); !errors.Is(err, signals.ErrTimeout) {
		t.Fatal(err)
	}
}
