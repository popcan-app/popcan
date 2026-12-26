package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/vault"
)

var removing = regexp.MustCompile(`delete|remove|clear|uninstall|merge|reset|revoke|forget|reveal|otp`)

func TestEveryPathOfAnAgentHasAnAnswer(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.set(serverapps.Setting, "true")
	known := map[string]bool{}
	for _, item := range e.a.API.API.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodPut: item.Put, http.MethodPatch: item.Patch, http.MethodDelete: item.Delete,
		} {
			if op == nil {
				continue
			}
			known[op.OperationID] = true
			scope, _ := op.Metadata["scope"].(string)
			if scope == "" || op.Metadata["public"] == true {
				continue
			}
			if _, ok := agentpolicy.OfScope(scope); !ok {
				t.Errorf("%s: internal/agentpolicy does not know the scope %s", op.OperationID, scope)
			}
			if _, ok := agentpolicy.OfStep(op.OperationID); !ok && method != http.MethodGet && (method == http.MethodDelete || removing.MatchString(op.OperationID)) {
				t.Errorf("%s: internal/agentpolicy does not say whether it deletes something of the owner", op.OperationID)
			}
		}
	}
	owner := toolbox.Caller{Kind: "owner", Can: func(string) bool { return true }}
	tools := e.a.Agents.Box.List(owner, toolbox.GroupSkill, toolbox.GroupCard, toolbox.GroupMore)
	owner.Lite = true
	for _, tool := range append(tools, e.a.Agents.Box.List(owner, toolbox.GroupSkill, toolbox.GroupCard, toolbox.GroupMore)...) {
		known[tool.Name] = true
		if _, ok := agentpolicy.OfScope(tool.Scope); !ok {
			t.Errorf("%s: internal/agentpolicy does not know the scope %s", tool.Name, tool.Scope)
		}
		if _, ok := agentpolicy.OfStep(tool.Name); !ok && tool.Mutates && tool.Function == "" && removing.MatchString(tool.Name) {
			t.Errorf("%s: internal/agentpolicy does not say whether it deletes something of the owner", tool.Name)
		}
	}
	for _, need := range append([]string{"", "appdata:x", "apps:x", "stash.otp:x", skills.MCPNeed + "x", skills.DBReadNeed + "x"}, skills.Needs...) {
		e.alone()
		e.set("agents.read", "all")
		if err := (agentRules{e.a}).Need(t.Context(), false, need); err != nil {
			t.Errorf("a skill can never use %q: %v", need, err)
		}
	}
	for _, name := range agentpolicy.Steps() {
		if !known[name] {
			t.Errorf("internal/agentpolicy lists %s, which is gone", name)
		}
	}
}

const actingSkill = `import { fn, sms, devices } from "popcan"
export const meta = { name: "Acts", app: "com.example.shop", needs: ["sms.send", "sms", "devices.control", "apps:com.example.shop"] }
export const read = fn({ why: "Read", needs: ["sms"] }, () => sms.list({ limit: 1 }))
export const drive = fn({ why: "Tap", mutates: true, needs: ["devices.control", "apps:com.example.shop"] }, () => { devices.tap({ x: 1, y: 1 }); return "tapped" })
export const drop = fn({ why: "Drop", mutates: true, risk: ["deletes"], needs: ["devices.control", "apps:com.example.shop"] }, () => { devices.tap({ x: 1, y: 1 }); return "dropped" })
export const send = fn({ why: "Text", mutates: true, risk: ["sends"], needs: ["sms.send"] }, () => sms.send({ to: "+15550142", text: "x" }).status)
`

func (e *sendEnv) acting() map[string]skills.FunctionRights {
	e.t.Helper()
	if _, err := e.a.Agents.Skills.Save(e.t.Context(), "com-example-shop", scripthost.Files{"index.ts": actingSkill}, "x", "Agent"); err != nil {
		e.t.Fatal(err)
	}
	e.approve("com-example-shop")
	sk, err := e.a.Agents.Skills.Get(e.t.Context(), "com-example-shop")
	if err != nil {
		e.t.Fatal(err)
	}
	list := map[string]skills.FunctionRights{}
	for _, f := range sk.Functions {
		list["com-example-shop#"+f.Name] = skills.FunctionRights{Needs: f.Needs, Risk: f.Risk, Mutates: f.Mutates}
	}
	return list
}

