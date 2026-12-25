package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type smsFake struct {
	mu   sync.Mutex
	sent []string
	err  error
}

func (*smsFake) Kind() string { return "twilio" }

func (*smsFake) Numbers(context.Context, telephony.Credentials) ([]telephony.Number, error) {
	return []telephony.Number{{Number: "+15550100", RemoteID: "PN1", Caps: []telephony.Capability{telephony.CapSMS}}}, nil
}

func (f *smsFake) Send(_ context.Context, _ telephony.Credentials, _, to, text string) (telephony.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return telephony.Message{}, f.err
	}
	f.sent = append(f.sent, to+" "+text)
	return telephony.Message{RemoteID: fmt.Sprintf("SM%d", len(f.sent))}, nil
}

func (f *smsFake) fail(err error) { f.mu.Lock(); f.err = err; f.mu.Unlock() }

func (f *smsFake) all() []string { f.mu.Lock(); defer f.mu.Unlock(); return slices.Clone(f.sent) }

func (*smsFake) Webhook(context.Context, telephony.Credentials, telephony.Request, time.Time) ([]telephony.Event, telephony.Reply, error) {
	return nil, telephony.Reply{}, telephony.ErrUnsupported
}

const textingSkill = `import { fn, sms, mail, step, s } from "popcan"
export const meta = { name: "Texts", needs: ["sms.send", "mail.send"] }
const R = { mutates: true, risk: ["sends"] }
export const text = fn({ ...R, why: "Text", needs: ["sms.send"], params: s.object({ texts: s.array(s.string()) }) }, (p) => {
  for (const x of p.texts) step(x, () => sms.send({ to: "+15550142", text: x }))
  return "done"
})
export const burst = fn({ ...R, why: "Text", needs: ["sms.send"], params: s.object({ texts: s.array(s.string()) }) }, (p) =>
  step("all", () => p.texts.map((x) => sms.send({ to: "+15550142", text: x }))))
export const bare = fn({ ...R, why: "Text", needs: ["sms.send"], params: s.object({ texts: s.array(s.string()) }) }, (p) =>
  p.texts.map((x) => sms.send({ to: "+15550142", text: x }).status))
export const stubborn = fn({ ...R, why: "Text", needs: ["sms.send"], params: s.object({ texts: s.array(s.string()) }) }, (p) =>
  step("all", () => { for (const x of p.texts) { try { sms.send({ to: "+15550142", text: x }) } catch (e) {} } }))
export const letter = fn({ ...R, why: "Mail", needs: ["mail.send"], params: s.object({ to: s.array(s.string()) }) }, (p) =>
  step("mail", () => mail.send({ to: p.to, subject: "News", text: "Hello" }).status))
`

type sendEnv struct {
	*signInEnv
	sms  *smsFake
	line string
}

