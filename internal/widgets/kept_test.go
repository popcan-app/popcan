package widgets_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const keptDef = `{"title":"Cups","face":{"big":"1","buttons":[{"label":"More","action":"state:n?step=1&max=30"},{"label":"Turn","action":"state:open?toggle"}],
	"rows":[{"title":"Week","action":"state:tab=\"week\""}]}}`

var keptFirst = widgetdef.States{"n": 0.0, "open": false, "tab": "day"}

func (b *bench) press(place string) widgets.TapAnswer {
	b.Helper()
	shown := b.glasses()
	id := shown.Taps[place]
	if id == "" {
		b.Fatalf("no tap at %s: %v", place, shown.Taps)
	}
	b.n++
	a, err := b.svc.Tap(b.Context(), "glasses", widgets.TapRequest{Action: id, Version: shown.UpdatedAt, Key: fmt.Sprintf("key-%012d", b.n)})
	if err != nil {
		b.Fatal(err)
	}
	return a
}

func (b *bench) kept() widgetdef.States {
	b.Helper()
	s, err := b.svc.States(b.Context(), "skill:shop", "glasses")
	if err != nil {
		b.Fatal(err)
	}
	return s
}

func TestATapChangesAKeptValueAndRunsNothing(t *testing.T) {
	b := newBench(t)
	var redrawn []string
	b.svc.SetRedraw(func(slug string) { redrawn = append(redrawn, slug) })
	if err := b.keep(keptFirst, map[string]string{"s": keptDef}); err != nil {
		t.Fatal(err)
	}
	if len(b.kept()) != 0 {
		t.Fatal(b.kept())
	}
	for _, place := range []string{"face.buttons.0", "face.buttons.0", "face.buttons.1", "face.rows.0"} {
		if a := b.press(place); a.Outcome != "done" || a.Run != "" {
			t.Fatalf("%s: %+v", place, a)
		}
	}
	if s := b.kept(); s["n"] != 2.0 || s["open"] != true || s["tab"] != "week" {
		t.Fatal(s)
	}
	if a := b.press("face.rows.0"); a.Outcome != "done" || len(redrawn) != 4 || redrawn[0] != "shop" {
		t.Fatalf("the same value drew again: %+v %v", a, redrawn)
	}
	if len(b.run.runs) != 0 {
		t.Fatal(b.run.runs)
	}
	if s, err := b.svc.States(t.Context(), "skill:other", "glasses"); err != nil || s != nil {
		t.Fatal(s, err)
	}
}

func TestPressesOfAnOlderDrawingAllCount(t *testing.T) {
	b := newBench(t)
	if err := b.keep(keptFirst, map[string]string{"s": keptDef}); err != nil {
		t.Fatal(err)
	}
	shown := b.glasses()
	b.now++
	if err := b.keep(keptFirst, map[string]string{"s": strings.Replace(keptDef, `"big":"1"`, `"big":"2"`, 1)}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			in := widgets.TapRequest{Action: shown.Taps["face.buttons.0"], Version: shown.UpdatedAt, Key: fmt.Sprintf("many-%011d", i)}
			for range 2 {
				if a, err := b.svc.Tap(t.Context(), "glasses", in); err != nil || a.Outcome != "done" {
					t.Error(a, err)
				}
			}
		})
	}
	wg.Wait()
	if s := b.kept(); s["n"] != 20.0 {
		t.Fatal(s)
	}
	for range 10 {
		b.press("face.buttons.0")
	}
	if a := b.press("face.buttons.0"); a.Outcome != "refused" || a.Reason != "limit" || b.kept()["n"] != 30.0 {
		t.Fatalf("%+v %v", a, b.kept())
	}
}

func TestADrawingForgetsWhatItNoLongerReads(t *testing.T) {
	b := newBench(t)
	if err := b.keep(keptFirst, map[string]string{"s": keptDef}); err != nil {
		t.Fatal(err)
	}
	b.press("face.buttons.0")
	b.press("face.buttons.1")
	b.press("face.rows.0")
	old := b.glasses()
	next := strings.Replace(keptDef, `state:n?step=1&max=30`, `state:n=\"many\"`, 1)
	next = strings.Replace(next, `state:open?toggle`, `state:n=\"few\"`, 1)
	if err := b.keep(widgetdef.States{"n": "few"}, map[string]string{"s": next}); !errors.Is(err, widgets.ErrInvalid) {
		t.Fatal("a row changes a value nobody reads", err)
	}
	if s := b.kept(); len(s) != 3 {
		t.Fatal("a refused drawing changed what is kept", s)
	}
	b.now++
	if err := b.keep(widgetdef.States{"n": "few", "tab": "day"}, map[string]string{"s": next}); err != nil {
		t.Fatal(err)
	}
	if s := b.kept(); len(s) != 1 || s["tab"] != "week" {
		t.Fatal(s)
	}
	a, err := b.svc.Tap(t.Context(), "glasses", widgets.TapRequest{Action: old.Taps["face.buttons.0"], Version: old.UpdatedAt, Key: "key-of-an-old-one"})
	if err != nil || a.Outcome != "stale" || len(b.kept()) != 1 {
		t.Fatalf("%+v %v", a, err)
	}
	if err := b.keep(nil, map[string]string{"s": smallDef}); err != nil || len(b.kept()) != 0 {
		t.Fatal(err, b.kept())
	}
}

