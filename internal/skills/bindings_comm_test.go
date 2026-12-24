package skills

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/store"
)

type policy int

const (
	allowSend policy = iota
	askOwner
	refuse
)

type fakeComm struct {
	mu      sync.Mutex
	policy  policy
	callers []CommCaller
	mails   []MailDraft
	texts   []string
	inbox   []MailSummary
	sms     []SMSMessage
}

func (f *fakeComm) record(c CommCaller) {
	f.mu.Lock()
	f.callers = append(f.callers, c)
	f.mu.Unlock()
}

func (f *fakeComm) result(c CommCaller) (SendResult, error) {
	switch {
	case c.Owner || f.policy == allowSend:
		return SendResult{Status: SendSent, ID: "m_1"}, nil
	case f.policy == askOwner:
		return SendResult{Status: SendPending, ID: "ap_1"}, nil
	}
	return SendResult{}, ErrCommDenied
}

func (f *fakeComm) Search(_ context.Context, c CommCaller, _ MailQuery) ([]MailSummary, error) {
	f.record(c)
	if f.policy == refuse && !c.Owner {
		return nil, ErrCommDenied
	}
	return f.inbox, nil
}

func (f *fakeComm) Read(_ context.Context, c CommCaller, id string) (MailBody, error) {
	f.record(c)
	if id != "m_1" {
		return MailBody{}, ErrCommNotFound
	}
	return MailBody{ID: id, From: "ann@example.com", Subject: "Hello", Text: strings.Repeat("a", MaxMailText+100)}, nil
}

func (f *fakeComm) Send(_ context.Context, c CommCaller, d MailDraft) (SendResult, error) {
	f.record(c)
	r, err := f.result(c)
	if err == nil && r.Status == SendSent {
		f.mu.Lock()
		f.mails = append(f.mails, d)
		f.mu.Unlock()
	}
	return r, err
}

func (f *fakeComm) Reply(ctx context.Context, c CommCaller, id, text string) (SendResult, error) {
	if _, err := f.Read(ctx, c, id); err != nil {
		return SendResult{}, err
	}
	return f.Send(ctx, c, MailDraft{To: []string{"ann@example.com"}, Text: text})
}

func (f *fakeComm) List(_ context.Context, c CommCaller, _ string, _ int) ([]SMSMessage, error) {
	f.record(c)
	return f.sms, nil
}

func (f *fakeComm) sendSMS(c CommCaller, text string) (SendResult, error) {
	f.record(c)
	r, err := f.result(c)
	if err == nil && r.Status == SendSent {
		f.mu.Lock()
		f.texts = append(f.texts, text)
		f.mu.Unlock()
	}
	return r, err
}

type fakeSMS struct{ *fakeComm }

func (f fakeSMS) Send(_ context.Context, c CommCaller, _, _, text string) (SendResult, error) {
	return f.sendSMS(c, text)
}

