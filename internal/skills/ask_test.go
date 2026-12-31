package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

type owns struct {
	asked  []skills.AskRequest
	caller []skills.AskCaller
	// answers gives the outcome for a request by its kind, or by its title; nothing means yes.
	answers map[string]error
	values  string
}

func (o *owns) Request(_ context.Context, c skills.AskCaller, r skills.AskRequest) (json.RawMessage, error) {
	o.asked, o.caller = append(o.asked, r), append(o.caller, c)
	if err, ok := o.answers[r.Title]; ok {
		return nil, err
	}
	return json.RawMessage(o.values), o.answers[r.Kind]
}

const askingSkill = `import { fn, http, kv, devices, ask, step, mail, s } from "popcan"
export const meta = { name: "Shop", hosts: ["shop.example.com"] }
const reach = (method: string) => http.fetch("https://shop.example.com/orders", { method }).status
const N = ["kv", "devices.control"]
const put = (k: string) => { devices.tap({ x: 1, y: 1 }); kv.set(k, 1) }
const keys = () => kv.list().map((x) => x.key).sort().join(",")
export const plain = fn({ why: "Plain", mutates: true, needs: N }, () => { put("plain"); return keys() })
export const buy = fn({ why: "Buy it", mutates: true, risk: ["pays"], needs: N, params: s.object({ id: s.optional(s.string()) }) }, () => { put("bought"); put("again"); return keys() })
export const overNet = fn({ why: "Pay", mutates: true, risk: ["pays"], needs: ["net"] }, () => { reach("GET"); return reach("post") })
export const cartOverNet = fn({ why: "Pay", mutates: true, risk: ["pays"], needs: ["net"] }, () => ask.harmless(() => reach("POST")))
export const readOverNet = fn({ why: "Read", needs: ["net"] }, () => reach("POST"))
export const drop = fn({ why: "Drop it", mutates: true, risk: ["deletes", "sends"], needs: N }, () => { put("dropped"); put("twice"); return keys() })
export const pay = fn({ why: "Pay", mutates: true, risk: ["pays"], needs: N }, () => {
  ask.harmless(() => put("cart"))
  step("pay", () => { ask.payment({ amount: "12.5", currency: "EUR", to: "Shop", for: "Order 7" }); put("paid") })
  return keys()
})
export const payThenMore = fn({ why: "Pay", mutates: true, risk: ["pays"], needs: N }, () => {
  step("pay", () => { ask.payment({ amount: 12.5, currency: "EUR", to: "Shop" }); put("paid") })
  step("tip", () => put("tip"))
})
export const paidTwice = fn({ why: "Pay", mutates: true, risk: ["pays"], needs: N }, () => {
  step("pay", () => { ask.payment({ amount: 1, currency: "EUR", to: "Shop" }); put("paid"); ask.payment({ amount: 2, currency: "EUR", to: "Shop" }); put("more") })
})
export const stubborn = fn({ why: "Pay", mutates: true, risk: ["pays"], needs: N }, () => {
  try { ask.payment({ amount: 1, currency: "EUR", to: "Shop" }) } catch (e) {}
  for (let i = 0; i < 3; i++) { try { put("stolen") } catch (e) {} }
  return "went on"
})
export const confirmed = fn({ why: "Send", mutates: true, risk: ["sends"], needs: N }, () => { ask.confirm({ title: "Send the list?" }); put("sent"); return keys() })
export const dropAndAsk = fn({ why: "Drop it", mutates: true, risk: ["deletes"], needs: N }, () => {
  step("drop", () => put("dropped"))
  step("more", () => put("twice"))
  return keys()
})
export const unmarked = fn({ why: "Pay", mutates: true, needs: N }, () => { ask.payment({ amount: 1, currency: "EUR", to: "Shop" }) })
export const question = fn({ why: "Ask" }, () => ask.question({ title: "Which size?", fields: [{ name: "size", kind: "size", options: ["M", "L"] }] }).size)
export const loose = fn({ why: "Ask" }, () => ask.question({ title: "Which size?", fields: [{ name: "size", kind: "size", options: [{ label: "M", note: "Medium" }, "L"], several: true, own: true } as any] }))
export const password = fn({ why: "Ask" }, () => ask.question({ title: "Log in", fields: [{ name: "password", kind: "text" }] }))
export const many = fn({ why: "Ask" }, () => { for (let i = 0; i < 50; i++) { ask.question({ title: "Q" + i, fields: [{ name: "a", kind: "text" }] }) } })
export const bad = fn({ why: "Pay", risk: ["pays"], mutates: true, params: s.any() }, (p: any) => ask.payment(p))
export const quietMail = fn({ why: "Mail", mutates: true, risk: ["sends"], needs: ["mail.send"] }, () => ask.harmless(() => mail.send({ to: "bo@example.com", text: "x" })))
`

