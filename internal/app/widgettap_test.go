package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/widgets"
)

const shopSkill = `import { fn } from "popcan"
export const meta = { name: "Shop" }
export const pay = fn({ why: "Pay for the order", mutates: true, risk: ["sends", "pays"] }, () => "paid")
export const drink = fn({ why: "Count", mutates: true }, () => "ok")
export const broken = fn({ why: "Break", mutates: true }, () => { throw new Error("no") })
`

type tapApp struct {
	*testing.T
	a    *App
	n    int
	tree string
}

func newTapApp(t *testing.T) *tapApp {
	t.Helper()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a := &App{Store: st, Log: store.NopLogger()}
	a.Surfaces.Inbox = inbox.New(st.Q, time.Now, store.NopLogger())
	a.Agents.Widgets = widgets.New(st.Q, time.Now)
	a.Agents.Skills = skills.New(skills.MemoryRepo(time.Now), st.Q, scripthost.New(nil, nil), skills.Deps{}, time.Now)
	a.Agents.Runs = runs.New(st.Q, a.Agents.Skills, time.Now, runs.Config{})
	a.Agents.Runs.Start(ctx)
	t.Cleanup(func() { _ = a.Agents.Runs.Close() })
	x := &tapApp{T: t, a: a}
	x.save(shopSkill)
	a.wireWidgetTaps(ctx)
	var d widgets.Definition
	if err := json.Unmarshal([]byte(`{"title":"Order \"12\"","face":{"title":"Pizza","buttons":[{"label":"Pay now","action":"shop#pay"}]},"blocks":[
		{"type":"counter","label":"Cups","value":0,"action":"shop#drink"},{"type":"counter","label":"Broken","value":0,"action":"shop#broken"}]}`), &d); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Agents.Widgets.Define(ctx, "skill:shop", "order", d); err != nil {
		t.Fatal(err)
	}
	return x
}

func (x *tapApp) save(src string) {
	x.Helper()
	ctx, sk := x.Context(), x.a.Agents.Skills
	if _, err := sk.Save(ctx, "shop", scripthost.Files{"index.ts": src}, "Shop", "Owner"); err != nil {
		x.Fatal(err)
	}
	rv, err := sk.Review(ctx, "shop")
	if err != nil {
		x.Fatal(err)
	}
	names := []string{}
	for _, f := range rv.Functions {
		names = append(names, f.Name)
	}
	got, err := sk.ApproveAnyway(ctx, "shop", names, rv.Shown)
	if err != nil {
		x.Fatal(err)
	}
	x.tree = got.TreeHash
}

func (x *tapApp) shown() home.HomeWidget {
	x.Helper()
	ws, err := x.a.Agents.Widgets.Home().Widgets(x.Context())
	if err != nil || len(ws) != 1 {
		x.Fatal(err, ws)
	}
	w, _ := home.Shown(widgets.HomeSource, ws[0])
	return w
}

func (x *tapApp) tap(place, want string) widgets.TapAnswer {
	x.Helper()
	w := x.shown()
	x.n++
	a, err := x.a.Agents.Widgets.Tap(x.Context(), "order", widgets.TapRequest{Action: w.Taps[place], Version: w.UpdatedAt, Key: strings.Repeat("k", 16+x.n)})
	if err != nil || a.Outcome != want {
		x.Fatalf("%+v %v", a, err)
	}
	return a
}

func (x *tapApp) runs(fn string) []runs.SkillRun {
	x.Helper()
	list, err := x.a.Agents.Runs.List(x.Context(), "shop", "", 50)
	if err != nil {
		x.Fatal(err)
	}
	return slices.DeleteFunc(list, func(r runs.SkillRun) bool { return r.Function != fn })
}

func (x *tapApp) decide(id string, d inbox.Decision) {
	x.Helper()
	items, _, err := x.a.Surfaces.Inbox.List(x.Context(), inbox.FilterAll, "", 50)
	if err != nil {
		x.Fatal(err)
	}
	i := slices.IndexFunc(items, func(it inbox.InboxItem) bool { return it.ID == id })
	if i < 0 {
		x.Fatal("no request in the Inbox")
	}
	if err := x.a.Surfaces.Inbox.Decide(x.Context(), id, items[i].Nonce, d); err != nil {
		x.Fatal(err)
	}
}

