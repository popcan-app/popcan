package app

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

const payingSkill = `import { ask, fn, devices, step, s } from "popcan"
const N = ["devices.control", "apps:com.example.shop"]
export const meta = { name: "Shop", app: "com.example.shop", needs: N }
export const pay = fn({ why: "Pay for the order", mutates: true, risk: ["pays"], needs: N, params: s.object({ amount: s.number(), size: s.enum(["M", "L"]) }) }, (p) => {
  step("pay", () => { ask.payment({ amount: p.amount, currency: "EUR", to: "Shop", for: "Order 7" }); devices.tap({ x: 7, y: 7 }) })
  return "paid " + p.size
})
export const drop = fn({ why: "Empty the cart", mutates: true, risk: ["deletes"], needs: N }, () => { devices.tap({ x: 9, y: 9 }); return "empty" })
`

func (e *signInEnv) payingSkill() {
	e.t.Helper()
	if _, err := e.a.Agents.Skills.Save(e.t.Context(), "com-example-shop", scripthost.Files{"index.ts": payingSkill}, "x", "Agent"); err != nil {
		e.t.Fatal(err)
	}
	e.approve("com-example-shop")
}

func (e *signInEnv) set(key, value string) {
	e.t.Helper()
	if err := e.a.Settings.Set(e.t.Context(), key, value); err != nil {
		e.t.Fatal(err)
	}
}

func (e *signInEnv) taps() int {
	n := 0
	for _, m := range e.dev.Calls() {
		if m == "input.tap" || m == "input.gesture" {
			n++
		}
	}
	return n
}

func (e *signInEnv) ended(id string) runs.SkillRun {
	e.t.Helper()
	var r runs.SkillRun
	e.until("the run ends", func() bool {
		r, _ = e.a.Agents.Runs.Get(e.t.Context(), id)
		if r.Status == runs.StatusContinued {
			id = r.ContinuedAs
			return false
		}
		return r.Status == runs.StatusDone || r.Status == runs.StatusFailed
	})
	return r
}

func requestOf(t *testing.T, out map[string]any) string {
	t.Helper()
	l, _ := out["requests"].([]any)
	if out["status"] != runs.StatusWaiting || len(l) != 1 {
		t.Fatalf("%v", out["text"])
	}
	return l[0].(map[string]any)["id"].(string)
}

func askCode(meta map[string]any) string {
	m, _ := meta[toolbox.CardAsk].(map[string]any)
	s, _ := m["code"].(string)
	return s
}

