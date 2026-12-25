package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/linkopen"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

type fakeMail struct {
	queries  []toolbox.MailQuery
	timeouts []time.Duration
	picked   []string
	works    []string
	hits     []toolbox.MailHit
	reads    string
	address  toolbox.SiteAddress
	opened   linkopen.Answer
	err      error
	sent     []toolbox.Letter
	senders  []toolbox.Caller
}

func (f *fakeMail) Send(_ context.Context, c toolbox.Caller, l toolbox.Letter) (toolbox.LetterState, error) {
	f.sent, f.senders = append(f.sent, l), append(f.senders, c)
	return toolbox.LetterState{ID: "mo_1", Status: "sent"}, f.err
}

func (f *fakeMail) Search(_ context.Context, _ toolbox.Caller, q toolbox.MailQuery) ([]toolbox.MailHit, string, error) {
	f.queries = append(f.queries, q)
	return f.hits, f.reads, f.err
}

func (f *fakeMail) Read(_ context.Context, _ toolbox.Caller, id string) (toolbox.MailText, error) {
	return toolbox.MailText{ID: id, To: []string{"me@example.com"}}, f.err
}

func (f *fakeMail) Wait(_ context.Context, _ toolbox.Caller, q toolbox.MailQuery, d time.Duration) ([]toolbox.MailHit, error) {
	f.queries, f.timeouts = append(f.queries, q), append(f.timeouts, d)
	return f.hits, f.err
}

func (f *fakeMail) Address(_ context.Context, _ toolbox.Caller, w *work.Work, _, picked string) (toolbox.SiteAddress, error) {
	f.picked, f.works = append(f.picked, picked), append(f.works, w.ID)
	if picked != "" {
		return toolbox.SiteAddress{Source: toolbox.AddressSaved, Site: "shop.example", Address: picked}, f.err
	}
	return f.address, f.err
}

func (f *fakeMail) OpenLink(_ context.Context, _ toolbox.Caller, w *work.Work, _ int, _ string) (linkopen.Answer, error) {
	f.works = append(f.works, w.ID)
	return f.opened, f.err
}

type pickOwner struct {
	toolbox.Asker
	asked  []toolbox.Question
	answer asks.Ask
}

func (p *pickOwner) Ask(_ context.Context, _ toolbox.Caller, q toolbox.Question) (asks.Ask, error) {
	p.asked = append(p.asked, q)
	return asks.Ask{ID: "ask_1", Status: asks.StatusPending, Title: q.Title}, nil
}

func (p *pickOwner) Answer(context.Context, toolbox.Caller, string, time.Duration) (asks.Ask, error) {
	return p.answer, nil
}