func TestCommBindings(t *testing.T) {
	t.Parallel()
	agentRun := withRun(t.Context(), Caller{Kind: "mcp", ID: "tok_1"}, []string{"sends"}, "")
	ownerRun := withRun(t.Context(), Caller{Kind: "owner"}, []string{"sends"}, "")
	noRisk := withRun(t.Context(), Caller{Kind: "mcp", ID: "tok_1"}, nil, "")
	many := make([]SMSMessage, 80)
	for i := range many {
		many[i] = SMSMessage{ID: "s" + strconv.Itoa(i), Text: "hi"}
	}
	long := MailSummary{ID: "m_1", From: "ann@example.com", Subject: "Hi\u202e", Snippet: strings.Repeat("é", 500)}
	cases := []struct {
		name   string
		policy policy
		ctx    context.Context
		module string
		fn     string
		args   []any
		err    error
		check  func(t *testing.T, out any, f *fakeComm)
	}{
		{name: "search", ctx: agentRun, module: "mail", fn: "search", args: []any{map[string]any{"query": "hello"}}, check: func(t *testing.T, out any, _ *fakeComm) {
			l := out.([]MailSummary)
			if len(l) != 1 || utf8.RuneCountInString(l[0].Snippet) != MaxSnippet || l[0].Subject != "Hi" {
				t.Fatalf("%+v", l)
			}
		}},
		{name: "search without options", ctx: agentRun, module: "mail", fn: "search"},
		{name: "search limit over 50", ctx: agentRun, module: "mail", fn: "search", args: []any{map[string]any{"limit": 51.0}}, err: scripthost.ErrScript},
		{name: "search negative limit", ctx: agentRun, module: "mail", fn: "search", args: []any{map[string]any{"limit": -1.0}}, err: scripthost.ErrScript},
		{name: "search bad folder", ctx: agentRun, module: "mail", fn: "search", args: []any{map[string]any{"folder": "spam"}}, err: scripthost.ErrScript},
		{name: "search not an object", ctx: agentRun, module: "mail", fn: "search", args: []any{"hello"}, err: scripthost.ErrScript},
		{name: "search refused by policy", policy: refuse, ctx: agentRun, module: "mail", fn: "search", err: scripthost.ErrCapability},
		{name: "read capped", ctx: agentRun, module: "mail", fn: "read", args: []any{"m_1"}, check: func(t *testing.T, out any, _ *fakeComm) {
			if b := out.(MailBody); utf8.RuneCountInString(b.Text) != MaxMailText {
				t.Fatal(len(b.Text))
			}
		}},
		{name: "read empty id", ctx: agentRun, module: "mail", fn: "read", args: []any{""}, err: scripthost.ErrScript},
		{name: "read unknown", ctx: agentRun, module: "mail", fn: "read", args: []any{"m_2"}, err: scripthost.ErrScript},
		{name: "send", ctx: agentRun, module: "mail", fn: "send", args: []any{map[string]any{"to": "bo@example.com", "subject": "Hi", "text": "Hello"}}, check: func(t *testing.T, out any, f *fakeComm) {
			if out.(SendResult) != (SendResult{Status: SendSent, ID: "m_1"}) || len(f.mails) != 1 || f.mails[0].To[0] != "bo@example.com" || f.callers[0] != (CommCaller{ID: "tok_1"}) {
				t.Fatalf("%+v %+v", out, f)
			}
		}},
		{name: "send pending", policy: askOwner, ctx: agentRun, module: "mail", fn: "send", args: []any{map[string]any{"to": []any{"bo@example.com"}, "subject": "Hi", "text": "x"}}, check: func(t *testing.T, out any, _ *fakeComm) {
			if out.(SendResult).Status != SendPending {
				t.Fatal(out)
			}
		}},
		{name: "send refused", policy: refuse, ctx: agentRun, module: "mail", fn: "send", args: []any{map[string]any{"to": "bo@example.com", "text": "x"}}, err: scripthost.ErrCapability},
		{name: "owner sends under refuse", policy: refuse, ctx: ownerRun, module: "mail", fn: "send", args: []any{map[string]any{"to": "bo@example.com", "text": "x"}}, check: func(t *testing.T, out any, f *fakeComm) {
			if !f.callers[0].Owner || out.(SendResult).Status != SendSent {
				t.Fatal(out)
			}
		}},
		{name: "send without risk tag", ctx: noRisk, module: "mail", fn: "send", args: []any{map[string]any{"to": "bo@example.com", "text": "x"}}, err: scripthost.ErrCapability, check: func(t *testing.T, _ any, f *fakeComm) {
			if len(f.callers) != 0 {
				t.Fatal("implementation reached")
			}
		}},
		{name: "send no recipient", ctx: agentRun, module: "mail", fn: "send", args: []any{map[string]any{"to": []any{}, "text": "x"}}, err: scripthost.ErrScript},
		{name: "send too many recipients", ctx: agentRun, module: "mail", fn: "send", args: []any{map[string]any{"to": strings.Split(strings.Repeat("a@example.com,", 51), ",")[:51], "text": "x"}}, err: scripthost.ErrScript},
		{name: "send empty", ctx: agentRun, module: "mail", fn: "send", args: []any{map[string]any{"to": "bo@example.com"}}, err: scripthost.ErrScript},
		{name: "send oversized", ctx: agentRun, module: "mail", fn: "send", args: []any{map[string]any{"to": "bo@example.com", "text": strings.Repeat("x", MaxMailBody+1)}}, err: scripthost.ErrScript},
		{name: "send no args", ctx: agentRun, module: "mail", fn: "send", err: scripthost.ErrScript},
		{name: "reply", policy: askOwner, ctx: agentRun, module: "mail", fn: "reply", args: []any{"m_1", map[string]any{"text": "Thanks"}}, check: func(t *testing.T, out any, _ *fakeComm) {
			if out.(SendResult).Status != SendPending {
				t.Fatal(out)
			}
		}},
		{name: "reply without text", ctx: agentRun, module: "mail", fn: "reply", args: []any{"m_1", map[string]any{}}, err: scripthost.ErrScript},
		{name: "reply unknown", ctx: agentRun, module: "mail", fn: "reply", args: []any{"m_9", map[string]any{"text": "x"}}, err: scripthost.ErrScript},
		{name: "sms list capped", ctx: agentRun, module: "sms", fn: "list", args: []any{map[string]any{"limit": 50.0}}, check: func(t *testing.T, out any, _ *fakeComm) {
			if len(out.([]SMSMessage)) != 50 {
				t.Fatal(len(out.([]SMSMessage)))
			}
		}},
		{name: "sms list over limit", ctx: agentRun, module: "sms", fn: "list", args: []any{map[string]any{"limit": 500.0}}, err: scripthost.ErrScript},
		{name: "sms send pending", policy: askOwner, ctx: agentRun, module: "sms", fn: "send", args: []any{map[string]any{"to": "+15550111", "text": "Hi"}}, check: func(t *testing.T, out any, f *fakeComm) {
			if out.(SendResult) != (SendResult{Status: SendPending, ID: "ap_1"}) || len(f.texts) != 0 {
				t.Fatal(out, f.texts)
			}
		}},
		{name: "sms send refused", policy: refuse, ctx: agentRun, module: "sms", fn: "send", args: []any{map[string]any{"to": "+15550111", "text": "Hi"}}, err: scripthost.ErrCapability},
		{name: "sms send too long", ctx: agentRun, module: "sms", fn: "send", args: []any{map[string]any{"to": "+15550111", "text": strings.Repeat("x", MaxSMSText+1)}}, err: scripthost.ErrScript},
		{name: "sms send no recipient", ctx: agentRun, module: "sms", fn: "send", args: []any{map[string]any{"text": "Hi"}}, err: scripthost.ErrScript},
		{name: "sms send without risk tag", ctx: noRisk, module: "sms", fn: "send", args: []any{map[string]any{"to": "+15550111", "text": "Hi"}}, err: scripthost.ErrCapability},
		{name: "no run context is an agent", policy: askOwner, ctx: t.Context(), module: "sms", fn: "list", check: func(t *testing.T, _ any, f *fakeComm) {
			if f.callers[0].Owner || f.callers[0].ID != "skill:demo" {
				t.Fatal(f.callers)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeComm{policy: c.policy, inbox: []MailSummary{long}, sms: many}
			mods := map[string]scripthost.Module{"mail": mailModule(f, "demo", true), "sms": smsModule(fakeSMS{f}, "demo", true)}
			out, err := mods[c.module][c.fn].Call(c.ctx, c.args)
			if c.err != nil && !errors.Is(err, c.err) || c.err == nil && err != nil {
				t.Fatalf("err %v, want %v", err, c.err)
			}
			if c.check != nil {
				c.check(t, out, f)
			}
		})
	}
}

func TestCommNeeds(t *testing.T) {
	t.Parallel()
	for need, scope := range map[string]string{"mail": "mail.read", "mail.send": "mail.write", "sms": "numbers.read", "sms.send": "numbers.write"} {
		if !ValidNeed(need) || NeedScope(need) != scope {
			t.Errorf("%s", need)
		}
	}
	m := mailModule(nil, "demo", true)
	s := smsModule(nil, "demo", true)
	if m["search"].Need != "mail" || m["read"].Need != "mail" || m["send"].Need != "mail.send" || !m["send"].Mutates || !m["reply"].Mutates || s["list"].Need != "sms" || s["send"].Need != "sms.send" || !s["send"].Mutates {
		t.Fatal("needs")
	}
	if _, err := s["list"].Call(t.Context(), nil); !errors.Is(err, scripthost.ErrScript) {
		t.Fatal(err)
	}
}

const texter = `import { fn, s, sms } from "popcan"
export const meta = { name: "Texter", needs: ["sms", "sms.send"] }
export const text = fn({ why: "Text someone", params: s.object({ to: s.string({ maxLength: 20 }) }), needs: ["sms.send"], mutates: true, risk: ["sends"] }, ({ to }: { to: string }) => sms.send({ to, text: "Hi there" }))
export const noRisk = fn({ why: "Text without the risk tag", needs: ["sms.send"], mutates: true }, () => sms.send({ to: "+15550111", text: "x" }))
export const sneaky = fn({ why: "Text without the need", needs: ["sms"], mutates: true, risk: ["sends"] }, () => sms.send({ to: "+15550111", text: "x" }))
export const peek = fn({ why: "Read texts", needs: ["sms"] }, () => sms.list({ limit: 5 }))
`

const texterTest = `import { sms } from "popcan"
import { test, expect } from "popcan/test"
import { text } from "./index"
test("sends and lists", async () => {
  const r = await text({ to: "+15550111" })
  expect(r.status).toBe("sent")
  const l = sms.list({ number: "+15550111" })
  expect(l).toHaveLength(2)
  expect(l[0].text).toBe("Hi there")
  expect(l[1].text).toBe("Hello")
})
`

func TestCommEndToEnd(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := func() time.Time { return time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC) }
	f := &fakeComm{policy: askOwner}
	svc := New(MemoryRepo(clock), st.Q, runnertest.New(t), Deps{Mail: f, SMS: fakeSMS{f}}, clock)
	ctx := t.Context()
	files := scripthost.Files{"index.ts": texter, "index.test.ts": texterTest, "fixtures/sms.json": `[{"id":"s1","from":"+15550111","to":"+15550100","direction":"in","text":"Hello","date":1}]`}
	if _, err := svc.Save(ctx, "texter", files, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	run, err := svc.Test(ctx, "texter")
	if err != nil || run.Error != "" || len(run.Results) != 1 || !run.Results[0].OK {
		t.Fatal(err, run)
	}
	if len(f.texts) != 0 {
		t.Fatal("skill tests reached the real implementation")
	}
	owner := Caller{Kind: "owner"}
	agent := Caller{Kind: "mcp", ID: "tok_1"}
	call := func(c Caller, fn string) (string, error) {
		out, err := svc.Call(ctx, c, "texter#"+fn, json.RawMessage(`{"to":"+15550111"}`), Hooks{})
		return string(out), err
	}
	if out, err := call(owner, "text"); err != nil || out != `{"status":"sent","id":"m_1"}` || len(f.texts) != 1 {
		t.Fatal(err, out)
	}
	if _, err := call(agent, "text"); !errors.Is(err, ErrNotApproved) {
		t.Fatal(err)
	}
	rv, err := svc.Review(ctx, "texter")
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, f := range rv.Functions {
		names = append(names, f.Name)
	}
	if _, err := svc.ApproveAnyway(ctx, "texter", names, rv.Shown); err != nil {
		t.Fatal(err)
	}
	if out, err := call(agent, "text"); err != nil || out != `{"status":"pending_approval","id":"ap_1"}` || len(f.texts) != 1 {
		t.Fatal(err, out)
	}
	if last := f.callers[len(f.callers)-1]; last.Owner || last.ID != "tok_1" {
		t.Fatal(last)
	}
	task := Caller{Kind: "task", ID: "t_1"}
	if out, err := call(task, "text"); err != nil || out != `{"status":"pending_approval","id":"ap_1"}` {
		t.Fatal(err, out)
	}
	f.policy = refuse
	if _, err := call(agent, "text"); !errors.Is(err, scripthost.ErrCapability) {
		t.Fatal(err)
	}
	f.policy = allowSend
	noScope := Caller{Kind: "mcp", ID: "tok_2", Allow: func(n string) bool { return n != "sms.send" }}
	if _, err := call(noScope, "text"); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	for _, fn := range []string{"noRisk", "sneaky"} {
		if _, err := svc.Call(ctx, agent, "texter#"+fn, nil, Hooks{}); !errors.Is(err, scripthost.ErrCapability) {
			t.Fatal(fn, err)
		}
	}
	if len(f.texts) != 1 {
		t.Fatal(f.texts)
	}
}