func TestOnlyAViewKeepsValues(t *testing.T) {
	b := newBench(t)
	d := def(t, keptDef)
	if _, err := b.svc.Define(t.Context(), "skill:shop", "plain", d); !errors.Is(err, widgets.ErrInvalid) || !strings.Contains(err.Error(), "useState") {
		t.Fatal(err)
	}
	if err := b.keep(keptFirst, map[string]string{"s": strings.Replace(keptDef, "state:n?step=1&max=30", "state:n?toggle", 1)}); !errors.Is(err, widgets.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestAPausedSkillsValuesStay(t *testing.T) {
	b := newBench(t)
	if err := b.keep(keptFirst, map[string]string{"s": keptDef}); err != nil {
		t.Fatal(err)
	}
	shown := b.glasses()
	b.svc.SetPaused(func(context.Context, string) bool { return true })
	a, err := b.svc.Tap(t.Context(), "glasses", widgets.TapRequest{Action: shown.Taps["face.buttons.0"], Version: shown.UpdatedAt, Key: "key-while-paused"})
	if err != nil || a.Outcome != "refused" || a.Reason != "paused" || len(b.kept()) != 0 {
		t.Fatalf("%+v %v", a, err)
	}
}

func TestAValueMayOnlyChangeWhileItsViewCanBeDrawn(t *testing.T) {
	b := newBench(t)
	if err := b.keep(keptFirst, map[string]string{"s": keptDef}); err != nil {
		t.Fatal(err)
	}
	var why error
	b.svc.SetDrawable(func(_ context.Context, slug, id string) error {
		if slug != "shop" || id != "glasses" {
			t.Error(slug, id)
		}
		return why
	})
	for reason, err := range map[string]error{"not_approved": widgets.ErrNotApproved, "gone": widgets.ErrNoFunction} {
		why = err
		if a := b.press("face.buttons.0"); a.Outcome != "refused" || a.Reason != reason || len(b.kept()) != 0 {
			t.Fatalf("%+v %v", a, b.kept())
		}
	}
	why = nil
	if a := b.press("face.buttons.0"); a.Outcome != "done" || b.kept()["n"] != 1.0 {
		t.Fatalf("%+v %v", a, b.kept())
	}
}

func TestOnlyTheOwnersSessionChangesAValue(t *testing.T) {
	b := newBench(t)
	if err := b.keep(keptFirst, map[string]string{"s": keptDef}); err != nil {
		t.Fatal(err)
	}
	shown, e := b.glasses(), b.env
	widgets.Register(e.API, b.svc)
	e.Start()
	e.Owner()
	raw, _ := json.Marshal(widgets.TapRequest{Action: shown.Taps["face.buttons.0"], Version: shown.UpdatedAt, Key: "key-of-one-press"})
	tap := func() int {
		c, _ := e.Do(http.MethodPost, "/api/v1/widgets/glasses/tap", string(raw))
		return c
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"widgets.read", "widgets.write"})
	if err != nil {
		t.Fatal(err)
	}
	if e.Token = tok; tap() != http.StatusForbidden || len(b.kept()) != 0 {
		t.Fatal("a token changed a value", b.kept())
	}
	if e.Token = ""; tap() != http.StatusUnauthorized || len(b.kept()) != 0 {
		t.Fatal("a stranger changed a value", b.kept())
	}
}

func TestAPhoneGetsTheDrawingAndNotTheValues(t *testing.T) {
	b := newBench(t)
	if err := b.keep(keptFirst, map[string]string{"s": keptDef}); err != nil {
		t.Fatal(err)
	}
	b.press("face.rows.0")
	s, err := b.svc.Render(t.Context(), "glasses", "android", "s")
	if err != nil {
		t.Fatal(err)
	}
	snapshotOf(t, s)
	out, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(out)
	if strings.Contains(raw, "initial") || strings.Contains(raw, `"values"`) || strings.Contains(raw, `"kept"`) {
		t.Fatal(raw)
	}
	ids := []string{}
	for _, id := range b.glasses().Taps {
		if strings.Contains(raw, id) {
			ids = append(ids, id)
		}
	}
	if slices.Sort(ids); len(ids) != 3 {
		t.Fatalf("%v of the presses are in %s", ids, raw)
	}
}