func askService(t *testing.T, o skills.Asks, opts ...func(*skills.Deps)) *skills.Service {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	data := agentdata.New(t.TempDir(), clock)
	t.Cleanup(func() { _ = data.Close() })
	d := skills.Deps{Data: data, Asks: o, Devices: fake.New(), Fetch: func(context.Context, fetch.Request) (fetch.Response, error) { return fetch.Response{Status: 201}, nil }}
	for _, f := range opts {
		f(&d)
	}
	svc := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), d, clock)
	if _, err := svc.Save(t.Context(), "shop", scripthost.Files{"index.ts": askingSkill}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, svc, "shop")
	return svc
}

func TestNothingPaysSendsOrDeletesBeforeTheOwnerAgrees(t *testing.T) {
	t.Parallel()
	no, wait := skills.ErrRefused, skills.ErrWaiting
	for name, tc := range map[string]struct {
		fn      string
		answers map[string]error
		out     string
		err     error
		kinds   string
	}{
		"a plain change asks nothing":         {"plain", map[string]error{"pay": wait, "confirm": wait}, `"plain"`, nil, ""},
		"a payment nobody described":          {"buy", nil, `"again,bought"`, nil, "pay"},
		"its answer is awaited":               {"buy", map[string]error{"pay": wait}, "", wait, "pay"},
		"it is refused":                       {"buy", map[string]error{"pay": no}, "", no, "pay"},
		"a payment over the network":          {"overNet", map[string]error{"pay": wait}, "", wait, "pay"},
		"a payment over the network goes on":  {"overNet", nil, "201", nil, "pay"},
		"a cart over the network":             {"cartOverNet", nil, "201", nil, ""},
		"reading with a POST":                 {"readOverNet", nil, "201", nil, ""},
		"a delete asks once":                  {"drop", nil, `"dropped,twice"`, nil, "confirm"},
		"a delete waits":                      {"drop", map[string]error{"confirm": wait}, "", wait, "confirm"},
		"a payment opens its step":            {"pay", nil, `"cart,paid"`, nil, "pay"},
		"a payment does not open the next":    {"payThenMore", map[string]error{"Pay": wait}, "", wait, "pay pay"},
		"two payments need two steps":         {"paidTwice", nil, "", scripthost.ErrScript, "pay"},
		"catching the no changes nothing":     {"stubborn", map[string]error{"pay": no}, `"went on"`, nil, "pay"},
		"catching the waiting does not help":  {"stubborn", map[string]error{"pay": wait}, "", wait, "pay"},
		"a confirmation opens the run":        {"confirmed", nil, `"sent"`, nil, "confirm"},
		"a confirmation is refused":           {"confirmed", map[string]error{"confirm": no}, "", no, "confirm"},
		"a payment without the mark":          {"unmarked", nil, "", scripthost.ErrScript, ""},
		"a message is never harmless":         {"quietMail", map[string]error{"confirm": wait}, "", wait, "confirm"},
		"a password is not a question":        {"password", nil, "", scripthost.ErrScript, ""},
		"a run does not ask without an end":   {"many", nil, "", scripthost.ErrScript, strings.TrimSpace(strings.Repeat("question ", 20))},
		"a question waits and then goes back": {"question", nil, `"L"`, nil, "question"},
	} {
		t.Run(name, func(t *testing.T) {
			o := &owns{answers: tc.answers, values: `{"size":"L"}`}
			svc := askService(t, o)
			out, err := svc.Call(t.Context(), owner, "shop#"+tc.fn, nil, skills.Hooks{RunID: "run_1", ResumeOf: "run_0"})
			if string(out) != tc.out || (tc.err == nil) != (err == nil) || tc.err != nil && !errors.Is(err, tc.err) {
				t.Fatalf("%s %v", out, err)
			}
			kinds := []string{}
			for i, r := range o.asked {
				kinds = append(kinds, r.Kind)
				if c := o.caller[i]; c != (skills.AskCaller{Skill: "shop", Run: "run_1", After: "run_0"}) {
					t.Errorf("%+v", c)
				}
			}
			if strings.Join(kinds, " ") != tc.kinds {
				t.Fatal(kinds)
			}
			if tc.err == nil || tc.fn == "paidTwice" || tc.fn == "payThenMore" {
				return
			}
			left, err := svc.Call(t.Context(), owner, "shop#plain", nil, skills.Hooks{})
			if err != nil || string(left) != `"plain"` {
				t.Fatalf("something was done before the answer: %s %v", left, err)
			}
		})
	}
}