func TestAPaymentIsConfirmedOnACard(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.payingSkill()
	id, token, err := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	s := e.mcp(token)
	args := map[string]any{"ref": "com-example-shop#pay", "params": map[string]any{"amount": 12.5, "size": "M"}}
	_, ran := e.call(s, "skills_call", args)
	req := requestOf(t, ran)
	if e.taps() != 0 {
		t.Fatal("paid before the owner answered")
	}
	res, shown := e.call(s, "ask_owner", map[string]any{"request": req})
	card, _ := json.Marshal(res.StructuredContent)
	code := askCode(res.Meta)
	if code == "" || strings.Contains(string(card)+shown["text"].(string), code) {
		t.Fatalf("the code is missing or in the open: %s", card)
	}
	for _, want := range []string{`"amount":"12.50"`, `"currency":"EUR"`, `"to":"Shop"`, `"text":"Order 7"`, e.srv.URL + "/inbox/"} {
		if !strings.Contains(string(card), want) {
			t.Errorf("the card lacks %s: %s", want, card)
		}
	}
	_, other, _ := e.a.Auth.CreateAPIToken(ctx, "Other", []string{"*"})
	if res, out := e.call(e.mcp(other), "ask_answer", map[string]any{"id": req, "code": code}); !res.IsError {
		t.Fatalf("another client used the code: %v", out)
	}
	if res, out := e.call(s, "ask_answer", map[string]any{"id": req, "code": code}); res.IsError || out["status"] != asks.StatusAllowed {
		t.Fatalf("%v", out)
	}
	if r := e.ended(ran["run"].(string)); r.Status != runs.StatusDone || string(r.Result) != `"paid M"` {
		t.Fatalf("%+v", r)
	}
	if e.taps() != 1 {
		t.Fatalf("paid %d times", e.taps())
	}
	if res, _ := e.call(s, "ask_answer", map[string]any{"id": req, "code": code}); !res.IsError {
		t.Fatal("the code worked twice")
	}
	if log := e.get(e.owner, "/api/v1/audit"); !strings.Contains(log, "ask-allow") || !strings.Contains(log, "token:"+id) || !strings.Contains(log, "12.50:EUR") || strings.Contains(log, code) {
		t.Fatal(log)
	}

	_, again := e.call(s, "skills_call", args)
	second := requestOf(t, again)
	res, _ = e.call(s, "ask_owner", map[string]any{"request": second})
	if out, _ := e.call(s, "ask_answer", map[string]any{"id": second, "code": code}); !out.IsError {
		t.Fatal("the code of one payment answered another")
	}
	if out, _ := e.call(s, "ask_answer", map[string]any{"id": second, "code": askCode(res.Meta)}); !out.IsError {
		t.Fatal("a wrong guess did not use up the code")
	}
	res, _ = e.call(s, "ask_owner", map[string]any{"request": second})
	if out, v := e.call(s, "ask_answer", map[string]any{"id": second, "code": askCode(res.Meta), "deny": true}); out.IsError {
		t.Fatal(v)
	}
	if r := e.ended(again["run"].(string)); r.Status != runs.StatusFailed || r.Error != refusedAnswer || e.taps() != 1 {
		t.Fatalf("%+v, %d taps", r, e.taps())
	}
}

func TestWhoGetsTheCodeOfAPayment(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.payingSkill()
	mk := func(autonomous bool) string {
		id, token, err := e.a.Auth.CreateAPIToken(ctx, "x", []string{"*"})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.a.Auth.MarkAutonomous(ctx, id, autonomous); err != nil {
			t.Fatal(err)
		}
		return token
	}
	for _, tc := range []struct {
		name  string
		token string
		code  bool
	}{{"a person's client", mk(false), true}, {"an autonomous token", mk(true), false}, {"the owner's own session", e.owner, false}} {
		t.Run(tc.name, func(t *testing.T) {
			s := e.mcp(tc.token)
			_, ran := e.call(s, "skills_call", map[string]any{"ref": "com-example-shop#pay", "params": map[string]any{"amount": 3, "size": "L"}})
			req := requestOf(t, ran)
			res, out := e.call(s, "ask_owner", map[string]any{"request": req})
			if got := askCode(res.Meta); (got != "") != tc.code {
				t.Fatalf("code=%q", got)
			}
			if !strings.Contains(out["link"].(string), "/inbox/inb_") {
				t.Fatalf("no link: %v", out)
			}
			if tc.code {
				return
			}
			if res, _ := e.call(s, "ask_answer", map[string]any{"id": req, "code": e.a.Surfaces.Asks.Code(ctx, "token:x", req)}); !res.IsError {
				t.Fatal("it answered for the owner")
			}
		})
	}
}

