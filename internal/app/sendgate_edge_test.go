package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
)

func (e *sendEnv) mailbox() (string, *mailboxtest.SMTP) {
	e.t.Helper()
	srv, box := mailboxtest.SMTPServer(e.t, "alex", "secret")
	acc, err := e.a.Surfaces.Mail.Create(e.t.Context(), mail.MailAccountInput{
		Name: "Me", Address: "me@example.com", Kind: "webhook", HookProvider: "raw",
		SMTP: &mail.MailServerConfig{Host: srv.Host, Port: srv.Port, Security: "none", Username: "alex"}, SMTPPassword: "secret",
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return acc.ID, box
}

func TestANoHoldsForTheWholeRun(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	e.limit(sendlimits.SMS, "0")
	r := e.run(ctx, "stubborn", map[string]any{"texts": []string{"a", "a"}}, "")
	e.answer(inbox.Deny)
	if r = e.settledAfter(r.ID); r.Status != runs.StatusFailed {
		t.Fatalf("%+v", r)
	}
	e.limit(sendlimits.SMS, "")
	req, err := runs.Resuming(ctx, e.a.Agents.Skills, skills.Caller{Kind: "task", ID: "t"}, "Test", r, 0)
	if err != nil {
		t.Fatal(err)
	}
	next, err := e.a.Agents.Runs.Submit(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if r = e.settled(next.ID); len(e.sms.all()) != 0 || len(e.waiting()) != 0 {
		t.Fatalf("a skill that tries again sent what the owner refused: %+v %v", r, e.sms.all())
	}
}

func TestNothingIsLostWhenManyRunsWait(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.limit(sendlimits.SMS, "0")
	for i := range 23 {
		r := e.run(t.Context(), "text", map[string]any{"texts": []string{fmt.Sprint("m", i)}}, "")
		if r.Status == runs.StatusFailed {
			t.Fatalf("message %d is lost: %s", i, r.Error)
		}
	}
	if n := len(e.waiting()); n != 23 {
		t.Fatal(n, "requests")
	}
}

func TestATaskLimitHoldsWhenTheChatCannotBeRead(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	if err := e.a.Surfaces.SendLimits.SetTask(ctx, "task_x", sendlimits.SendLimitSet{SMS: sendlimits.SendLimits{Day: new(0)}}); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Store.Q.InsertAgentChat(ctx, db.InsertAgentChatParams{ID: "chat_x", Source: "task", TaskID: "task_x", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	gone, cancel := context.WithCancel(chatref.With(ctx, chatref.Ref{Chat: "chat_x", Agent: agent.CallerLabel}))
	cancel()
	r, err := e.a.Agents.Runs.Submit(gone, runs.Request{Ref: "texts#text", Params: mustJSON(map[string]any{"texts": []string{"a"}}), Caller: skills.Caller{Kind: "task", ID: "t"}, CallerLabel: "Test"})
	if err != nil {
		return
	}
	if r = e.settled(r.ID); len(e.sms.all()) != 0 {
		t.Fatalf("a task's chat sent past its limit of 0: %+v", r)
	}
}

func TestARecordNamesTheTokenWhenTheClientLeft(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	id, _, err := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(api.WithPrincipal(t.Context(), auth.Principal{Kind: "token", TokenID: id}))
	cancel()
	sendGate{e.a}.Done(ctx, sendlimits.Message{Channel: sendlimits.SMS, Sender: "An API token", Title: "Send an SMS"}, sendlimits.Pass{Place: "snd_x"}, true)
	if in := e.get(e.owner, "/api/v1/inbox"); !strings.Contains(in, "Went ahead without asking: Claude") {
		t.Fatal(in)
	}
}

func TestARecipientNamedTwiceCountsOnce(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	acc, box := e.mailbox()
	_, token, _ := e.a.Auth.CreateAPIToken(t.Context(), "x", []string{"*"})
	e.limit(sendlimits.Mail, "3")
	c, b := e.do(token, http.MethodPost, "/api/v1/mail/agent-send", `{"account":"`+acc+`","to":["a@example.net","A@example.net "],"cc":["a@example.net","b@example.net"],"subject":"Hi","body":"Hello"}`)
	if c != http.StatusOK || !strings.Contains(b, `"sent"`) || e.used(sendlimits.Mail, "") != 2 {
		t.Fatal(c, b, e.used(sendlimits.Mail, ""))
	}
	raw := string(box.Received()[0])
	if strings.Count(raw, "a@example.net") != 1 || strings.Count(raw, "b@example.net") != 1 {
		t.Fatal(raw)
	}
}

func TestAnUnknownOutcomeIsNotCalledUnsent(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	_, token, _ := e.a.Auth.CreateAPIToken(t.Context(), "x", []string{"*"})
	for _, cause := range []error{telephony.ErrUnsure, telephony.ErrPartial} {
		e.sms.fail(cause)
		r := e.run(t.Context(), "text", map[string]any{"texts": []string{"a"}}, "")
		if r.Status != runs.StatusFailed || !strings.Contains(r.Error, "do not send it again") {
			t.Errorf("%v: %+v", cause, r)
		}
	}
	e.sms.fail(telephony.ErrUnsure)
	if c, b := e.do(token, http.MethodPost, "/api/v1/numbers/send", `{"line":"`+e.line+`","to":"+15550142","text":"x"}`); c != http.StatusBadGateway || !strings.Contains(b, "may have been sent") {
		t.Error(c, b)
	}
	e.sms.fail(telephony.ErrRejected)
	if r := e.run(t.Context(), "text", map[string]any{"texts": []string{"a"}}, ""); !strings.Contains(r.Error, "was not sent") {
		t.Errorf("%+v", r)
	}
}

func TestManyDirectSendsAtOnce(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	acc, box := e.mailbox()
	_, token, _ := e.a.Auth.CreateAPIToken(t.Context(), "x", []string{"*"})
	e.limit(sendlimits.SMS, "4")
	e.limit(sendlimits.Mail, "5")
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			if c, b := e.do(token, http.MethodPost, "/api/v1/numbers/send", fmt.Sprintf(`{"line":"%s","to":"+15550142","text":"part %d"}`, e.line, i)); c != http.StatusOK {
				t.Error(c, b)
			}
		})
		wg.Go(func() {
			if c, b := e.do(token, http.MethodPost, "/api/v1/mail/agent-send", fmt.Sprintf(`{"account":"%s","to":["a%d@example.net","b%d@example.net"],"subject":"x","body":"x"}`, acc, i, i)); c != http.StatusOK {
				t.Error(c, b)
			}
		})
	}
	wg.Wait()
	if len(e.sms.all()) != 4 || len(box.Received()) != 2 || e.used(sendlimits.SMS, "") != 4 || e.used(sendlimits.Mail, "") != 4 || len(e.waiting()) != 26 {
		t.Fatal(len(e.sms.all()), len(box.Received()), len(e.waiting()))
	}
}

func TestChosenPoliciesStillDecide(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	_, token, _ := e.a.Auth.CreateAPIToken(t.Context(), "x", []string{"*"})
	send := func() (int, string) {
		return e.do(token, http.MethodPost, "/api/v1/numbers/send", `{"line":"`+e.line+`","to":"+15550142","text":"x"}`)
	}
	for policy, want := range map[string]int{"never": http.StatusForbidden, "ask": http.StatusOK} {
		e.set("agents.send", policy)
		if c, b := send(); c != want || len(e.sms.all()) != 0 || want == http.StatusOK && !strings.Contains(b, `"pending"`) {
			t.Error(policy, c, b)
		}
	}
	if e.used(sendlimits.SMS, "") != 0 {
		t.Fatal("a message that asks anyway took a place")
	}
}

func TestAWidgetButtonKeepsToTheLimits(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.limit(sendlimits.SMS, "0")
	c, b := e.do(e.owner, http.MethodPost, "/api/v1/skills/texts/functions/text/run", `{"params":{"texts":["a"]},"source":"widget"}`)
	if c >= http.StatusBadRequest {
		t.Fatal(c, b)
	}
	e.until("it waits", func() bool { return len(e.waiting()) == 1 })
	if len(e.sms.all()) != 0 {
		t.Fatal(e.sms.all())
	}
}

func TestAChatOnSomebodyElsesWordNeverSendsAlone(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	client := chatref.With(ctx, chatref.Ref{Chat: "chat_1", Client: "tok_phone"})
	event := chatref.With(ctx, chatref.Ref{Chat: "chat_2", Event: hooks.SMS})
	alone := func(ctx context.Context) bool {
		ok, _ := e.a.sendsAlone(ctx, "", nil)
		return ok
	}
	if !alone(ctx) {
		t.Fatal("the owner's own chat waits")
	}
	for _, c := range []context.Context{client, event} {
		if alone(c) {
			t.Error("what an API client or a message asks for waits for the owner, also within the limits")
		}
		if !alone(asks.Granted(c)) {
			t.Error("the owner agreed to this run")
		}
	}
}