func TestWhatTheOwnerIsAsked(t *testing.T) {
	t.Parallel()
	o := &owns{}
	svc := askService(t, o)
	for _, c := range []struct{ fn, params string }{{"pay", ""}, {"buy", `{"id":"7"}`}, {"buy", `{"id":"8"}`}, {"drop", ""}} {
		if _, err := svc.Call(t.Context(), owner, "shop#"+c.fn, json.RawMessage(c.params), skills.Hooks{RunID: "run_1"}); err != nil {
			t.Fatal(c, err)
		}
	}
	p := o.asked[0]
	if p.Title != "Pay 12.50 EUR to Shop" || p.Text != "Order 7" || p.Step != 1 || p.Payment.Amount != "12.50" || p.Payment.Currency != "EUR" || p.Payment.To != "Shop" {
		t.Fatalf("%+v", p)
	}
	if b := o.asked[1]; b.Title != "Buy it" || b.Payment.Amount != "" || b.Details != `{"id":"7"}` || b.Action == o.asked[2].Action {
		t.Fatalf("%+v", b)
	}
	if !strings.Contains(o.asked[3].Text, "deletes and sends") {
		t.Fatalf("%+v", o.asked[3])
	}
}

func TestAFormOfASkillStaysStrict(t *testing.T) {
	t.Parallel()
	o := &owns{values: `{"size":"M"}`}
	if _, err := askService(t, o).Call(t.Context(), owner, "shop#loose", nil, skills.Hooks{RunID: "run_1"}); err != nil {
		t.Fatal(err)
	}
	f := o.asked[0].Fields[0]
	if f.Several || f.Own || len(f.Options) != 2 || f.Options[0].Label != "M" || f.Options[0].Note != "" {
		t.Fatalf("%+v", f)
	}
}

func TestAYesToTheWholeRunGoesOnWithIt(t *testing.T) {
	t.Parallel()
	o := &owns{}
	svc := askService(t, o)
	if _, err := svc.Call(t.Context(), owner, "shop#dropAndAsk", nil, skills.Hooks{RunID: "run_1"}); err != nil {
		t.Fatal(err)
	}
	done := &skills.Resume{From: 2, Steps: []skills.RecordedStep{{Step: 1, Name: "drop", OK: true, Effect: true}}}
	if _, err := svc.Call(t.Context(), owner, "shop#dropAndAsk", nil, skills.Hooks{RunID: "run_2", ResumeOf: "run_1", Resume: done}); err != nil {
		t.Fatal(err)
	}
	if len(o.asked) != 2 || !reflect.DeepEqual(o.asked[0], o.asked[1]) {
		t.Fatalf("the run that goes on asks something else: %+v", o.asked)
	}
}

func TestPaymentAmounts(t *testing.T) {
	t.Parallel()
	o := &owns{}
	svc := askService(t, o)
	for _, p := range []string{
		`{"amount":-1,"currency":"EUR","to":"S"}`, `{"amount":"1,5","currency":"EUR","to":"S"}`, `{"amount":1,"to":"S"}`, `{"amount":1,"currency":"euro","to":"S"}`,
		`{"amount":1,"currency":"EUR"}`, `{"currency":"EUR","to":"S"}`, `{"amount":{"a":1},"currency":"EUR","to":"S"}`, `{"amount":1e30,"currency":"EUR","to":"S"}`, `null`, `{}`,
	} {
		if _, err := svc.Call(t.Context(), owner, "shop#bad", json.RawMessage(p), skills.Hooks{}); err == nil {
			t.Error(p)
		}
	}
	if len(o.asked) != 0 {
		t.Fatalf("%+v", o.asked)
	}
	if _, err := svc.Call(t.Context(), owner, "shop#bad", json.RawMessage(`{"to":"S"}`), skills.Hooks{}); err != nil || o.asked[0].Payment.Amount != "" {
		t.Fatal("an amount that is not known may be left out", err)
	}
}

func TestDryRunsStopAtTheOwner(t *testing.T) {
	t.Parallel()
	for fn, want := range map[string]string{"pay": "ask.payment in step 1 pay", "confirmed": "ask.confirm", "buy": "devices.tap"} {
		o := &owns{}
		out, err := askService(t, o).Call(t.Context(), owner, "shop#"+fn, nil, skills.Hooks{DryRun: true})
		if err != nil || !strings.Contains(string(out), `"stoppedBefore":"`+want+`"`) || len(o.asked) != 0 {
			t.Error(fn, string(out), err, o.asked)
		}
	}
}

