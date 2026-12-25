package app

import (
	"net/http"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func (e *sendEnv) result(id string) inbox.InboxResult {
	e.t.Helper()
	var res *inbox.InboxResult
	e.until("the result is with its request", func() bool {
		it, err := e.a.Surfaces.Inbox.Get(e.t.Context(), id)
		res = it.Result
		return err == nil && res != nil
	})
	return *res
}

func TestTheResultOfARunsMessageComesBackToItsRequest(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.limit(sendlimits.SMS, "0")
	r := e.run(t.Context(), "text", map[string]any{"texts": []string{"a", "b"}}, "")
	first := e.answer(inbox.AllowOnce)
	if first.To != "+15550142" || first.Warning != inbox.WarnSends || first.Effect == "" || first.Result != nil {
		t.Fatalf("%+v", first)
	}
	if got := e.result(first.ID); got.State != inbox.ResultDone || got.Thread == "" {
		t.Fatalf("%+v", got)
	}
	e.until("the run waits with its second message", func() bool {
		r = e.settled(r.ID)
		if r.Status != runs.StatusWaiting {
			t.Fatalf("%+v", r)
		}
		return slices.ContainsFunc(e.a.Surfaces.Asks.OfRun(t.Context(), r.ID), func(a asks.Ask) bool { return a.Status == asks.StatusPending })
	})
	e.sms.fail(telephony.ErrRejected)
	second := e.answer(inbox.AllowOnce)
	if got := e.result(second.ID); got.State != inbox.ResultFailed {
		t.Fatalf("%+v", got)
	}
	if r = e.settled(r.ID); r.Status != runs.StatusFailed {
		t.Fatalf("%+v", r)
	}
}

func TestTheResultOfADirectMessageComesBackToItsRequest(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	_, token, err := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.limit(sendlimits.SMS, "0")
	for _, fail := range []error{nil, telephony.ErrRejected} {
		if c, b := e.do(token, http.MethodPost, "/api/v1/numbers/send", `{"line":"`+e.line+`","to":"+15550142","text":"one"}`); c != http.StatusOK {
			t.Fatal(c, b)
		}
		e.sms.fail(fail)
		it := e.answer(inbox.AllowOnce)
		got := e.result(it.ID)
		if it.To != "+15550142" || it.Sender != "Claude" || it.Asker.Kind != "program" || fail == nil && (got.State != inbox.ResultDone || got.Thread == "") || fail != nil && (got.State != inbox.ResultFailed || got.Reason == "") {
			t.Fatalf("%+v %+v", it, got)
		}
	}
}

func TestTheResultOfAMailComesBackToItsRequest(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.mailbox()
	e.limit(sendlimits.Mail, "0")
	s, err := e.a.mailTools(nil).Send(t.Context(), builtinAgent, toolbox.Letter{To: []string{"bo@example.net"}, Subject: "Hi", Text: "Hello"})
	if err != nil {
		t.Fatal(err)
	}
	it := e.answer(inbox.AllowOnce)
	if got := e.result(it.ID); it.To != "bo@example.net" || it.Asker.Kind != "agent" || got.State != inbox.ResultDone || got.Mail != s.ID {
		t.Fatalf("%+v %+v", it, got)
	}
}