func TestAutomaticPaymentsKeepToTheLimits(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.payingSkill()
	e.set("agents.spend", "limit")
	e.set("agents.payLimit", "20")
	e.set("agents.payDayLimit", "30")
	pay := func(amount float64) runs.SkillRun {
		t.Helper()
		r, err := e.a.Agents.Runs.Submit(ctx, runs.Request{Ref: "com-example-shop#pay", Params: mustJSON(map[string]any{"amount": amount, "size": "M"}), Caller: skillsOwner, CallerLabel: "You"})
		if err == nil {
			r, err = e.a.Agents.Runs.Wait(ctx, r.ID, 20*time.Second)
		}
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, tc := range []struct {
		amount float64
		status string
	}{{20, runs.StatusDone}, {20.01, runs.StatusWaiting}, {10.5, runs.StatusWaiting}, {10, runs.StatusDone}, {0.01, runs.StatusWaiting}} {
		if r := pay(tc.amount); r.Status != tc.status {
			t.Fatalf("%v: %+v", tc.amount, r)
		}
	}
	if e.taps() != 2 {
		t.Fatalf("paid %d times", e.taps())
	}
	if log := e.get(e.owner, "/api/v1/audit"); strings.Count(log, `"auto-pay"`) != 2 {
		t.Fatal(log)
	}
	items, _, err := e.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, it := range items {
		if strings.HasPrefix(it.Title, "Paid without asking: ") {
			seen++
			if it.Unread || it.Kind != inbox.KindInfo {
				t.Errorf("it calls for the owner: %+v", it)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("%d payments in the Inbox", seen)
	}
}

func TestDeletesFollowTheSwitch(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.payingSkill()
	task, err := e.a.Agents.Tasks.Create(ctx, auth.Principal{Kind: "owner"}, tasks.Input{Name: "Drop", Kind: tasks.KindScript, Enabled: true, Cron: "0 8 * * *", Ref: "com-example-shop#drop"})
	if err != nil {
		t.Fatal(err)
	}
	latest := func(want string) runs.SkillRun {
		t.Helper()
		if _, err := e.a.Agents.Tasks.RunNow(ctx, auth.Principal{Kind: "owner"}, task.ID); err != nil {
			t.Fatal(err)
		}
		var r runs.SkillRun
		e.until(want, func() bool {
			l, _ := e.a.Agents.Runs.List(ctx, "", task.ID, 10)
			i := slices.IndexFunc(l, func(x runs.SkillRun) bool { return x.Status == want && x.ID != r.ID })
			if i >= 0 {
				r = l[i]
			}
			return i >= 0
		})
		return r
	}
	latest(runs.StatusDone)
	if e.taps() != 1 || !strings.Contains(e.get(e.owner, "/api/v1/audit"), `"auto-approve"`) || !strings.Contains(e.get(e.owner, "/api/v1/inbox"), "Went ahead without asking") {
		t.Fatal("the delete did not go ahead on the record")
	}
	e.asksFirst()
	r := latest(runs.StatusWaiting)
	e.until("the phone is free", func() bool { return len(e.a.Works.List()) == 0 })
	asked := e.a.Surfaces.Asks.OfRun(ctx, r.ID)
	if len(asked) != 1 || asked[0].Kind != asks.KindConfirm || e.taps() != 1 {
		t.Fatalf("%+v", asked)
	}
	if got := e.a.requestOf(ctx, r.ID); got == "" || got != asked[0].Item || e.a.requestOf(ctx, "") != "" {
		t.Fatalf("the run waits for %q, not %q", asked[0].Item, got)
	}
	it, err := e.a.Surfaces.Inbox.Get(ctx, asked[0].Item)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.a.Surfaces.Inbox.Decide(ctx, it.ID, it.Nonce, inbox.AllowOnce); err != nil {
		t.Fatal(err)
	}
	if r := e.ended(r.ID); r.Status != runs.StatusDone || e.taps() != 2 {
		t.Fatalf("%+v, %d taps", r, e.taps())
	}
}

func TestMissingParametersAreAskedOnACard(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.payingSkill()
	_, token, _ := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"*"})
	s := e.mcp(token)
	res, asked := e.call(s, "ask_owner", map[string]any{"skill": "com-example-shop#pay", "params": map[string]any{"amount": 5}})
	card, _ := json.Marshal(res.StructuredContent)
	if res.IsError || !strings.Contains(string(card), `"options":[{"label":"M"},{"label":"L"}]`) || strings.Contains(string(card), `"name":"amount"`) {
		t.Fatalf("%s %v", card, asked)
	}
	for _, bad := range []string{`{"size":"XXL"}`, `{"size":"M","amount":900}`, `{}`, `M`} {
		res, _ = e.call(s, "ask_answer", map[string]any{"id": asked["id"], "code": askCode(res.Meta), "answer": bad})
		if !res.IsError {
			t.Fatalf("%s was taken", bad)
		}
		res, _ = e.call(s, "ask_owner", map[string]any{"id": asked["id"], "waitMs": 1})
	}
	if res, out := e.call(s, "ask_answer", map[string]any{"id": asked["id"], "code": askCode(res.Meta), "answer": `{"size":"L"}`}); res.IsError {
		t.Fatal(out)
	}
	_, done := e.call(s, "ask_owner", map[string]any{"id": asked["id"]})
	if v, _ := json.Marshal(done["values"]); done["status"] != asks.StatusAnswered || string(v) != `{"size":"L"}` {
		t.Fatalf("%v", done)
	}
}

func TestOnlyTheOwnerChangesApprovals(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	_, token, _ := e.a.Auth.CreateAPIToken(t.Context(), "x", []string{"*"})
	put := func(who, key, value string) int {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, e.srv.URL+"/api/v1/settings/"+key, strings.NewReader(`{"value":"`+value+`"}`))
		req.Header.Set("Authorization", "Bearer "+who)
		req.Header.Set("Content-Type", "application/json")
		res, err := e.srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	before := e.a.agentPolicy(t.Context())
	for key, v := range map[string]string{"agents.work": "false", "agents.send": "limit", "agents.spend": "limit", "agents.payLimit": "900", "agents.payDayLimit": "900", "agents.payCurrency": "USD"} {
		if c := put(token, key, v); c < 400 {
			t.Errorf("a token changed %s: %d", key, c)
		}
	}
	if got := e.a.agentPolicy(t.Context()); got != before {
		t.Fatalf("%+v", got)
	}
	if c := put(e.owner, "agents.spend", "limit"); c != http.StatusOK && c != http.StatusNoContent {
		t.Fatalf("the owner right after signing in: %d", c)
	}
	if _, err := e.a.Store.DB.ExecContext(t.Context(), "UPDATE sessions SET created_at = created_at - 86400"); err != nil {
		t.Fatal(err)
	}
	e.set("agents.spend", "ask")
	if c := put(e.owner, "agents.spend", "limit"); c != http.StatusPreconditionRequired {
		t.Fatalf("an old session turned automatic payments on: %d", c)
	}
}

func TestAStepOfAScheduledChatWaitsForTheOwner(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	x := agentApprovals{in: e.a.Surfaces.Inbox, asks: e.a.Surfaces.Asks, works: e.a.Works}
	w, err := e.a.Works.Begin(work.KindChat, "agent:builtin", "chat", 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx := work.With(t.Context(), w)
	e.asksFirst()
	chat, err := e.a.Agents.Agent.Create(ctx, "Texts", agent.SourceTask, "")
	if err != nil {
		t.Fatal(err)
	}
	ap := agent.Approval{Sender: "Agent", Title: "Agent wants to use sms_send", Details: `{"to":"+15550100"}`, GrantKey: "agent:sms_send", Chat: chat.ID, Tool: "sms_send"}
	if v, err := x.Later(ctx, ap); err != nil || v != agent.StepWaits || !e.a.Surfaces.Asks.Waiting(ctx, chat.ID) {
		t.Fatal(v, err)
	}
	items, _, _ := e.a.Surfaces.Inbox.List(ctx, inbox.FilterNeeds, "", 5)
	if err := e.a.Surfaces.Inbox.Decide(ctx, items[0].ID, items[0].Nonce, inbox.AllowOnce); err != nil {
		t.Fatal(err)
	}
	other := ap
	other.Details = `{"to":"+15550199"}`
	if v, _ := x.Later(ctx, other); v != agent.StepWaits {
		t.Fatal("the answer covered another call", v)
	}
	if v, _ := x.Later(ctx, ap); v != agent.StepAllowed {
		t.Fatal(v)
	}
	if v, _ := x.Later(ctx, ap); v != agent.StepWaits {
		t.Fatal("one answer let two calls go", v)
	}
}

func TestMailNobodyAgreedToWaits(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	newPostBox(t, e.a, sendsNowhere())
	l, err := e.a.Surfaces.Mail.Accounts(ctx)
	if err != nil || len(l.Items) != 1 {
		t.Fatal(err, l)
	}
	in := mail.MailSendInput{Account: l.Items[0].ID, To: []string{"bo@example.net"}, Subject: "Hi", Body: "Hello"}
	if r, err := e.a.Surfaces.Mail.RequestSend(ctx, in); err == nil {
		t.Fatalf("a direct send within the limits asked: %+v", r)
	}
	e.asksFirst()
	if r, err := e.a.Surfaces.Mail.RequestSend(ctx, in); err != nil || r.Status != mail.OutboxPending {
		t.Fatalf("with auto-approve off a direct send waits: %+v %v", r, err)
	}
	e.alone()
	if r, err := e.a.skillMail().Send(ctx, skills.CommCaller{ID: "tok_1"}, skills.MailDraft{To: in.To, Subject: "Hi", Text: "Hello"}); err == nil && r.Status == skills.SendPending {
		t.Fatal("an agreed run asked again")
	}
}

func waitsFor(out map[string]any) string {
	b, _ := json.Marshal(out["waitsFor"])
	return string(b)
}

func TestAWaitingRunNamesItsRequest(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.payingSkill()
	_, token, _ := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	_, other, _ := e.a.Auth.CreateAPIToken(ctx, "Other", []string{"*"})
	_, lite := e.lite("Chat app", "mcp.use", "skills.run")
	s := e.mcp(token)
	_, ran := e.call(s, "skills_call", map[string]any{"ref": "com-example-shop#pay", "params": map[string]any{"amount": 12.5, "size": "M"}})
	id := requestOf(t, ran)
	asked, err := e.a.Surfaces.Asks.Get(ctx, id)
	if err != nil || asked.Title == "" {
		t.Fatal(asked, err)
	}
	run := map[string]any{"run": ran["run"]}
	_, got := e.call(s, "runs_get", run)
	want, _ := json.Marshal([]map[string]string{{"id": id, "kind": asks.KindPay, "title": asked.Title}})
	if waitsFor(got) != string(want) || got["status"] != runs.StatusWaiting {
		t.Fatalf("%s, want %s", waitsFor(got), want)
	}
	res, _ := e.call(e.mcp(other), "runs_get", run)
	if b, _ := json.Marshal(res); !res.IsError || strings.Contains(string(b), id) || strings.Contains(string(b), asked.Title) {
		t.Fatalf("another caller learned what the run waits for: %s", b)
	}
	if res, err := e.mcp(lite).CallTool(ctx, &sdk.CallToolParams{Name: "runs_get", Arguments: run}); err == nil {
		t.Fatalf("an everyday token has runs_get: %+v", res)
	}
	it, err := e.a.Surfaces.Inbox.Get(ctx, asked.Item)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.a.Surfaces.Inbox.Decide(ctx, it.ID, it.Nonce, inbox.AllowOnce); err != nil {
		t.Fatal(err)
	}
	e.ended(ran["run"].(string))
	if _, got := e.call(s, "runs_get", run); got["waitsFor"] != nil || got["status"] != runs.StatusContinued {
		t.Fatalf("%v", got)
	}
}

func TestAWaitingRunNamesItsSignIn(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.waitingSkill()
	_, token, _ := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	s := e.mcp(token)
	_, ran := e.call(s, "skills_call", map[string]any{"ref": "com-example-shop#pay"})
	asked := e.a.Surfaces.SignIn.OfRun(ctx, ran["run"].(string))
	if len(asked) != 1 {
		t.Fatal(asked, ran)
	}
	if id := e.a.requestOf(ctx, ran["run"].(string)); id == "" || id != asked[0].Item() {
		t.Fatalf("the run waits for %q, not %q", asked[0].Item(), id)
	}
	_, got := e.call(s, "runs_get", map[string]any{"run": ran["run"]})
	want, _ := json.Marshal([]map[string]string{{"id": asked[0].ID, "kind": "signin", "title": "Sign in to " + asked[0].Label}})
	if waitsFor(got) != string(want) {
		t.Fatalf("%s, want %s", waitsFor(got), want)
	}
}
