package widgets_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

type started struct{ ref, params, confirmed string }

type fakeRunner struct {
	mu    sync.Mutex
	runs  []started
	tree  string
	err   error
	fails error
	over  map[string]bool
}

func (f *fakeRunner) Function(_ context.Context, ref string) (widgets.Function, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return widgets.Function{Why: "does " + ref, Tree: f.tree, Pays: strings.HasSuffix(ref, "#pay")}, f.err
}

func (f *fakeRunner) Start(_ context.Context, ref string, params json.RawMessage, confirmed string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fails != nil {
		return "", f.fails
	}
	if strings.HasSuffix(ref, "#pay") && confirmed != f.tree {
		return "", widgets.ErrNotApproved
	}
	f.runs = append(f.runs, started{ref, string(params), confirmed})
	return fmt.Sprintf("run_%d", len(f.runs)), nil
}

func (f *fakeRunner) Outcome(_ context.Context, run string) (over, ok bool) {
	ok, over = f.over[run]
	return over, ok
}

type fakePayments struct {
	asked []widgets.PaymentRequest
	err   error
}

func (f *fakePayments) Confirm(_ context.Context, r widgets.PaymentRequest) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	f.asked = append(f.asked, r)
	return fmt.Sprintf("inb_%d", len(f.asked)), nil
}

type bench struct {
	*testing.T
	env *apitest.Env
	svc *widgets.Service
	run *fakeRunner
	pay *fakePayments
	now int64
	n   int
}

const tapDef = `{"title":"Kitchen","face":{"title":"Today","detail":"Two things","buttons":[
	{"label":"Sync","action":"shop#sync"},{"label":"Pay","action":"shop#pay","fields":[{"name":"tip","label":"Tip","kind":"number","min":0,"max":10}]}]},"blocks":[
	{"type":"check","id":"todo","items":[{"id":"milk","title":"Milk"},{"id":"eggs","title":"Eggs"}]},
	{"type":"counter","id":"cups","label":"Cups","value":2,"unit":"cups"},
	{"type":"choice","id":"dinner","label":"Dinner","action":"answer","options":[{"id":"a","label":"Pasta"},{"id":"b","label":"Soup"}]},
	{"type":"prompt","label":"Note","button":"Send","to":"Kitchen","action":"answer","maxLength":20}]}`

const waterDef = `{"title":"Water","face":{"title":"Today"},"blocks":[{"type":"counter","id":"water","label":"Water","value":0,"action":"shop#drink"}]}`

func newBench(t *testing.T) *bench {
	t.Helper()
	b := &bench{T: t, env: apitest.New(t), run: &fakeRunner{tree: "tree-1", over: map[string]bool{}}, pay: &fakePayments{}, now: 1000}
	b.restart()
	b.define(tapDef)
	return b
}

func (b *bench) restart() {
	b.svc = widgets.New(b.env.Store.Q, func() time.Time { return time.Unix(b.now, 0) })
	b.svc.SetTx(b.env.Store.Tx)
	b.svc.SetRunner(b.run)
	b.svc.SetPayments(b.pay)
}

func (b *bench) define(js string) {
	b.Helper()
	if _, err := b.svc.Define(b.Context(), "skill:shop", "kitchen", def(b.T, js)); err != nil {
		b.Fatal(err)
	}
}

func (b *bench) shown() home.HomeWidget {
	b.Helper()
	ws, err := b.svc.Home().Widgets(b.Context())
	if err != nil || len(ws) != 1 {
		b.Fatal(err, ws)
	}
	w, ok := home.Shown(widgets.HomeSource, ws[0])
	if !ok {
		b.Fatal("not shown")
	}
	return w
}

func (b *bench) at(place string) widgets.TapRequest {
	b.Helper()
	w := b.shown()
	id, ok := w.Taps[place]
	if !ok {
		b.Fatalf("no tap at %s: %v", place, w.Taps)
	}
	b.n++
	return widgets.TapRequest{Action: id, Version: w.UpdatedAt, Key: fmt.Sprintf("key-%012d-%s", b.n, strings.Repeat("x", 4))}
}

