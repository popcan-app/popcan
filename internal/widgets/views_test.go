package widgets_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const (
	smallDef = `{"title":"Glasses","face":{"title":"Small"},"blocks":[{"type":"counter","id":"water","label":"Water","value":0}]}`
	largeDef = `{"title":"Glasses","face":{"title":"Large"},"blocks":[
		{"type":"counter","id":"water","label":"Water","value":0},
		{"type":"check","id":"todo","items":[{"id":"milk","title":"Milk"}]},
		{"type":"reveal","label":"Door","button":"Show","secret":{"text":"471 902"}}]}`
)

func (b *bench) publish(defs map[string]string) error {
	b.Helper()
	return b.keep(nil, defs)
}

func (b *bench) keep(states widgetdef.States, defs map[string]string) error {
	b.Helper()
	var drawn []widgets.Drawn
	for _, size := range []string{"s", "m", "l", "w"} {
		if js := defs[size]; js != "" {
			drawn = append(drawn, widgets.Drawn{Size: size, Def: def(b.T, js)})
		}
	}
	return b.svc.Publish(b.Context(), "skill:shop", "glasses", drawn, states, nil, func(q *db.Queries, trees map[string]string) error {
		for size, tree := range trees {
			if err := q.PutRenderedView(b.Context(), db.PutRenderedViewParams{Skill: "shop", Name: "glasses", Size: size, Kind: "widget", Item: "glasses", Tree: tree}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (b *bench) glasses() home.HomeWidget {
	b.Helper()
	ws, err := b.svc.Home().Widgets(b.Context())
	if err != nil {
		b.Fatal(err)
	}
	for _, w := range ws {
		if v, ok := home.Shown(widgets.HomeSource, w); ok && strings.HasSuffix(v.ID, "glasses") {
			return v
		}
	}
	b.Fatal("not shown")
	return home.HomeWidget{}
}

func TestATapOnTheSizeTheOwnerLooksAt(t *testing.T) {
	b := newBench(t)
	if err := b.publish(map[string]string{"s": smallDef, "l": largeDef}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := b.svc.SetLayout(ctx, "glasses", widgets.Layout{Size: "l", Tone: "plain"}); err != nil {
		t.Fatal(err)
	}
	w, err := b.svc.Size(ctx, "glasses", "l")
	if err != nil || w.Face.Title != "Large" || len(w.Blocks) != 3 {
		t.Fatalf("%+v %v", w, err)
	}
	shown := b.glasses()
	if shown.Definition.Face.Title != "Large" || shown.Taps["blocks.1#milk"] == "" {
		t.Fatalf("%+v", shown)
	}
	yes := true
	a, err := b.svc.Tap(ctx, "glasses", widgets.TapRequest{Action: shown.Taps["blocks.1#milk"], Version: shown.UpdatedAt, Key: "key-000000000001", Size: "l", Done: &yes})
	if err != nil || a.Outcome != "done" || a.Widget == nil || a.Widget.Size != "l" || !a.Widget.Definition.Blocks[1].(*widgetdef.Checklist).Items[0].Done {
		t.Fatalf("%+v %v", a, err)
	}
	a, err = b.svc.Tap(ctx, "glasses", widgets.TapRequest{Action: shown.Taps["blocks.0"], Version: shown.UpdatedAt, Key: "key-000000000002", Size: "l"})
	if err != nil || a.Outcome != "done" {
		t.Fatalf("%+v %v", a, err)
	}
	if _, err := b.svc.SetLayout(ctx, "glasses", widgets.Layout{Size: "s", Tone: "plain"}); err != nil {
		t.Fatal(err)
	}
	if n := b.glasses().Definition.Blocks[0].(*widgetdef.Counter).Value; n != 1 {
		t.Fatalf("a counter does not follow into the other size: %v", n)
	}
	if err := b.publish(map[string]string{"s": smallDef, "l": largeDef}); err != nil {
		t.Fatal(err)
	}
	if n := b.glasses().Definition.Blocks[0].(*widgetdef.Counter).Value; n != 1 {
		t.Fatalf("drawing again lost what the owner tapped: %v", n)
	}
}

func TestRevealInTheSizeTheOwnerLooksAt(t *testing.T) {
	b := newBench(t)
	if err := b.publish(map[string]string{"s": smallDef, "l": largeDef}); err != nil {
		t.Fatal(err)
	}
	w, err := b.svc.Get(t.Context(), "glasses")
	if err != nil {
		t.Fatal(err)
	}
	if v, err := b.svc.Reveal(t.Context(), "glasses", 2, w.UpdatedAt, "l"); err != nil || v.Text != "471 902" {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err := b.svc.Reveal(t.Context(), "glasses", 2, w.UpdatedAt, "s"); !errors.Is(err, widgets.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestPublishIsAllOrNothing(t *testing.T) {
	b := newBench(t)
	if err := b.publish(map[string]string{"s": smallDef}); err != nil {
		t.Fatal(err)
	}
	for name, defs := range map[string]map[string]string{
		"none":    {},
		"one bad": {"s": largeDef, "m": `{"title":"x","blocks":[{"type":"image","src":"https://evil.example/x.png","alt":"x"}]}`},
	} {
		if err := b.publish(defs); !errors.Is(err, widgets.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if w, _ := b.svc.Get(t.Context(), "glasses"); w.Face.Title != "Small" || len(w.Blocks) != 1 {
		t.Fatalf("%+v", w)
	}
	if err := b.svc.Publish(t.Context(), "skill:other", "glasses", []widgets.Drawn{{Size: "s", Def: def(t, smallDef)}}, nil, nil, nil); err == nil {
		t.Fatal("a skill drew over the widget of another")
	}
}

func TestATickOnlyTheLargeSizeShowsOutlivesANewDrawing(t *testing.T) {
	b := newBench(t)
	list := func(title, items string) string {
		return `{"title":"List","face":{"title":"` + title + `"},"blocks":[{"type":"check","id":"todo","items":[` + items + `]}]}`
	}
	milk, eggs := `{"id":"milk","title":"Milk"}`, `{"id":"eggs","title":"Eggs"}`
	if err := b.publish(map[string]string{"s": list("Small", milk), "l": list("Large", milk+","+eggs)}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := b.svc.SetLayout(ctx, "glasses", widgets.Layout{Size: "l", Tone: "plain"}); err != nil {
		t.Fatal(err)
	}
	shown, yes := b.glasses(), true
	a, err := b.svc.Tap(ctx, "glasses", widgets.TapRequest{Action: shown.Taps["blocks.0#eggs"], Version: shown.UpdatedAt, Key: "key-000000000001", Size: "l", Done: &yes})
	if err != nil || a.Outcome != "done" {
		t.Fatalf("%+v %v", a, err)
	}
	if err := b.publish(map[string]string{"s": list("Small 2", milk), "l": list("Large 2", milk+","+eggs)}); err != nil {
		t.Fatal(err)
	}
	if items := b.glasses().Definition.Blocks[0].(*widgetdef.Checklist).Items; len(items) != 2 || !items[1].Done {
		t.Fatalf("the tick is gone: %+v", items)
	}
}