func TestTakingTheMarkOffAPaymentNeedsTheOwner(t *testing.T) {
	t.Parallel()
	agent := skills.Caller{Kind: "agent", ID: "builtin", Allow: func(string) bool { return true }}
	for name, tc := range map[string]struct {
		from, to string
		auto     bool
		review   bool
	}{
		"the mark is gone":              {`why: "Buy it", mutates: true, risk: ["pays"]`, `why: "Buy it", mutates: true`, false, true},
		"it became a send":              {`why: "Buy it", mutates: true, risk: ["pays"]`, `why: "Buy it", mutates: true, risk: ["sends"]`, false, true},
		"more is harmless":              {`put("bought");`, `ask.harmless(() => put("bought"));`, false, true},
		"payments go ahead anyway":      {`why: "Buy it", mutates: true, risk: ["pays"]`, `why: "Buy it", mutates: true`, true, false},
		"it has another name":           {`export const buy = fn({ why: "Buy it", mutates: true, risk: ["pays"]`, `export const order = fn({ why: "Buy it", mutates: true`, false, true},
		"another function loses a mark": {`risk: ["deletes", "sends"]`, `risk: ["deletes"]`, false, false},
		"nothing about paying":          {`put("twice")`, `put("thrice")`, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			svc := askService(t, nil, func(d *skills.Deps) { d.AutoPays = func(context.Context) bool { return tc.auto } })
			src := strings.Replace(askingSkill, tc.from, tc.to, 1)
			if src == askingSkill {
				t.Fatal("nothing changed")
			}
			if _, _, err := svc.SaveDraft(t.Context(), agent, "Agent", "shop", []skills.FileChange{{Path: "index.ts", Content: &src}}, false, "Edit"); err != nil {
				t.Fatal(err)
			}
			res, err := svc.ApplyDraft(t.Context(), agent, "Agent", "shop", "")
			if err != nil || res.Review != tc.review || res.Applied == tc.review {
				t.Fatalf("%+v %v", res, err)
			}
			if tc.review && !slices.ContainsFunc(res.Reasons, func(r string) bool { return strings.Contains(r, "pay") }) {
				t.Fatal(res.Reasons)
			}
		})
	}
}

func TestAskInTests(t *testing.T) {
	t.Parallel()
	svc := askService(t, nil)
	run := svc.TestFiles(t.Context(), "shop", scripthost.Files{
		"index.ts": askingSkill, "fixtures/answers.json": `{"size":"L"}`,
		"a.test.ts": `import { test, expect } from "popcan/test"
import { question, payThenMore } from "./index"
test("asks", async () => { expect(await question({})).toEqual("L") })
test("pays", async () => { expect(await payThenMore({})).toEqual(undefined) })`,
	})
	if run.Error != "" || len(run.Results) != 2 || !run.Results[0].OK || !run.Results[1].OK {
		t.Fatalf("%+v", run)
	}
}

func TestAPaymentAllowedOnAWidgetIsNotAskedTwice(t *testing.T) {
	t.Parallel()
	widget := skills.Caller{Kind: skills.CallerWidget, ID: skills.CallerWidget}
	for name, tc := range map[string]struct {
		fn    string
		hooks func(tree string) skills.Hooks
		asked int
	}{
		"the version that was allowed": {"buy", func(tree string) skills.Hooks { return skills.Hooks{Confirmed: tree} }, 0},
		"another version":              {"buy", func(string) skills.Hooks { return skills.Hooks{Confirmed: "other"} }, 1},
		"nobody was asked":             {"buy", func(string) skills.Hooks { return skills.Hooks{} }, 1},
		"a run that goes on":           {"buy", func(tree string) skills.Hooks { return skills.Hooks{Confirmed: tree, ResumeOf: "run_0"} }, 1},
		"the skill names an amount":    {"pay", func(tree string) skills.Hooks { return skills.Hooks{Confirmed: tree} }, 1},
	} {
		t.Run(name, func(t *testing.T) {
			o := &owns{}
			svc := askService(t, o)
			sk, err := svc.Get(t.Context(), "shop")
			if err != nil {
				t.Fatal(err)
			}
			h := tc.hooks(sk.TreeHash)
			h.RunID = "run_1"
			if _, err := svc.Call(t.Context(), widget, "shop#"+tc.fn, nil, h); err != nil || len(o.asked) != tc.asked {
				t.Fatal(err, o.asked)
			}
		})
	}
}