func TestEveryCallerMeetsTheSameAnswers(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	list := e.acting()
	yes := func(string) bool { return true }
	callers := map[string]skills.Caller{
		"the built-in agent": {Kind: "agent", ID: "builtin", Allow: yes},
		"an agent app":       {Kind: "agent", ID: "codex", Allow: yes},
		"an MCP client":      {Kind: "token", ID: "tok_1", Allow: yes},
		"a task":             {Kind: "task", ID: "t"},
		"a service":          {Kind: skills.CallerService, ID: "svc_1", List: list},
		"the owner's click":  {Kind: "owner"},
	}
	closing := []struct{ key, value, open, fn string }{
		{agentpolicy.KeyWork, "false", "true", "drive"},
		{agentpolicy.KeyWork, "false", "true", "send"},
		{agentpolicy.KeyRead, agentpolicy.ReadNothing, agentpolicy.ReadCodes, "read"},
		{agentpolicy.KeyPhone, agentpolicy.PhoneLook, agentpolicy.Yes, "drive"},
		{agentpolicy.KeyDelete, agentpolicy.Never, agentpolicy.Yes, "drop"},
		{agentpolicy.KeySend, agentpolicy.Never, agentpolicy.Limit, "send"},
	}
	for who, c := range callers {
		for _, x := range closing {
			if x.fn == "read" && (c.Kind == "owner" || c.Kind == skills.CallerService) {
				continue
			}
			t.Run(who+" "+x.key+" "+x.fn, func(t *testing.T) {
				e.set(x.key, x.value)
				defer e.set(x.key, x.open)
				taps, sent := e.taps(), len(e.sms.all())
				r, err := e.a.Agents.Runs.Submit(t.Context(), runs.Request{Ref: "com-example-shop#" + x.fn, Caller: c, CallerLabel: "Test"})
				if err == nil {
					r, err = e.a.Agents.Runs.Wait(t.Context(), r.ID, 20*time.Second)
				}
				if err == nil && (r.Status != runs.StatusFailed || !strings.Contains(r.Error, "owner")) {
					t.Errorf("%+v", r)
				}
				if e.taps() != taps || len(e.sms.all()) != sent || len(e.waiting()) != 0 {
					t.Error("it acted or asked", err)
				}
			})
		}
	}
}