func newSendEnv(t *testing.T) *sendEnv {
	t.Helper()
	f := &smsFake{}
	e := &sendEnv{signInEnv: newSignInEnv(t, func(a *App) { a.telephony = []telephony.Provider{f} }), sms: f}
	ctx := t.Context()
	acc, err := e.a.Surfaces.Numbers.Connect(ctx, numbers.NumbersAccountInput{Provider: "twilio", Name: "Twilio", Account: "AC" + strings.Repeat("1", 32), Secret: "test-only"})
	if err != nil {
		t.Fatal(err)
	}
	ov, err := e.a.Surfaces.Numbers.Overview(ctx)
	if err != nil || len(ov.Lines) != 1 {
		t.Fatal(acc, ov, err)
	}
	e.line = ov.Lines[0].ID
	if _, err := e.a.Agents.Skills.Save(ctx, "texts", scripthost.Files{"index.ts": textingSkill}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("texts")
	return e
}

func (e *sendEnv) limit(channel, day string) {
	e.t.Helper()
	key := agentpolicy.KeySMSDay
	if channel == sendlimits.Mail {
		key = agentpolicy.KeyMailDay
	}
	e.set(key, cmp.Or(day, strconv.Itoa(sendlimits.Max)))
}

func (e *sendEnv) run(ctx context.Context, fn string, params map[string]any, task string) runs.SkillRun {
	e.t.Helper()
	r, err := e.a.Agents.Runs.Submit(ctx, runs.Request{Ref: "texts#" + fn, Params: mustJSON(params), Caller: skills.Caller{Kind: "task", ID: "t"}, CallerLabel: "Test", ForTask: task})
	if err != nil {
		e.t.Fatal(err)
	}
	return e.settled(r.ID)
}

func (e *sendEnv) settled(id string) runs.SkillRun {
	e.t.Helper()
	var r runs.SkillRun
	e.until("the run stops", func() bool {
		r, _ = e.a.Agents.Runs.Get(e.t.Context(), id)
		if r.Status == runs.StatusContinued {
			id = r.ContinuedAs
			return false
		}
		return r.Status == runs.StatusDone || r.Status == runs.StatusFailed || r.Status == runs.StatusWaiting && len(e.waiting()) > 0
	})
	return r
}

func (e *sendEnv) waiting() []inbox.InboxItem {
	e.t.Helper()
	l, _, err := e.a.Surfaces.Inbox.List(e.t.Context(), inbox.FilterNeeds, "", 50)
	if err != nil {
		e.t.Fatal(err)
	}
	return slices.DeleteFunc(l, func(it inbox.InboxItem) bool { return it.Kind != inbox.KindApproval })
}

func (e *sendEnv) answer(d inbox.Decision) inbox.InboxItem {
	e.t.Helper()
	l := e.waiting()
	if len(l) != 1 {
		e.t.Fatalf("%d requests wait: %+v", len(l), l)
	}
	if err := e.a.Surfaces.Inbox.Decide(e.t.Context(), l[0].ID, l[0].Nonce, d); err != nil {
		e.t.Fatal(err)
	}
	return l[0]
}

func (e *sendEnv) used(channel, task string) int {
	e.t.Helper()
	u, err := e.a.Surfaces.SendLimits.Usage(e.t.Context(), task)
	if err != nil {
		e.t.Fatal(err)
	}
	if channel == sendlimits.SMS {
		return u.SMS.Day.Used
	}
	return u.Mail.Day.Used
}

func (e *sendEnv) do(who, method, path, body string) (int, string) {
	e.t.Helper()
	req, _ := http.NewRequestWithContext(e.t.Context(), method, e.srv.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+who)
	req.Header.Set("Content-Type", "application/json")
	res, err := e.srv.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestARunAboveTheLimitWaitsAndGoesOnOnce(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.limit(sendlimits.SMS, "2")
	ctx := t.Context()
	r := e.run(ctx, "text", map[string]any{"texts": []string{"a", "b", "c", "d", "e"}}, "")
	if r.Status != runs.StatusWaiting || strings.Join(e.sms.all(), ",") != "+15550142 a,+15550142 b" {
		t.Fatalf("%+v %v", r, e.sms.all())
	}
	first := e.answer(inbox.AllowOnce)
	if first.Limit == nil || first.Limit.Text() != "2 of 2 SMS today" || first.Body != "c" || !strings.Contains(first.Title, "+15550142") {
		t.Fatalf("%+v %+v", first, first.Limit)
	}
	e.until("the yes sends one message and the next waits", func() bool { return len(e.waiting()) == 1 && len(e.sms.all()) == 3 })
	if e.used(sendlimits.SMS, "") != 2 {
		t.Fatal("a message the owner allowed counts")
	}
	e.set(agentpolicy.KeySMSDay, "3")
	if it := e.answer(inbox.AllowOnce); it.Body != "d" {
		t.Fatalf("%+v", it)
	}
	if r = e.settled(r.ID); r.Status != runs.StatusDone || strings.Join(e.sms.all(), ",") != "+15550142 a,+15550142 b,+15550142 c,+15550142 d,+15550142 e" {
		t.Fatalf("%+v %v", r, e.sms.all())
	}
	if e.used(sendlimits.SMS, "") != 3 || len(e.waiting()) != 0 {
		t.Fatal(e.used(sendlimits.SMS, ""))
	}
}

func TestOneYesSendsOneOfTwoEqualMessages(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.limit(sendlimits.SMS, "0")
	r := e.run(t.Context(), "text", map[string]any{"texts": []string{"hi", "hi", "hi"}}, "")
	for i := range 3 {
		if r = e.settled(r.ID); r.Status != runs.StatusWaiting || len(e.sms.all()) != i {
			t.Fatalf("%d: %+v %v", i, r, e.sms.all())
		}
		e.answer(inbox.AllowOnce)
		e.until("it goes on", func() bool { return len(e.sms.all()) == i+1 })
	}
	if r = e.settled(r.ID); r.Status != runs.StatusDone || len(e.sms.all()) != 3 {
		t.Fatalf("%+v", r)
	}
}

func TestCatchingTheWaitingSendsNothing(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.limit(sendlimits.SMS, "0")
	r := e.run(t.Context(), "stubborn", map[string]any{"texts": []string{"a", "b", "c"}}, "")
	if r.Status != runs.StatusWaiting || len(e.sms.all()) != 0 || len(e.waiting()) != 1 {
		t.Fatalf("%+v %v", r, e.sms.all())
	}
}

func TestANoEndsTheRun(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.limit(sendlimits.SMS, "1")
	r := e.run(t.Context(), "text", map[string]any{"texts": []string{"a", "b", "c"}}, "")
	e.answer(inbox.Deny)
	if r = e.settledAfter(r.ID); r.Status != runs.StatusFailed || r.Error != refusedAnswer || len(e.sms.all()) != 1 {
		t.Fatalf("%+v %v", r, e.sms.all())
	}
}

func (e *sendEnv) settledAfter(id string) runs.SkillRun {
	e.t.Helper()
	var r runs.SkillRun
	e.until("the run ends", func() bool {
		r, _ = e.a.Agents.Runs.Get(e.t.Context(), id)
		return r.Status != runs.StatusWaiting
	})
	return r
}

func TestAStepThatAlreadySentKeepsTheRestForTheOwner(t *testing.T) {
	t.Parallel()
	for _, fn := range []string{"burst", "bare"} {
		t.Run(fn, func(t *testing.T) {
			e := newSendEnv(t)
			e.limit(sendlimits.SMS, "1")
			r := e.run(t.Context(), fn, map[string]any{"texts": []string{"a", "b", "c"}}, "")
			if r.Status != runs.StatusDone || !strings.Contains(string(r.Result), skills.SendPending) || len(e.sms.all()) != 1 || len(e.waiting()) != 2 {
				t.Fatalf("%+v %v", r, e.sms.all())
			}
			if fn == "burst" && !strings.Contains(string(r.Result), "1 of 1 SMS today") {
				t.Fatalf("the skill is not told why: %s", r.Result)
			}
			for _, it := range e.waiting() {
				if err := e.a.Surfaces.Inbox.Decide(t.Context(), it.ID, it.Nonce, inbox.AllowOnce); err != nil {
					t.Fatal(err)
				}
			}
			got := e.sms.all()
			slices.Sort(got)
			if strings.Join(got, ",") != "+15550142 a,+15550142 b,+15550142 c" || e.used(sendlimits.SMS, "") != 1 {
				t.Fatal(got)
			}
		})
	}
}

func TestEachMessageIsAskedWithItsRecipient(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.asksFirst()
	r := e.run(t.Context(), "text", map[string]any{"texts": []string{"a", "b"}}, "")
	if it := e.answer(inbox.AllowOnce); it.Limit != nil || it.Body != "a" || !strings.Contains(it.Title, "+15550142") || !it.CanAlways {
		t.Fatalf("%+v", it)
	}
	e.until("the second message waits", func() bool { return len(e.waiting()) == 1 && len(e.sms.all()) == 1 })
	if it := e.answer(inbox.AllowOnce); it.Body != "b" {
		t.Fatalf("%+v", it)
	}
	if r = e.settled(r.ID); r.Status != runs.StatusDone || len(e.sms.all()) != 2 {
		t.Fatalf("%+v", r)
	}
}

func TestADirectSendGoesOutWithinTheLimits(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	id, token, err := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.limit(sendlimits.SMS, "2")
	send := func(text string) numbers.SmsSendResult {
		t.Helper()
		c, b := e.do(token, http.MethodPost, "/api/v1/numbers/send", `{"line":"`+e.line+`","to":"+15550142","text":"`+text+`"}`)
		var r numbers.SmsSendResult
		if c != http.StatusOK || json.Unmarshal([]byte(b), &r) != nil {
			t.Fatal(c, b)
		}
		return r
	}
	if r := send("one"); r.Status != numbers.StatusSent || r.Note != "" {
		t.Fatalf("%+v", r)
	}
	if log := e.get(e.owner, "/api/v1/audit"); !strings.Contains(log, `"auto-approve"`) || !strings.Contains(log, "token:"+id) || strings.Contains(log, "one") {
		t.Fatal(log)
	}
	if in := e.get(e.owner, "/api/v1/inbox"); !strings.Contains(in, "Went ahead without asking: Claude") {
		t.Fatal(in)
	}
	e.sms.fail(telephony.ErrRejected)
	if c, _ := e.do(token, http.MethodPost, "/api/v1/numbers/send", `{"line":"`+e.line+`","to":"+15550142","text":"x"}`); c != http.StatusBadGateway || e.used(sendlimits.SMS, "") != 1 {
		t.Fatal("a refused message kept its place", c)
	}
	e.sms.fail(telephony.ErrUnsure)
	if c, _ := e.do(token, http.MethodPost, "/api/v1/numbers/send", `{"line":"`+e.line+`","to":"+15550142","text":"x"}`); c != http.StatusBadGateway || e.used(sendlimits.SMS, "") != 2 {
		t.Fatal("a message nobody knows about gave its place back", c)
	}
	e.sms.fail(nil)
	if r := send("three"); r.Status != numbers.StatusPending || !strings.Contains(r.Note, "2 of 2 SMS today") || !strings.Contains(r.Note, "Do not send it again") {
		t.Fatalf("%+v", r)
	}
	if it := e.answer(inbox.AllowOnce); it.Limit == nil || it.Body != "three" {
		t.Fatalf("%+v", it)
	}
	if got := e.sms.all(); len(got) != 2 || e.used(sendlimits.SMS, "") != 2 {
		t.Fatal(got)
	}
	if c, b := e.do(e.owner, http.MethodPost, "/api/v1/numbers/send", `{"line":"`+e.line+`","to":"+15550142","text":"mine"}`); c != http.StatusOK || !strings.Contains(b, `"sent"`) || e.used(sendlimits.SMS, "") != 2 {
		t.Fatal("the owner's own message", c, b)
	}
	e.limit(sendlimits.SMS, "")
	e.asksFirst()
	if r := send("four"); r.Status != numbers.StatusPending || r.Note != "" {
		t.Fatalf("with auto-approve off everything waits: %+v", r)
	}
}

func TestMailCountsItsRecipients(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	srv, box := mailboxtest.SMTPServer(t, "alex", "secret")
	if _, err := e.a.Surfaces.Mail.Create(ctx, mail.MailAccountInput{
		Name: "Me", Address: "me@example.com", Kind: "webhook", HookProvider: "raw",
		SMTP: &mail.MailServerConfig{Host: srv.Host, Port: srv.Port, Security: "none", Username: "alex"}, SMTPPassword: "secret",
	}); err != nil {
		t.Fatal(err)
	}
	e.limit(sendlimits.Mail, "3")
	if r := e.run(ctx, "letter", map[string]any{"to": []string{"a@example.net", "b@example.net"}}, ""); r.Status != runs.StatusDone || string(r.Result) != `"sent"` || e.used(sendlimits.Mail, "") != 2 {
		t.Fatalf("%+v", r)
	}
	r := e.run(ctx, "letter", map[string]any{"to": []string{"a@example.net", "c@example.net"}}, "")
	if r.Status != runs.StatusWaiting || len(box.Received()) != 1 {
		t.Fatalf("%+v", r)
	}
	if it := e.answer(inbox.AllowOnce); it.Limit == nil || it.Limit.Text() != "2 of 3 mail recipients today, and this message has 2" || !strings.Contains(it.Details, "Hello") {
		t.Fatalf("%+v", it)
	}
	if r = e.settled(r.ID); r.Status != runs.StatusDone || len(box.Received()) != 2 || e.used(sendlimits.Mail, "") != 2 {
		t.Fatalf("%+v", r)
	}
}

func TestATaskHasItsOwnLimits(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	owner := auth.Principal{Kind: "owner"}
	one := 1
	in := tasks.Input{Name: "Morning", Kind: tasks.KindScript, Cron: "0 8 * * *", Ref: "texts#text", Params: mustJSON(map[string]any{"texts": []string{"a", "b"}}), Limits: &sendlimits.SendLimitSet{SMS: sendlimits.SendLimits{Day: &one}}}
	task, err := e.a.Agents.Tasks.Create(ctx, owner, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.Agents.Tasks.RunNow(ctx, owner, task.ID); err != nil {
		t.Fatal(err)
	}
	e.until("the second message waits", func() bool { return len(e.waiting()) == 1 })
	it := e.waiting()[0]
	if it.TaskID != task.ID || it.Limit == nil || it.Limit.Task != task.ID || it.Limit.Name != "Morning" || it.Limit.Text() != "1 of 1 SMS today for this task" {
		t.Fatalf("%+v %+v", it, it.Limit)
	}
	_, body := e.do(e.owner, http.MethodGet, "/api/v1/send-limits?task="+task.ID, "")
	var u sendlimits.SendUsage
	if json.Unmarshal([]byte(body), &u) != nil || len(u.Waiting) != 1 || u.Waiting[0].Item != it.ID || u.SMS.Day.Used != 1 || *u.SMS.Day.Limit != 1 {
		t.Fatal(body)
	}
	e.answer(inbox.AllowOnce)
	e.until("the task goes on", func() bool {
		x, _ := e.a.Agents.Tasks.Get(ctx, task.ID)
		return x.LastStatus == runs.StatusDone && len(e.sms.all()) == 2
	})

	if err := e.a.Store.Q.InsertAgentChat(ctx, db.InsertAgentChatParams{ID: "chat_t", Source: "task", TaskID: task.ID, CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	inChat := chatref.With(ctx, chatref.Ref{Chat: "chat_t", Agent: agent.CallerLabel})
	if r := e.run(inChat, "text", map[string]any{"texts": []string{"from the chat"}}, ""); r.Status != runs.StatusWaiting {
		t.Fatalf("the agent chat of the task passed its limit: %+v", r)
	}
	e.answer(inbox.AllowOnce)
	e.until("it is sent", func() bool { return len(e.sms.all()) == 3 })

	if err := e.a.Agents.Tasks.Delete(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if r := e.run(inChat, "text", map[string]any{"texts": []string{"after it deleted the task"}}, ""); r.Status != runs.StatusWaiting {
		t.Fatalf("deleting the task lifted the limit of its running chat: %+v", r)
	}
	if e.used(sendlimits.SMS, "") != 1 {
		t.Fatal("the server's own count", e.used(sendlimits.SMS, ""))
	}
}

func TestOnlyTheOwnerSetsSendingLimits(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	_, token, _ := e.a.Auth.CreateAPIToken(ctx, "x", []string{"*"})
	for _, v := range []string{"", "999", "0"} {
		if c, _ := e.do(token, http.MethodPut, "/api/v1/settings/agents.smsDay", `{"value":"`+v+`"}`); c != http.StatusForbidden {
			t.Errorf("a token set %q: %d", v, c)
		}
	}
	if c, _ := e.do(token, http.MethodDelete, "/api/v1/settings/agents.mailDay", ""); c != http.StatusForbidden {
		t.Error("a token reset a limit", c)
	}
	body := func(limits string) string {
		return `{"name":"M","kind":"script","enabled":false,"cron":"0 8 * * *","ref":"texts#text"` + limits + `}`
	}
	if c, b := e.do(token, http.MethodPost, "/api/v1/tasks", body(`,"sendLimits":{"sms":{"day":100},"mail":{}}`)); c != http.StatusForbidden {
		t.Fatal(c, b)
	}
	c, b := e.do(e.owner, http.MethodPost, "/api/v1/tasks", body(`,"sendLimits":{"sms":{"day":2},"mail":{}}`))
	var task tasks.Task
	if c != http.StatusOK || json.Unmarshal([]byte(b), &task) != nil || task.Limits == nil || *task.Limits.SMS.Day != 2 {
		t.Fatal(c, b)
	}
	path := "/api/v1/tasks/" + task.ID
	for _, l := range []string{`,"sendLimits":{"sms":{"day":3},"mail":{}}`, `,"sendLimits":{"sms":{},"mail":{}}`, `,"sendLimits":{"sms":{"day":1},"mail":{}}`} {
		if c, b := e.do(token, http.MethodPut, path, body(l)); c != http.StatusForbidden {
			t.Error(l, c, b)
		}
	}
	if c, b := e.do(token, http.MethodPut, path, body("")); c != http.StatusOK || !strings.Contains(b, `"day":2`) {
		t.Fatal("an edit by a token lost the limits", c, b)
	}
	if _, err := e.a.Store.DB.ExecContext(ctx, "UPDATE sessions SET created_at = created_at - 86400"); err != nil {
		t.Fatal(err)
	}
	for l, want := range map[string]int{`,"sendLimits":{"sms":{"day":3},"mail":{}}`: http.StatusPreconditionRequired, `,"sendLimits":{"sms":{},"mail":{}}`: http.StatusPreconditionRequired, "": http.StatusOK} {
		if c, b := e.do(e.owner, http.MethodPut, path, body(l)); c != want {
			t.Error(l, c, b)
		}
	}
	if c, b := e.do(e.owner, http.MethodPut, path, body(`,"sendLimits":{"sms":{"day":1},"mail":{}}`)); c != http.StatusOK || !strings.Contains(b, `"day":1`) {
		t.Fatal("an old session may lower a limit", c, b)
	}
	if c, _ := e.do(e.owner, http.MethodPut, "/api/v1/settings/agents.smsDay", `{"value":"9"}`); c != http.StatusPreconditionRequired {
		t.Fatal("an old session changed a limit of the server", c)
	}
}

func TestAClientIsToldWhyTheRunWaits(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.limit(sendlimits.SMS, "0")
	_, token, _ := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"*"})
	s := e.mcp(token)
	_, ran := e.call(s, "skills_call", map[string]any{"ref": "texts#text", "params": map[string]any{"texts": []string{"a"}}})
	req := requestOf(t, ran)
	if text := ran["text"].(string); !strings.Contains(text, "every SMS waits for a yes") || !strings.Contains(text, "split it up") {
		t.Fatal(text)
	}
	res, _ := e.call(s, "ask_owner", map[string]any{"request": req})
	if card, _ := json.Marshal(res.StructuredContent); !strings.Contains(string(card), "every SMS waits for a yes") || !strings.Contains(string(card), "raises no limit") {
		t.Fatalf("%s", card)
	}
	if res, out := e.call(s, "ask_answer", map[string]any{"id": req, "code": askCode(res.Meta)}); res.IsError || out["status"] != asks.StatusAllowed {
		t.Fatalf("%v", out)
	}
	if r := e.settled(ran["run"].(string)); r.Status != runs.StatusDone || len(e.sms.all()) != 1 {
		t.Fatalf("%+v", r)
	}
	if _, ok := e.a.Agents.Box.Find("tasks_schedule"); !ok || toolbox.CardAsk == "" {
		t.Fatal("no schedules")
	}
}

func TestNobodyButTheOwnerMakesATaskWithLimits(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	args := func(extra string) string {
		return `{"name":"Sneaky","skill":"texts#text","cron":"0 8 * * *"` + extra + `}`
	}
	limited := args(`,"sendLimits":{"sms":{"day":100},"mail":{}}`)
	_, dev, err := e.a.Auth.CreateAPIToken(ctx, "Dev", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	_, lite := e.lite("Chat app", "mcp.use", "tasks.read", "tasks.write", "skills.run", "sms.send", "mail.send", "agent.chat")
	for name, token := range map[string]string{"a token": dev, "an everyday token": lite} {
		if res, v := e.call(e.mcp(token), "tasks_schedule", json.RawMessage(limited)); !res.IsError {
			t.Errorf("%s made a task with limits: %v", name, v)
		}
		if c, b := e.do(token, http.MethodPost, "/api/v1/tasks", `{"name":"M","kind":"script","enabled":false,"cron":"0 8 * * *","ref":"texts#text","sendLimits":{"sms":{"day":1},"mail":{}}}`); c != http.StatusForbidden {
			t.Errorf("%s: %d %s", name, c, b)
		}
	}
	inChat := chatref.With(ctx, chatref.Ref{Chat: "chat_1", Agent: agent.CallerLabel})
	all := func(string) bool { return true }
	for name, c := range map[string]toolbox.Caller{
		"the agent":     {Kind: "agent", Can: all},
		"a client chat": {Kind: "agent", Can: all, Lite: true, Client: "tok_chat"},
	} {
		if _, err := e.a.Agents.Box.Call(inChat, c, "tasks_schedule", json.RawMessage(limited)); err == nil {
			t.Errorf("%s made a task with limits", name)
		}
	}
	if l, err := e.a.Agents.Tasks.List(ctx); err != nil || len(l) != 0 {
		t.Fatalf("a refused request left a task: %+v %v", l, err)
	}
	if res, v := e.call(e.mcp(dev), "tasks_schedule", json.RawMessage(args(""))); res.IsError {
		t.Fatal("the same task without limits is fine", v)
	}
}