func TestAWidgetPaysOnlyAfterTheOwnersWord(t *testing.T) {
	x := newTapApp(t)
	ctx := t.Context()
	a := x.tap("face.buttons.0", widgets.OutcomeConfirm)
	items, _, _ := x.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 10)
	if len(items) != 1 || items[0].Title != "Allow a payment by shop#pay?" || !strings.Contains(items[0].Body, "Button: Pay now\n") || !strings.Contains(items[0].Body, "does not know the amount") {
		t.Fatalf("%+v", items)
	}
	if err := x.a.Surfaces.Inbox.Decide(ctx, a.Inbox, items[0].Nonce, inbox.AllowAlways); err == nil {
		t.Fatal("a payment may be allowed for ever")
	}
	if len(x.runs("pay")) != 0 {
		t.Fatal("it ran before the answer")
	}
	x.decide(a.Inbox, inbox.AllowOnce)
	if err := x.a.Surfaces.Inbox.Decide(ctx, a.Inbox, items[0].Nonce, inbox.AllowOnce); err == nil {
		t.Fatal("answered twice")
	}
	paid := x.runs("pay")
	if len(paid) != 1 {
		t.Fatal(paid)
	}
	if r, err := x.a.Agents.Runs.Wait(ctx, paid[0].ID, 20*time.Second); err != nil || r.Status != runs.StatusDone || r.CallerKind != skills.CallerWidget {
		t.Fatal(r, err)
	}
	a = x.tap("face.buttons.0", widgets.OutcomeConfirm)
	x.decide(a.Inbox, inbox.Deny)
	a = x.tap("face.buttons.0", widgets.OutcomeConfirm)
	if err := x.a.Surfaces.Inbox.Withdraw(ctx, a.Inbox); err != nil {
		t.Fatal(err)
	}
	a = x.tap("face.buttons.0", widgets.OutcomeConfirm)
	x.save(strings.Replace(shopSkill, `"paid"`, `"paid twice"`, 1))
	x.decide(a.Inbox, inbox.AllowOnce)
	if got := x.runs("pay"); len(got) != 1 {
		t.Fatal("a refusal, an expired request or a changed skill paid", got)
	}
	items, _, _ = x.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 10)
	if !slices.ContainsFunc(items, func(it inbox.InboxItem) bool { return it.Title == "The payment did not start" }) {
		t.Fatal("the owner is not told")
	}
}

func TestThePaymentRequestShowsEveryValue(t *testing.T) {
	x := newTapApp(t)
	p := widgetPayments{x.a.Surfaces.Inbox}
	for params, shown := range map[string]bool{
		`{"note":"` + strings.Repeat("x", inbox.MaxDetails-11) + `"}`:                  true,
		`{"note":"` + strings.Repeat("x", inbox.MaxDetails) + `","to":"someone else"}`: false,
		"{\"note\":\"to \u202eenola\"}":                                                false,
	} {
		id, err := p.Confirm(t.Context(), widgets.PaymentRequest{ID: "tap_1", Widget: "Shop", Label: "Pay", Ref: "shop#pay", Params: json.RawMessage(params)})
		if !shown {
			if !errors.Is(err, widgets.ErrInvalid) {
				t.Errorf("the owner is asked about %d bytes but does not see them all: %v", len(params), err)
			}
			continue
		}
		it, gerr := x.a.Surfaces.Inbox.Get(t.Context(), id)
		if err != nil || gerr != nil || it.Details != params {
			t.Error(err, gerr, len(it.Details))
		}
	}
}

func TestNoWidgetRunPaysAroundTheRequest(t *testing.T) {
	x := newTapApp(t)
	ctx := t.Context()
	for _, confirmed := range []string{"", "another", strings.ToUpper(x.tree)} {
		r, err := x.a.Agents.Runs.Submit(ctx, runs.Request{Ref: "shop#pay", Caller: widgetCaller, Confirmed: confirmed})
		if err != nil {
			t.Fatal(err)
		}
		if r, err = x.a.Agents.Runs.Wait(ctx, r.ID, 20*time.Second); err != nil || r.Status != runs.StatusFailed || len(r.Result) != 0 {
			t.Fatalf("%q paid: %+v %v", confirmed, r, err)
		}
	}
	w := widgetRunner{sk: x.a.Agents.Skills, runs: x.a.Agents.Runs}
	if _, err := w.Start(ctx, "shop#pay", json.RawMessage(`{}`), ""); !errors.Is(err, widgets.ErrNotApproved) {
		t.Fatal(err)
	}
	if _, err := w.Function(ctx, "shop#gone"); !errors.Is(err, widgets.ErrNoFunction) {
		t.Fatal(err)
	}
	if over, ok := w.Outcome(ctx, "run_gone"); !over || ok {
		t.Fatal("a run nobody knows is not over")
	}
}

func TestAWidgetTapFollowsItsRun(t *testing.T) {
	x := newTapApp(t)
	x.tap("blocks.0", widgets.OutcomeStarted)
	a := x.tap("blocks.1", widgets.OutcomeStarted)
	if _, err := x.a.Agents.Runs.Wait(t.Context(), a.Run, 20*time.Second); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		raw, _ := json.Marshal(x.shown().Definition.Blocks)
		if strings.Contains(string(raw), `"label":"Cups","value":1`) && strings.Contains(string(raw), `"label":"Broken","value":0`) {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("%s", raw)
		}
	}
}