func TestToolsAndTokensMeetTheSameAnswers(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	event, err := e.a.Surfaces.Calendar.Create(ctx, calendar.CalendarInput{Title: "Dentist", Start: 1_799_575_200, End: 1_799_578_800})
	if err != nil {
		t.Fatal(err)
	}
	id, token, _ := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	yes := func(string) bool { return true }
	box := map[string]toolbox.Caller{
		"the built-in agent": {Kind: "agent", ID: "builtin", Can: yes},
		"an agent app":       {Kind: "agent", ID: "codex", Can: yes},
		"an MCP client":      {Kind: "token", ID: id, Can: yes},
	}
	remove := fmt.Sprintf(`{"id":%q}`, event.ID)
	for _, x := range []struct{ key, value, open, tool, args string }{
		{agentpolicy.KeyWork, "false", "true", "wallet_list", `{}`},
		{agentpolicy.KeyRead, agentpolicy.ReadNothing, agentpolicy.ReadCodes, "codes_list", `{}`},
		{agentpolicy.KeyRead, agentpolicy.ReadCodes, agentpolicy.ReadCodes, "contacts_list", `{}`},
		{agentpolicy.KeyPhone, agentpolicy.PhoneLook, agentpolicy.Yes, "device_tap", `{"x":1,"y":1}`},
		{agentpolicy.KeyDelete, agentpolicy.Never, agentpolicy.Yes, "calendar_delete", remove},
	} {
		e.set(x.key, x.value)
		_, everyday := map[string]bool{"contacts_list": true, "calendar_delete": true}[x.tool]
		for who, c := range box {
			c.Lite = everyday
			if _, err := e.a.Agents.Box.Call(ctx, c, x.tool, json.RawMessage(x.args)); err == nil || !strings.Contains(toolbox.Message(err), "owner") {
				t.Errorf("%s %s %s: %v", who, x.key, x.tool, err)
			}
		}
		e.set(x.key, x.open)
	}
	for _, x := range []struct{ key, value, open, method, path, body string }{
		{agentpolicy.KeyWork, "false", "true", http.MethodGet, "/api/v1/wallet/items", ""},
		{agentpolicy.KeyRead, agentpolicy.ReadNothing, agentpolicy.ReadCodes, http.MethodGet, "/api/v1/codes", ""},
		{agentpolicy.KeyRead, agentpolicy.ReadCodes, agentpolicy.ReadCodes, http.MethodGet, "/api/v1/contacts", ""},
		{agentpolicy.KeyDelete, agentpolicy.Never, agentpolicy.Yes, http.MethodDelete, "/api/v1/calendar/" + event.ID, ""},
		{agentpolicy.KeySend, agentpolicy.Never, agentpolicy.Limit, http.MethodPost, "/api/v1/numbers/send", `{"line":"` + e.line + `","to":"+15550142","text":"x"}`},
	} {
		e.set(x.key, x.value)
		if c, b := e.do(token, x.method, x.path, x.body); c != http.StatusForbidden {
			t.Errorf("a token %s %s: %d %s", x.key, x.path, c, b)
		}
		e.set(x.key, x.open)
	}
	if e.taps() != 0 || len(e.sms.all()) != 0 || len(e.waiting()) != 0 {
		t.Fatal("something was done or asked")
	}

	e.asksFirst()
	if c, b := e.do(token, http.MethodDelete, "/api/v1/calendar/"+event.ID, ""); c != http.StatusForbidden || !strings.Contains(b, "Inbox") {
		t.Fatal(c, b)
	}
	if it := e.answer(inbox.AllowOnce); !strings.Contains(it.Title, "Claude") || !strings.Contains(it.Details, event.ID) {
		t.Fatalf("%+v", it)
	}
	if c, b := e.do(token, http.MethodDelete, "/api/v1/calendar/"+event.ID, ""); c >= 300 {
		t.Fatal("the owner allowed it", c, b)
	}
}

func TestAlwaysCoversOneSkillAndOneRecipient(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.acting()
	e.asksFirst()
	ctx := t.Context()
	done := func(r runs.SkillRun) bool { return r.Status == runs.StatusDone && len(e.waiting()) == 0 }
	first := e.run(ctx, "text", map[string]any{"texts": []string{"a"}}, "")
	if it := e.answer(inbox.AllowAlways); !strings.Contains(it.Title, "+15550142") {
		t.Fatalf("%+v", it)
	}
	if !done(e.settled(first.ID)) || !done(e.run(ctx, "text", map[string]any{"texts": []string{"b"}}, "")) || len(e.sms.all()) != 2 {
		t.Fatal(e.sms.all())
	}
	if e.used(sendlimits.SMS, "") == 0 {
		t.Fatal("a message under a standing answer counts towards the limit")
	}
	other, err := e.a.Agents.Runs.Submit(ctx, runs.Request{Ref: "com-example-shop#send", Caller: skills.Caller{Kind: "task", ID: "t"}, CallerLabel: "Test"})
	if err != nil {
		t.Fatal(err)
	}
	if r := e.settled(other.ID); r.Status != runs.StatusWaiting || len(e.sms.all()) != 2 {
		t.Fatalf("the answer covered another skill: %+v", r)
	}
	e.answer(inbox.Deny)
	e.limit(sendlimits.SMS, "1")
	if r := e.run(ctx, "text", map[string]any{"texts": []string{"c"}}, ""); r.Status != runs.StatusWaiting || len(e.sms.all()) != 2 {
		t.Fatalf("the answer lifted the limit: %+v", r)
	}
	e.answer(inbox.Deny)
	e.set("agents.send", "never")
	if r := e.run(ctx, "text", map[string]any{"texts": []string{"d"}}, ""); r.Status != runs.StatusFailed || len(e.sms.all()) != 2 {
		t.Fatalf("the answer beat never: %+v", r)
	}
}