func mailBox(t *testing.T, f *fakeMail, o toolbox.Asker) *toolbox.Box {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent([]int{0})
	ws := work.New(work.Options{Slots: m})
	box, err := toolbox.Default(toolbox.Deps{Works: ws, Signals: signals.New(signals.Options{Store: st, Works: ws}), Mail: f, Owner: o})
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func TestMailToolsNeedTheirScopes(t *testing.T) {
	t.Parallel()
	names := func(c toolbox.Caller) []string {
		var out []string
		for _, tl := range mailBox(t, &fakeMail{}, &pickOwner{}).List(c) {
			if slices.Contains([]string{"mail_search", "mail_read", "mail_wait", "mail_send", "mail_address", "link_open"}, tl.Name) {
				out = append(out, tl.Name)
			}
		}
		slices.Sort(out)
		return out
	}
	for _, tc := range []struct{ scopes, want []string }{
		{[]string{"mail.read"}, []string{"mail_read", "mail_search", "mail_wait"}},
		{[]string{"mail.write"}, []string{"mail_send"}},
		{[]string{"codes.read"}, []string{"mail_address"}},
		{[]string{"devices.control"}, []string{"link_open"}},
		{[]string{"devices.read"}, nil},
	} {
		if got := names(toolbox.Caller{Kind: "token", ID: "tok_a", Can: scopes(tc.scopes...)}); !slices.Equal(got, tc.want) {
			t.Errorf("%v: %v", tc.scopes, got)
		}
	}
	box, _ := codesBox(t)
	if _, err := call(t, box, owner, "mail_search", `{}`); err == nil {
		t.Error("mail tools exist without mail")
	}
}

func TestMailSearchAndWait(t *testing.T) {
	t.Parallel()
	f := &fakeMail{reads: mail.ReadCodes, hits: []toolbox.MailHit{{ID: "m1", Subject: "Order"}}}
	box := mailBox(t, f, &pickOwner{})
	got, err := call(t, box, owner, "mail_search", `{"query":"order","since":1000}`)
	if err != nil || len(got["mails"].([]any)) != 1 || got["note"] == nil {
		t.Fatalf("%v %v", got, err)
	}
	if q := f.queries[0]; q.Query != "order" || q.Limit != 20 || !q.Since.Equal(time.Unix(1000, 0)) {
		t.Fatalf("%+v", q)
	}
	f.reads = mail.ReadAll
	if got, _ := call(t, box, owner, "mail_search", `{}`); got["note"] != nil {
		t.Fatalf("%v", got)
	}
	if got, err := call(t, box, owner, "mail_wait", `{}`); err != nil || len(got["mails"].([]any)) != 1 || f.timeouts[0] != time.Minute {
		t.Fatalf("%v %v %v", got, err, f.timeouts)
	}
	f.hits = nil
	if got, err := call(t, box, owner, "mail_wait", `{"timeoutMs":0}`); err != nil || got["timeout"] != true || f.timeouts[1] != 0 {
		t.Fatalf("%v %v %v", got, err, f.timeouts)
	}
	if got, err := call(t, box, owner, "mail_read", `{"id":"m1"}`); err != nil || got["id"] != "m1" {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := call(t, box, owner, "mail_read", `{"id":"m1","mailbox":"another"}`); !errors.Is(err, mail.ErrNotFound) {
		t.Fatalf("a mail of another mailbox was read: %v %v", got, err)
	}
}

func TestMailAsAReadyTool(t *testing.T) {
	t.Parallel()
	f := &fakeMail{}
	box := mailBox(t, f, &pickOwner{})
	service := toolbox.Caller{Kind: "service", ID: "svk_a", List: "svc_1"}
	for _, name := range []string{"mail_search", "mail_read", "mail_send"} {
		if _, ok := box.Find(name); !ok || !slices.ContainsFunc(box.Ready(), func(r toolbox.ReadyTool) bool { return r.Name == name }) {
			t.Errorf("%s is not ready", name)
		}
	}
	if _, err := box.CallReady(t.Context(), service, "mail_send", json.RawMessage(`{"to":["bo@example.net"],"text":"Hello"}`)); err != nil || len(f.sent) != 1 || f.senders[0].List != "svc_1" {
		t.Fatalf("%+v %v", f.sent, err)
	}
	if _, err := box.CallReady(t.Context(), service, "mail_wait", json.RawMessage(`{}`)); !errors.Is(err, toolbox.ErrUnknownTool) {
		t.Fatal(err)
	}
	in, err := box.ReadyInput("mail_send", map[string]json.RawMessage{"to": json.RawMessage(`["me@example.com"]`)})
	if err != nil || strings.Contains(string(in), `"to"`) || strings.Contains(string(in), `"cc"`) || strings.Contains(string(in), `"reply"`) || !strings.Contains(string(in), `"text"`) {
		t.Fatal(string(in), err)
	}
	lite := toolbox.Caller{Kind: "token", ID: "tok_a", Lite: true, Can: scopes("mail.read", "mail.write")}
	if slices.ContainsFunc(box.List(lite), func(x toolbox.Tool) bool { return strings.HasPrefix(x.Name, "mail_") }) {
		t.Fatal("a plain client got the mail tools")
	}
	if _, err := box.Call(t.Context(), lite, "mail_send", json.RawMessage(`{"to":["bo@example.net"],"text":"x"}`)); !errors.Is(err, toolbox.ErrUnknownTool) {
		t.Fatal(err)
	}
}

func TestMailAddressLetsTheOwnerPick(t *testing.T) {
	t.Parallel()
	f := &fakeMail{address: toolbox.SiteAddress{Site: "shop.example", Choose: []string{"a@example.com", "b@example.com"}}}
	o := &pickOwner{answer: asks.Ask{ID: "ask_1", Status: asks.StatusPending}}
	box := mailBox(t, f, o)
	got, err := call(t, box, owner, "mail_address", `{"site":"shop.example"}`)
	if err != nil || got["id"] != "ask_1" || got["address"] != nil {
		t.Fatalf("%v %v", got, err)
	}
	if len(o.asked) != 1 || !slices.Equal(o.asked[0].Options, f.address.Choose) {
		t.Fatalf("%+v", o.asked)
	}
	if got, err := call(t, box, owner, "mail_address", `{"site":"shop.example","request":"ask_1"}`); err != nil || got["status"] != asks.StatusPending || len(f.picked) != 1 {
		t.Fatalf("%v %v %v", got, err, f.picked)
	}
	o.answer = asks.Ask{ID: "ask_1", Status: asks.StatusAnswered, Answer: "b@example.com"}
	if got, err := call(t, box, owner, "mail_address", `{"site":"shop.example","request":"ask_1"}`); err != nil || got["address"] != "b@example.com" {
		t.Fatalf("%v %v", got, err)
	}
}

func TestLinkOpenRunsInTheCallersWork(t *testing.T) {
	t.Parallel()
	f := &fakeMail{opened: linkopen.Answer{Status: linkopen.StatusOpened, Site: "shop.example", Page: "p1", Next: "go on"}}
	box := mailBox(t, f, &pickOwner{})
	res, err := box.Call(t.Context(), owner, "link_open", json.RawMessage(`{"id":"sg_1"}`))
	if err != nil || !strings.HasPrefix(res.Text, `{"status":"opened","site":"shop.example","page":"p1"`) || len(f.works) != 1 || f.works[0] == "" {
		t.Fatalf("%s %v %v", res.Text, err, f.works)
	}
	f.err = signals.ErrOpened
	if _, err := call(t, box, owner, "link_open", `{"id":"sg_1"}`); !errors.Is(err, signals.ErrOpened) {
		t.Fatal(err)
	}
}

func TestAnAgentIsToldWhatBecameOfItsMail(t *testing.T) {
	for _, err := range []error{mail.ErrUnsure, mail.ErrSend, mail.ErrNoSMTP, mail.ErrNoSender} {
		if got := toolbox.Message(err); got != strings.TrimPrefix(err.Error(), "mail: ") {
			t.Errorf("%v: %q", err, got)
		}
	}
}