func (b *bench) tap(in widgets.TapRequest, outcome, reason string) widgets.TapAnswer {
	b.Helper()
	a, err := b.svc.Tap(b.Context(), "kitchen", in)
	if err != nil || a.Outcome != outcome || a.Reason != reason {
		b.Fatalf("%+v %v, want %s %s", a, err, outcome, reason)
	}
	return a
}

func (b *bench) counter(i int) *widgetdef.Counter {
	b.Helper()
	return b.shown().Definition.Blocks[i].(*widgetdef.Counter)
}

func (b *bench) done(item int) bool {
	b.Helper()
	return b.shown().Definition.Blocks[0].(*widgetdef.Checklist).Items[item].Done
}

func ticked(in widgets.TapRequest, v bool) widgets.TapRequest {
	in.Done = &v
	return in
}

func undone(in widgets.TapRequest) widgets.TapRequest {
	in.Undo = true
	return in
}

func TestOneTapActsOnce(t *testing.T) {
	b := newBench(t)
	cups := b.at("blocks.1")
	a := b.tap(cups, "done", "")
	if a.Repeated || a.Widget == nil || a.Widget.Definition.Blocks[1].(*widgetdef.Counter).Value != 3 {
		t.Fatalf("%+v", a)
	}
	if a = b.tap(cups, "done", ""); !a.Repeated || b.counter(1).Value != 3 {
		t.Fatalf("%+v %v", a, b.counter(1).Value)
	}
	sync := b.at("face.buttons.0")
	first := b.tap(sync, "started", "")
	b.restart()
	if err := b.svc.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if a = b.tap(cups, "done", ""); !a.Repeated || b.counter(1).Value != 3 {
		t.Fatal("a restart forgot the tap")
	}
	if a = b.tap(sync, "started", ""); !a.Repeated || a.Run != first.Run || len(b.run.runs) != 1 {
		t.Fatalf("%+v %v", a, b.run.runs)
	}
	sync.Action = cups.Action
	if _, err := b.svc.Tap(t.Context(), "kitchen", sync); !errors.Is(err, widgets.ErrKeyUsed) {
		t.Fatal("a key did another thing", err)
	}
	if _, err := b.svc.Tap(t.Context(), "gone", cups); !errors.Is(err, widgets.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestTheSameTapTwiceAtOnce(t *testing.T) {
	b := newBench(t)
	sync1, cups := b.at("face.buttons.0"), b.at("blocks.1")
	var wg sync.WaitGroup
	var mu sync.Mutex
	fresh := 0
	for range 12 {
		for _, in := range []widgets.TapRequest{sync1, cups} {
			wg.Go(func() {
				a, err := b.svc.Tap(t.Context(), "kitchen", in)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					t.Error(err)
				}
				if !a.Repeated {
					fresh++
				}
			})
		}
	}
	wg.Wait()
	if fresh != 2 || len(b.run.runs) != 1 || b.counter(1).Value != 3 {
		t.Fatal(fresh, b.run.runs, b.counter(1).Value)
	}
}

func TestDifferentTapsAtOnceAllCount(t *testing.T) {
	b := newBench(t)
	var in []widgets.TapRequest
	for range 20 {
		in = append(in, b.at("blocks.1"))
	}
	var wg sync.WaitGroup
	for _, one := range in {
		wg.Go(func() {
			if a, err := b.svc.Tap(t.Context(), "kitchen", one); err != nil || a.Outcome != "done" {
				t.Error(a, err)
			}
		})
	}
	wg.Wait()
	if got := b.counter(1).Value; got != 22 {
		t.Fatal(got)
	}
}

func TestAStaleTapIsNotDoneBlindly(t *testing.T) {
	b := newBench(t)
	sync1, cups, pay := b.at("face.buttons.0"), b.at("blocks.1"), b.at("face.buttons.1")
	b.now++
	b.define(strings.Replace(tapDef, `"title":"Today"`, `"title":"Tomorrow"`, 1))
	for _, in := range []widgets.TapRequest{sync1, pay} {
		a := b.tap(in, "stale", "changed")
		if a.Widget == nil || a.Widget.Definition.Face.Title != "Tomorrow" {
			t.Fatalf("no current widget in the answer: %+v", a)
		}
	}
	if len(b.run.runs) != 0 || len(b.pay.asked) != 0 {
		t.Fatal("a changed button ran", b.run.runs)
	}
	b.tap(cups, "done", "")
	b.now++
	b.define(strings.Replace(tapDef, `"unit":"cups"`, `"unit":"cups","step":5`, 1))
	again := cups
	again.Key = "another-key-00000001"
	b.tap(again, "stale", "changed")
	if b.counter(1).Value != 3 {
		t.Fatal(b.counter(1).Value)
	}
	made := b.at("blocks.1")
	made.Action = strings.Repeat("a", 16)
	b.tap(made, "refused", "input")
}

func TestUndo(t *testing.T) {
	b := newBench(t)
	b.tap(undone(b.at("blocks.1")), "refused", "nothing_to_undo")
	b.tap(undone(b.at("blocks.0#milk")), "refused", "nothing_to_undo")
	b.tap(b.at("blocks.1"), "done", "")
	if u := b.counter(1).Undo; u == nil || *u != 1 {
		t.Fatal("the last step is not offered", u)
	}
	b.tap(undone(b.at("blocks.1")), "done", "")
	if c := b.counter(1); c.Value != 2 || c.Undo != nil {
		t.Fatalf("%+v", c)
	}
	b.tap(undone(b.at("blocks.1")), "refused", "nothing_to_undo")
	b.tap(ticked(b.at("blocks.0#milk"), true), "done", "")
	b.tap(undone(b.at("blocks.0#milk")), "done", "")
	if b.done(0) {
		t.Fatal("still ticked")
	}
	b.define(waterDef)
	b.tap(b.at("blocks.0"), "started", "")
	b.tap(undone(b.at("blocks.0")), "started", "")
	if got := b.run.runs[1].params; got != `{"delta":-1,"undo":true}` {
		t.Fatal("the skill does not hear of the undo", got)
	}
}

func TestStateStaysWhenTheAgentRedefines(t *testing.T) {
	b := newBench(t)
	b.tap(ticked(b.at("blocks.0#milk"), true), "done", "")
	b.tap(b.at("blocks.1"), "done", "")
	b.tap(b.at("blocks.2#b"), "answered", "")
	b.define(strings.Replace(tapDef, `"id":"milk","title":"Milk"`, `"id":"milk","title":"Oat milk"`, 1))
	if !b.done(0) || b.done(1) || b.counter(1).Value != 3 || b.shown().Definition.Blocks[2].(*widgetdef.Choice).Chosen != "b" {
		t.Fatal("the owner's taps were lost")
	}
	b.define(strings.Replace(tapDef, `"value":2`, `"value":7`, 1))
	if b.counter(1).Value != 7 {
		t.Fatal("the maker cannot set a value", b.counter(1).Value)
	}
	if !b.done(0) {
		t.Fatal("another block's value went too")
	}
	b.define(strings.Replace(tapDef, `"id":"todo"`, `"id":"monday"`, 1))
	if b.done(0) {
		t.Fatal("a new list came ticked")
	}
	b.define(tapDef)
	if b.done(0) {
		t.Fatal("a value came back after its block had gone")
	}
}

func TestAFailedFunctionTakesItsTapBack(t *testing.T) {
	b := newBench(t)
	b.define(waterDef)
	water := func() float64 { return b.counter(0).Value }
	one := b.tap(b.at("blocks.0"), "started", "")
	two := b.tap(b.at("blocks.0"), "started", "")
	if water() != 2 {
		t.Fatal(water())
	}
	b.svc.RunEnded(t.Context(), one.Run, false)
	if water() != 1 {
		t.Fatal("only the failed tap goes", water())
	}
	b.svc.RunEnded(t.Context(), one.Run, false)
	b.svc.RunEnded(t.Context(), two.Run, true)
	b.svc.RunEnded(t.Context(), two.Run, false)
	if water() != 1 {
		t.Fatal("settled twice", water())
	}
	b.run.fails = widgets.ErrBusy
	in := b.at("blocks.0")
	b.tap(in, "refused", "busy")
	if water() != 1 {
		t.Fatal("a function that never started changed the card", water())
	}
	b.run.fails = nil
	if a := b.tap(in, "started", ""); a.Repeated || water() != 2 {
		t.Fatal("the same press may not try again", a, water())
	}
	b.run.err = widgets.ErrPaused
	b.tap(b.at("blocks.0"), "refused", "paused")
	b.run.err = widgets.ErrNotApproved
	b.tap(b.at("blocks.0"), "refused", "not_approved")
	b.run.err = widgets.ErrNoFunction
	b.tap(b.at("blocks.0"), "refused", "gone")
}

func TestRecoverSettlesWhatARestartCutOff(t *testing.T) {
	b := newBench(t)
	b.define(waterDef)
	lost, good := b.at("blocks.0"), b.at("blocks.0")
	l, g := b.tap(lost, "started", ""), b.tap(good, "started", "")
	b.run.over[l.Run], b.run.over[g.Run] = false, true
	b.restart()
	if err := b.svc.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if b.counter(0).Value != 1 {
		t.Fatal(b.counter(0).Value)
	}
	b.tap(lost, "refused", "failed")
	b.tap(good, "done", "")
	if len(b.run.runs) != 2 {
		t.Fatal("a restart ran a function again")
	}
	third := b.at("blocks.0")
	a := b.tap(third, "started", "")
	if _, err := b.env.Store.DB.ExecContext(t.Context(), "UPDATE widget_taps SET run_id = '' WHERE run_id = ?", a.Run); err != nil {
		t.Fatal(err)
	}
	b.restart()
	if err := b.svc.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if b.tap(third, "refused", "lost"); b.counter(0).Value != 1 || len(b.run.runs) != 3 {
		t.Fatal(b.counter(0).Value, b.run.runs)
	}
}

func TestAPayingButtonNeverPaysByItself(t *testing.T) {
	ctx := t.Context()
	pay := func(b *bench, tip string) widgets.TapRequest {
		in := b.at("face.buttons.1")
		in.Fields = map[string]json.RawMessage{"tip": json.RawMessage(tip)}
		return in
	}
	b := newBench(t)
	in := pay(b, "2")
	a := b.tap(in, "confirm", "")
	if a.Inbox != "inb_1" || len(b.run.runs) != 0 {
		t.Fatalf("%+v %v", a, b.run.runs)
	}
	if r := b.pay.asked[0]; r.Ref != "shop#pay" || string(r.Params) != `{"tip":2}` || r.Label != "Pay" || r.Widget != "Kitchen" {
		t.Fatalf("%+v", r)
	}
	for _, again := range []widgets.TapRequest{in, pay(b, "2")} {
		if a := b.tap(again, "confirm", ""); !a.Repeated || a.Inbox != "inb_1" {
			t.Fatalf("a second request for one payment: %+v", a)
		}
	}
	id := b.pay.asked[0].ID
	b.restart()
	if err := b.svc.Recover(ctx); err != nil || len(b.run.runs) != 0 {
		t.Fatal("a restart paid", err, b.run.runs)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { _ = b.svc.PaymentAnswered(ctx, id, true) })
	}
	wg.Wait()
	if len(b.run.runs) != 1 || b.run.runs[0] != (started{"shop#pay", `{"tip":2}`, "tree-1"}) {
		t.Fatal("not paid exactly once", b.run.runs)
	}
	b.svc.RunEnded(ctx, "run_1", false)
	_ = b.svc.PaymentAnswered(ctx, id, true)
	b.tap(in, "refused", "failed")
	if len(b.run.runs) != 1 {
		t.Fatal("a failed payment ran again", b.run.runs)
	}

	no := pay(b, "3")
	b.tap(no, "confirm", "")
	id = b.pay.asked[1].ID
	if err := b.svc.PaymentAnswered(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	_ = b.svc.PaymentAnswered(ctx, id, true)
	b.tap(no, "refused", "denied")

	b.tap(pay(b, "4"), "confirm", "")
	b.run.tree = "tree-2"
	if err := b.svc.PaymentAnswered(ctx, b.pay.asked[2].ID, true); err == nil {
		t.Fatal("another version of the skill was paid for")
	}

	b.tap(pay(b, "5"), "confirm", "")
	b.now += int64(widgets.PaymentTTL/time.Second) + 1
	b.tap(pay(b, "5"), "confirm", "")
	if len(b.pay.asked) != 5 {
		t.Fatal("an old request answers a new press", len(b.pay.asked))
	}
	_ = b.svc.PaymentAnswered(ctx, b.pay.asked[3].ID, true)
	b.pay.err = errors.New("full")
	b.tap(pay(b, "6"), "refused", "busy")
	if err := b.svc.PaymentAnswered(ctx, "tap_unknown", true); !errors.Is(err, widgets.ErrNotFound) {
		t.Fatal(err)
	}
	if len(b.run.runs) != 1 {
		t.Fatal("paid without the owner's word", b.run.runs)
	}
}

func TestAnswersReachTheMaker(t *testing.T) {
	b := newBench(t)
	b.tap(b.at("blocks.2#a"), "answered", "")
	in := b.at("blocks.3")
	in.Text = " Back at six "
	b.tap(in, "answered", "")
	b.tap(in, "answered", "")
	ws, err := b.svc.List(t.Context(), "skill:shop")
	if err != nil || len(ws[0].Answers) != 2 {
		t.Fatal(err, ws[0].Answers)
	}
	if a, c := ws[0].Answers[0], ws[0].Answers[1]; a.Block != "dinner" || a.ID != "a" || a.Text != "Pasta" || c.Block != "Note" || c.Text != "Back at six" {
		t.Fatalf("%+v", ws[0].Answers)
	}
	for i := range 15 {
		in = b.at("blocks.3")
		in.Text = fmt.Sprint("n", i)
		b.tap(in, "answered", "")
	}
	ws, _ = b.svc.List(t.Context(), "skill:shop")
	if n := len(ws[0].Answers); n != 10 || ws[0].Answers[9].Text != "n14" {
		t.Fatal(n, ws[0].Answers)
	}
	if len(b.run.runs) != 0 {
		t.Fatal(b.run.runs)
	}
}

func TestPressingThePreselectedOptionIsAnAnswer(t *testing.T) {
	b := newBench(t)
	b.define(strings.Replace(tapDef, `"action":"answer","options"`, `"action":"answer","chosen":"a","options"`, 1))
	for range 2 {
		b.tap(b.at("blocks.2#a"), "answered", "")
	}
	ws, err := b.svc.List(t.Context(), "skill:shop")
	if err != nil || len(ws[0].Answers) != 2 || ws[0].Answers[0].ID != "a" {
		t.Fatal(err, ws[0].Answers)
	}
}

func TestAStartedPaymentIsNotReportedAsFailed(t *testing.T) {
	b := newBench(t)
	b.tap(b.at("face.buttons.1"), "confirm", "")
	if _, err := b.env.Store.DB.ExecContext(t.Context(), "CREATE TRIGGER full BEFORE UPDATE OF run_id ON widget_taps BEGIN SELECT RAISE(ABORT, 'full'); END"); err != nil {
		t.Fatal(err)
	}
	if err := b.svc.PaymentAnswered(t.Context(), b.pay.asked[0].ID, true); err != nil || len(b.run.runs) != 1 {
		t.Fatal("the owner would hear that nothing was paid", err, b.run.runs)
	}
}

func TestAPaymentThatCannotBeShownWholeIsNotAsked(t *testing.T) {
	b := newBench(t)
	b.pay.err = widgets.ErrInvalid
	b.tap(b.at("face.buttons.1"), "refused", "input")
}

func TestTapInputIsChecked(t *testing.T) {
	b := newBench(t)
	raw := func(s string) map[string]json.RawMessage {
		return map[string]json.RawMessage{"tip": json.RawMessage(s)}
	}
	for name, in := range map[string]widgets.TapRequest{
		"a check without a value": b.at("blocks.0#milk"),
		"a check with both":       undone(ticked(b.at("blocks.0#milk"), true)),
		"a choice with undo":      undone(b.at("blocks.2#a")),
		"a counter with a value":  ticked(b.at("blocks.1"), true),
		"a prompt without text":   b.at("blocks.3"),
		"a button with undo":      undone(b.at("face.buttons.0")),
	} {
		t.Log(name)
		b.tap(in, "refused", "input")
	}
	for _, text := range []string{strings.Repeat("x", 21), "bad\x00byte", "\xff", "  \n "} {
		in := b.at("blocks.3")
		in.Text = text
		b.tap(in, "refused", "input")
	}
	for _, f := range []map[string]json.RawMessage{raw(`11`), raw(`-1`), raw(`"2"`), raw(`{}`), {"amount": json.RawMessage(`1`)}} {
		in := b.at("face.buttons.1")
		in.Fields = f
		b.tap(in, "refused", "input")
		in = b.at("face.buttons.0")
		in.Fields = f
		b.tap(in, "refused", "input")
	}
	if len(b.run.runs)+len(b.pay.asked) != 0 {
		t.Fatal(b.run.runs, b.pay.asked)
	}
	for _, key := range []string{"", "short", strings.Repeat("k", 65), "with spaces in the key"} {
		in := b.at("blocks.1")
		in.Key = key
		if _, err := b.svc.Tap(t.Context(), "kitchen", in); !errors.Is(err, widgets.ErrInvalid) {
			t.Fatal(key, err)
		}
	}
}

func TestTapOpensOnlyPagesOfThePanel(t *testing.T) {
	b := newBench(t)
	b.define(`{"title":"Links","face":{"title":"Open","buttons":[{"label":"Wallet","action":"open:/wallet"}]},"blocks":[]}`)
	if a := b.tap(b.at("face.buttons.0"), "open", ""); a.Open != "/wallet" {
		t.Fatalf("%+v", a)
	}
	for _, to := range []string{"open:", "open:https://example.com", "open://example.com", "open:/wallet/../settings", "open:/api/v1/backups", "open:javascript:alert(1)", "/wallet"} {
		js := fmt.Sprintf(`{"title":"Links","face":{"title":"Open","buttons":[{"label":"Go","action":%q}]},"blocks":[]}`, to)
		if _, err := b.svc.Define(t.Context(), "skill:shop", "kitchen", def(t, js)); !errors.Is(err, widgets.ErrInvalid) {
			t.Errorf("%s was saved: %v", to, err)
		}
	}
}

func TestAPausedSkillsWidgetDoesNothing(t *testing.T) {
	b := newBench(t)
	in, cups := b.at("face.buttons.0"), b.at("blocks.1")
	b.svc.SetPaused(func(context.Context, string) bool { return true })
	for _, one := range []widgets.TapRequest{in, cups} {
		if a := b.tap(one, "refused", "paused"); a.Widget != nil {
			t.Fatal("the hidden widget was shown")
		}
	}
	if len(b.run.runs) != 0 {
		t.Fatal(b.run.runs)
	}
}

func TestPreviewLeavesTheStateAlone(t *testing.T) {
	b := newBench(t)
	b.tap(b.at("blocks.1"), "done", "")
	before := b.shown()
	p, err := b.svc.Preview(t.Context(), "skill:shop", "kitchen", def(t, strings.Replace(tapDef, `"value":2`, `"value":9`, 1)))
	if err != nil || p.View.Blocks[1].(*widgetdef.Counter).Value != 9 {
		t.Fatal(err, p.View)
	}
	after := b.shown()
	if after.Rev != before.Rev || after.UpdatedAt != before.UpdatedAt || b.counter(1).Value != 3 || len(b.run.runs) != 0 {
		t.Fatalf("%+v", after)
	}
}

func TestATapAnswerHasNoSecret(t *testing.T) {
	b := newBench(t)
	b.define(secretDef)
	a := b.tap(b.at("blocks.2"), "started", "")
	ws, err := b.svc.List(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := b.env.Store.Q.ListWidgets(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]any{"answer": a, "list": ws, "state": rows[0].State, "taps": widgetdef.Taps(*a.Widget.Definition)} {
		raw, _ := json.Marshal(v)
		for _, leak := range []string{cardSecret, ticketSecret} {
			if strings.Contains(string(raw), leak) {
				t.Errorf("%s has %s: %s", name, leak, raw)
			}
		}
	}
}

func TestTapAPI(t *testing.T) {
	b := newBench(t)
	e := b.env
	widgets.Register(e.API, b.svc)
	e.Start()
	e.Owner()
	in := b.at("blocks.1")
	raw, _ := json.Marshal(in)
	tap := func(body string) (int, string) { return e.Do(http.MethodPost, "/api/v1/widgets/kitchen/tap", body) }
	if c, got := tap(string(raw)); c != 200 || !strings.Contains(got, `"outcome":"done"`) || !strings.Contains(got, `"taps"`) {
		t.Fatal(c, got)
	}
	if c, got := tap(strings.Replace(string(raw), `"version"`, `"undo":true,"version"`, 1)); c != 409 {
		t.Fatal(c, got)
	}
	for _, body := range []string{`{}`, `null`, `{"action":"x","version":1,"key":"abcdefghijklmnopq"}`, strings.Replace(string(raw), in.Key, "no", 1), `{"pad":"` + strings.Repeat("x", 70<<10) + `"}`} {
		if c, _ := tap(body); c < 400 || c >= 500 {
			t.Errorf("%.80s: %d", body, c)
		}
	}
	for _, scopes := range [][]string{{"widgets.read", "widgets.write"}, {"widgets.read"}} {
		_, tok, err := e.Auth.CreateAPIToken(t.Context(), "agent", scopes)
		if err != nil {
			t.Fatal(err)
		}
		e.Token = tok
		if c, _ := tap(string(raw)); c != http.StatusForbidden {
			t.Errorf("a token with %v pressed a button: %d", scopes, c)
		}
	}
	e.Token = ""
	if c, _ := tap(string(raw)); c != http.StatusUnauthorized {
		t.Error(c)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/widgets/events", ""); c != http.StatusUnauthorized {
		t.Error("a stranger listens", c)
	}
	if b.counter(1).Value != 3 {
		t.Fatal(b.counter(1).Value)
	}
}

func TestEventsTellThatAWidgetChanged(t *testing.T) {
	b := newBench(t)
	e := b.env
	widgets.Register(e.API, b.svc)
	e.Start()
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "reader", []string{"widgets.read"})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.Server.URL+"/api/v1/widgets/events", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(res.StatusCode, res.Header)
	}
	lines := make(chan string, 64)
	go func() {
		defer close(lines)
		for sc := bufio.NewScanner(res.Body); sc.Scan(); {
			if sc.Text() != "" {
				lines <- sc.Text()
			}
		}
	}()
	next := func() (string, bool) {
		select {
		case l, ok := <-lines:
			return l, ok
		case <-time.After(10 * time.Second):
			t.Fatal("nothing came")
		}
		return "", false
	}
	if l, _ := next(); l != "retry: 2000" {
		t.Fatal(l)
	}
	b.tap(b.at("blocks.1"), "done", "")
	if l, _ := next(); l != "event: changed" {
		t.Fatal(l)
	}
	if l, _ := next(); l != "data: 1" {
		t.Fatal("the event says more than that something changed: ", l)
	}
	b.svc.CloseStreams()
	for {
		if _, ok := next(); !ok {
			break
		}
	}
}