func TestARunTheOwnerStartsAsksBeforeItSends(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.asksFirst()
	r, err := e.a.Agents.Runs.Submit(t.Context(), runs.Request{Ref: "texts#text", Params: mustJSON(map[string]any{"texts": []string{"a", "b"}}), Caller: skillsOwner, CallerLabel: "You"})
	if err != nil {
		t.Fatal(err)
	}
	if r = e.settled(r.ID); r.Status != runs.StatusWaiting || len(e.sms.all()) != 0 {
		t.Fatalf("%+v %v", r, e.sms.all())
	}
	e.answer(inbox.AllowOnce)
	if r = e.settled(r.ID); r.Status != runs.StatusDone || len(e.sms.all()) != 2 {
		t.Fatalf("%+v %v", r, e.sms.all())
	}
}

func TestTurningAgentsOffEndsWhatRuns(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.asksFirst()
	r := e.run(t.Context(), "text", map[string]any{"texts": []string{"a"}}, "")
	if r.Status != runs.StatusWaiting {
		t.Fatalf("%+v", r)
	}
	e.set("agents.work", "false")
	if held := e.a.agentsHeld(t.Context()); !held() {
		t.Fatal("tasks go on")
	}
	e.answer(inbox.AllowOnce)
	time.Sleep(200 * time.Millisecond)
	if len(e.sms.all()) != 0 {
		t.Fatal("a paused agent sent")
	}
	if l := e.a.Agents.Agent.Live(); len(l) != 0 {
		t.Fatal(l)
	}
	if s := e.a.agentSettings(t.Context()); s.Enabled || !slices.Contains(s.Scopes, "devices.read") {
		t.Fatalf("%+v", s)
	}
}

func TestAutofillKeepsToTheAnswerAboutSigningIn(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	hand := []vault.StashActor{{Kind: "agent", Name: "x"}}
	for answer, want := range map[string]int{"never": 2, "ask": 2, "saved": 1} {
		e.set("agents.signIn", answer)
		if got := e.a.signsInAlone(ctx, hand); len(got) != want {
			t.Errorf("%s: %+v", answer, got)
		}
		if got := e.a.signsInAlone(ctx, nil); len(got) != 0 {
			t.Errorf("%s: the owner's own hand: %+v", answer, got)
		}
	}
}

func TestDeletingASkillEndsItsStandingAnswers(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.acting()
	e.asksFirst()
	ctx := t.Context()
	first := e.run(ctx, "text", map[string]any{"texts": []string{"a"}}, "")
	e.answer(inbox.AllowAlways)
	e.settled(first.ID)
	msg := sendlimits.Message{Channel: sendlimits.SMS, To: []string{"+15550142"}}
	if !e.a.Surfaces.Inbox.Granted(ctx, alwaysSends("texts", msg)) {
		t.Fatal("no standing answer")
	}
	if err := e.a.Agents.Skills.Delete(ctx, "com-example-shop", "Owner"); err != nil {
		t.Fatal(err)
	}
	if !e.a.Surfaces.Inbox.Granted(ctx, alwaysSends("texts", msg)) {
		t.Fatal("deleting another skill took it back")
	}
	if err := e.a.Agents.Skills.Delete(ctx, "texts", "Owner"); err != nil {
		t.Fatal(err)
	}
	if e.a.Surfaces.Inbox.Granted(ctx, alwaysSends("texts", msg)) {
		t.Fatal("a new skill of this name would inherit it")
	}
}

func TestATokenIsNotAskedAboutWhatOnlyTheOwnerDoes(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.asksFirst()
	_, token, _ := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"*"})
	for _, x := range [][2]string{{http.MethodPost, "/api/v1/stash/sta_1/reveal"}, {http.MethodDelete, "/api/v1/mail/accounts/ma_1"}} {
		if c, b := e.do(token, x[0], x[1], ""); c != http.StatusForbidden || strings.Contains(b, "Inbox") {
			t.Errorf("%s: %d %s", x[1], c, b)
		}
	}
	if w := e.waiting(); len(w) != 0 {
		t.Fatalf("%+v", w)
	}
}