func FuzzTap(f *testing.F) {
	for _, s := range []string{`{}`, `{"done":true}`, `{"undo":true}`, `{"text":"hi"}`, `{"fields":{"tip":3}}`, `{"fields":{"tip":null},"text":"\u0000"}`, `{"action":"aaaaaaaaaaaaaaaa"}`} {
		for i := range 5 {
			f.Add(i, s)
		}
	}
	st, err := store.Open(f.Context(), ":memory:")
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { _ = st.Close() })
	run, pay := &fakeRunner{tree: "t"}, &fakePayments{}
	svc := widgets.New(st.Q, time.Now)
	svc.SetTx(st.Tx)
	svc.SetRunner(run)
	svc.SetPayments(pay)
	var d widgets.Definition
	if err := json.Unmarshal([]byte(tapDef), &d); err != nil {
		f.Fatal(err)
	}
	if _, err := svc.Define(f.Context(), "skill:shop", "kitchen", d); err != nil {
		f.Fatal(err)
	}
	n := 0
	f.Fuzz(func(t *testing.T, at int, body string) {
		ws, err := svc.Home().Widgets(t.Context())
		if err != nil || len(ws) != 1 {
			t.Fatal(err, ws)
		}
		taps := widgetdef.Taps(*ws[0].Definition)
		var in widgets.TapRequest
		_ = json.Unmarshal([]byte(body), &in)
		if in.Action == "" {
			in.Action = taps[uint(at)%uint(len(taps))].ID
		}
		n++
		in.Key = fmt.Sprintf("fuzz-%020d", n)
		a, err := svc.Tap(t.Context(), "kitchen", in)
		if err != nil {
			if !errors.Is(err, widgets.ErrInvalid) {
				t.Fatal(err)
			}
			return
		}
		if a.Widget == nil || a.Widget.Definition == nil {
			t.Fatalf("no widget after %q", body)
		}
		for _, r := range run.runs {
			if r.ref == "shop#pay" || !json.Valid([]byte(r.params)) {
				t.Fatalf("%+v", r)
			}
		}
		run.runs = run.runs[:0]
	})
}

func TestATapMovesWithItsRun(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name      string
		over, ok  bool
		endsLater bool
		want      int
	}{{"over and done", true, true, false, 1}, {"over and failed", true, false, false, 0}, {"fails later", false, false, true, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			b := newBench(t)
			b.define(waterDef)
			b.tap(b.at("blocks.0"), "started", "")
			if tc.over {
				b.run.over["run_next"] = tc.ok
			}
			b.svc.RunMoved(ctx, "run_1", "run_next")
			b.svc.RunMoved(ctx, "run_unknown", "run_other")
			b.svc.RunEnded(ctx, "run_1", false)
			if tc.endsLater {
				if b.counter(0).Value != 1 {
					t.Fatal("taken back while the run goes on")
				}
				b.svc.RunEnded(ctx, "run_next", tc.ok)
			}
			if got := int(b.counter(0).Value); got != tc.want {
				t.Fatal(got)
			}
		})
	}
}
