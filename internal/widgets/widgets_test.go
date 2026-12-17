package widgets_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

func def(t *testing.T, js string) widgets.Definition {
	t.Helper()
	var d widgets.Definition
	if err := json.Unmarshal([]byte(js), &d); err != nil {
		t.Fatalf("%s: %v", js, err)
	}
	return d
}

func blocks(t *testing.T, js string) widgetdef.Blocks {
	t.Helper()
	var bs widgetdef.Blocks
	if err := json.Unmarshal([]byte(js), &bs); err != nil {
		t.Fatalf("%s: %v", js, err)
	}
	return bs
}

const sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestService(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	ctx := t.Context()
	d := def(t, `{"title":"Points","icon":"star","accent":"ok","size":"m","blocks":[{"type":"stat","value":"18,450","unit":"pts"}]}`)
	w, err := svc.Define(ctx, "skill:greenleaf", "points", d)
	if err != nil || w.Size != "m" || w.Blocks[0].(*widgetdef.Stat).Value != "18,450" {
		t.Fatal(err, w)
	}
	if _, err := svc.Define(ctx, "skill:other", "points", d); !errors.Is(err, widgets.ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, "skill:other", "points", nil, nil); !errors.Is(err, widgets.ErrForbidden) {
		t.Fatal(err)
	}
	if err := svc.Remove(ctx, "skill:other", "points"); !errors.Is(err, widgets.ErrForbidden) {
		t.Fatal(err)
	}
	w, err = svc.Update(ctx, "skill:greenleaf", "points", nil, blocks(t, `[{"type":"list","items":[{"id":"a","title":"EX-1","status":"ok"}]}]`))
	if err != nil || w.Blocks[0].(*widgetdef.List).Items[0].Title != "EX-1" {
		t.Fatal(err, w)
	}
	if _, err := svc.SetLayout(ctx, "points", widgets.Layout{Size: "l", Tone: "tint", Position: 3}); err != nil {
		t.Fatal(err)
	}
	d.HideHeader = true
	if _, err := svc.Define(ctx, "skill:greenleaf", "points", d); err != nil {
		t.Fatal(err)
	}
	w, _ = svc.Get(ctx, "points")
	if w.Size != "l" || w.Tone != "tint" || !w.HideHeader {
		t.Fatalf("code changed the owner's layout: %+v", w)
	}
	for i := range widgets.MaxPerOwner + 1 {
		_, err = svc.Define(ctx, "skill:many", "w"+strings.Repeat("x", i+1), d)
	}
	if !errors.Is(err, widgets.ErrTooMany) {
		t.Fatal(err)
	}
}

func TestValidation(t *testing.T) {
	cases := []struct {
		name, js string
		path     string
	}{
		{"ok", `{"title":"A","blocks":[{"type":"chart","kind":"bar","values":[1,2],"labels":["Mon","Tue"],"label":"Visits"}]}`, ""},
		{"counter", `{"title":"A","blocks":[{"type":"stat","value":"12","delta":"+3"},{"type":"chart","kind":"spark","values":[9,12]}]}`, ""},
		{"empty title", `{"title":" ","blocks":[]}`, "title"},
		{"long title", `{"title":"` + strings.Repeat("a", 81) + `","blocks":[]}`, "title"},
		{"control chars", `{"title":"a\u001b[31m","blocks":[]}`, "title"},
		{"icon", `{"title":"a","icon":"<script>","blocks":[]}`, "icon"},
		{"legacy icon", `{"title":"a","icon":"cart","blocks":[]}`, ""},
		{"accent", `{"title":"a","accent":"red","blocks":[]}`, "accent"},
		{"version", `{"version":2,"title":"a","blocks":[]}`, "version"},
		{"chart kind", `{"title":"a","blocks":[{"type":"chart","kind":"pie","values":[]}]}`, "blocks.0.kind"},
		{"status", `{"title":"a","blocks":[{"type":"list","items":[{"id":"a","title":"b","status":"danger"}]}]}`, "blocks.0.items.0.status"},
		{"item id", `{"title":"a","blocks":[{"type":"list","items":[{"title":"b"}]}]}`, "blocks.0.items.0.id"},
		{"duplicate item", `{"title":"a","blocks":[{"type":"list","items":[{"id":"a","title":"b"},{"id":"a","title":"c"}]}]}`, "blocks.0.items.1"},
		{"item image", `{"title":"a","blocks":[{"type":"list","items":[{"id":"a","title":"b","image":"asset:` + sha + `"}]}]}`, ""},
		{"item url", `{"title":"a","blocks":[{"type":"list","items":[{"id":"a","title":"b","image":"https://example.com/a.png"}]}]}`, "blocks.0.items.0.image"},
		{"image", `{"title":"a","blocks":[{"type":"image","src":"asset:` + sha + `","alt":"Promo"}]}`, ""},
		{"image media path", `{"title":"a","blocks":[{"type":"image","src":"/media/` + sha + `","alt":""}]}`, "blocks.0.src"},
		{"qr", `{"title":"a","blocks":[{"type":"code","format":"qr","value":"https://example.com","ecLevel":"H","version":5,"label":"Ticket"}]}`, ""},
		{"ean13 check digit", `{"title":"a","blocks":[{"type":"code","format":"ean13","value":"4006381333932","label":"Card"}]}`, "blocks.0"},
		{"code modules", `{"title":"a","blocks":[{"type":"code","kind":"qr","modules":["1"],"label":"x"}]}`, "blocks.0"},
		{"code format", `{"title":"a","blocks":[{"type":"code","format":"maxicode","value":"1","label":"x"}]}`, "blocks.0.format"},
		{"unknown block", `{"title":"a","blocks":[{"type":"html","html":"<b>"}]}`, "blocks.0.type"},
		{"unknown field", `{"title":"a","blocks":[{"type":"text","text":"x","html":"<b>"}]}`, "blocks.0"},
		{"shortcuts", `{"title":"a","blocks":[{"type":"shortcuts","items":[{"id":"p","label":"Promos","icon":"play","accent":"ok","action":"greenleaf#promos"}]}]}`, ""},
		{"shortcut url", `{"title":"a","blocks":[{"type":"shortcuts","items":[{"id":"p","label":"P","icon":"play","action":"https://example.com"}]}]}`, "blocks.0.items.0.action"},
		{"shortcut icon", `{"title":"a","blocks":[{"type":"shortcuts","items":[{"id":"p","label":"P","icon":"<svg>","action":"a#b"}]}]}`, "blocks.0.items.0.icon"},
		{"gallery", `{"title":"a","blocks":[{"type":"gallery","items":[{"id":"g","label":"Cart","failed":true,"action":"run_abcdefghijklmnop"}]}]}`, ""},
		{"shot run", `{"title":"a","blocks":[{"type":"gallery","items":[{"id":"g","label":"Cart","action":"../../etc"}]}]}`, "blocks.0.items.0.action"},
		{"cta", `{"title":"a","blocks":[{"type":"cta","icon":"camera","text":"Scan the QR","label":"Scan","action":"cards#scan"}]}`, ""},
		{"cta without action", `{"title":"a","blocks":[{"type":"cta","icon":"camera","text":"Scan","label":"Scan"}]}`, "blocks.0.action"},
		{"button fields", `{"title":"a","blocks":[{"type":"button","label":"Top up","action":"card#topup","fields":[{"kind":"number","name":"amount","label":"Amount","min":1},{"kind":"select","name":"card","label":"Card","options":[{"value":"a","label":"A"}]}]}]}`, ""},
		{"select without options", `{"title":"a","blocks":[{"type":"button","label":"Go","action":"a#b","fields":[{"kind":"select","name":"x","label":"X"}]}]}`, "blocks.0.fields.0.options"},
		{"row", `{"title":"a","blocks":[{"type":"row","blocks":[{"type":"ring","value":3,"max":4,"label":"Steps"},{"type":"divider"}]}]}`, ""},
		{"too deep", `{"title":"a","blocks":[{"type":"row","blocks":[{"type":"row","blocks":[{"type":"row","blocks":[{"type":"row","blocks":[]}]}]}]}]}`, "blocks.0.blocks.0.blocks.0.blocks.0"},
		{"wallet", `{"title":"a","blocks":[{"type":"wallet","pass":{"id":"gl","name":"Greenleaf","balance":"18,450","code":{"format":"code128","value":"GL-4400","label":"Card"}}}]}`, ""},
		{"wallet code", `{"title":"a","blocks":[{"type":"wallet","pass":{"id":"gl","name":"Greenleaf","code":{"format":"ean8","value":"12","label":"Card"}}}]}`, "blocks.0.pass.code"},
		{"legacy", `{"title":"a","blocks":[{"kind":"progress","current":3,"max":4}]}`, ""},
	}
	for _, c := range cases {
		var d widgets.Definition
		err := json.Unmarshal([]byte(c.js), &d)
		if err == nil {
			err = d.Validate()
		}
		var e *widgetdef.Error
		switch {
		case c.path == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.path != "" && (!errors.As(err, &e) || e.Path != c.path || !errors.Is(err, widgets.ErrInvalid)):
			t.Errorf("%s: want %s, got %v", c.name, c.path, err)
		}
	}
	for in, ok := range map[string]bool{"points": true, "a-1": true, "-a": false, "A": false, "a/b": false, "": false, strings.Repeat("a", 49): false} {
		if widgets.ValidID(in) != ok {
			t.Errorf("%q", in)
		}
	}
}

func TestAssetsMustExist(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, time.Now)
	svc.SetAssets(func(_ context.Context, id string) bool { return id == sha })
	ctx := t.Context()
	other := strings.Repeat("f", 64)
	if _, err := svc.Define(ctx, "agent", "img", def(t, `{"title":"a","blocks":[{"type":"image","src":"asset:`+sha+`","alt":"x"}]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, "agent", "img", nil, blocks(t, `[{"type":"gallery","items":[{"id":"g","label":"x","src":"asset:`+other+`"}]}]`)); !errors.Is(err, widgets.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestOwnRefs(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, time.Now)
	ctx := t.Context()
	block := func(ref string) widgets.Definition {
		return def(t, `{"title":"S","blocks":[{"type":"row","blocks":[{"type":"button","label":"P","action":"`+ref+`"}]}]}`)
	}
	cases := []struct {
		owner, ref string
		ok         bool
	}{
		{"skill:greenleaf", "greenleaf#promos", true},
		{"skill:greenleaf", "bank#transfer", false},
		{"skill:green", "greenleaf#promos", false},
		{"agent", "bank#transfer", true},
		{"mcp:tok_1", "greenleaf#promos", true},
	}
	for i, c := range cases {
		_, err := svc.Define(ctx, c.owner, "w"+strings.Repeat("x", i+1), block(c.ref))
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, widgets.ErrInvalid)) {
			t.Errorf("%s %s: %v", c.owner, c.ref, err)
		}
	}
	if _, err := svc.Define(ctx, "skill:greenleaf", "own", block("greenleaf#a")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, "skill:greenleaf", "own", nil, blocks(t, `[{"type":"cta","icon":"zap","text":"Go","label":"Go","action":"bank#transfer"}]`)); !errors.Is(err, widgets.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestLegacyRows(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, time.Now)
	ctx := t.Context()
	legacy := `[{"kind":"chart","chart":"bar","values":[1,2,3],"labels":["a","b","c"],"value":"6","unit":"pts"},{"kind":"list","items":[{"id":"x","title":"X","status":"danger"}]},{"kind":"shortcuts","shortcuts":[{"id":"s","label":"S","icon":"cart","run":"shop#go"}]}]`
	if _, err := e.Store.DB.ExecContext(ctx, `INSERT INTO widgets (id, owner, title, icon, accent, blocks, created_at, updated_at) VALUES ('old', 'agent', 'Old', 'mail', 'danger', ?, 1, 1)`, legacy); err != nil {
		t.Fatal(err)
	}
	w, err := svc.Get(ctx, "old")
	if err != nil || len(w.Blocks) != 4 || w.Icon != "message" {
		t.Fatal(err, w)
	}
	chart := w.Blocks[1].(*widgetdef.Chart)
	if chart.Kind != "bar" || len(chart.Labels) != 3 || chart.Label != "Old" {
		t.Fatalf("%+v", chart)
	}
	if w.Blocks[2].(*widgetdef.List).Items[0].Status != "error" || w.Blocks[3].(*widgetdef.Shortcuts).Items[0].Icon != "shopping-cart" {
		t.Fatalf("%+v", w.Blocks)
	}
	v := widgets.View(w)
	if len(v.Blocks) != 4 || widgetdef.Check(&v, widgetdef.View) != nil {
		t.Fatalf("%+v", v)
	}
}

func TestAPI(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, time.Now)
	widgets.Register(e.API, svc)
	e.Start()
	e.Owner()
	if _, err := svc.Define(t.Context(), "agent", "today", def(t, `{"title":"Today","blocks":[{"type":"text","text":"Milk"}]}`)); err != nil {
		t.Fatal(err)
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/widgets", ""); c != 200 || !strings.Contains(b, `"today"`) || !strings.Contains(b, `{"type":"text","text":"Milk"}`) {
		t.Fatal(c, b)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/widgets/today/layout", `{"size":"x","tone":"plain","position":0,"hidden":false}`); c != 422 {
		t.Fatal(c)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/widgets/today/layout", `{"size":"w","tone":"plain","position":0,"hidden":true}`); c != 200 {
		t.Fatal(c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/widgets/today", ""); c != 204 {
		t.Fatal(c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/widgets/today", ""); c != 404 {
		t.Fatal(c)
	}
}

func TestHomeMarksFailing(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	ctx := t.Context()
	d := def(t, `{"title":"Promos","blocks":[{"type":"shortcuts","items":[{"id":"a","label":"Claim","icon":"gift","action":"promo#claim"},{"id":"b","label":"List","icon":"star","action":"promo#list"}]}]}`)
	if _, err := svc.Define(ctx, "skill:promo", "promos", d); err != nil {
		t.Fatal(err)
	}
	svc.SetHealth(func(_ context.Context, refs []string) map[string]bool { return map[string]bool{"promo#claim": true} })
	ws, err := svc.Home().Widgets(ctx)
	if err != nil || len(ws) != 1 {
		t.Fatal(err, ws)
	}
	if f := ws[0].Failing; len(f) != 1 || f[0] != "promo#claim" || ws[0].Definition == nil {
		t.Fatalf("%+v", ws[0])
	}
}

func TestHomeRedrawsChangedWidgets(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	ctx := t.Context()
	if _, err := svc.Define(ctx, "agent", "card", def(t, `{"title":"Card","blocks":[{"type":"code","format":"qr","value":"A","label":"Card"}]}`)); err != nil {
		t.Fatal(err)
	}
	first, err := svc.Home().Widgets(ctx)
	if err != nil || len(first) != 1 {
		t.Fatal(err, first)
	}
	again, _ := svc.Home().Widgets(ctx)
	if again[0].Definition.Blocks[0] != first[0].Definition.Blocks[0] {
		t.Fatal("drawn again without a change")
	}
	if _, err := svc.Update(ctx, "agent", "card", nil, blocks(t, `[{"type":"text","text":"changed"}]`)); err != nil {
		t.Fatal(err)
	}
	ws, _ := svc.Home().Widgets(ctx)
	if txt, ok := ws[0].Definition.Blocks[0].(*widgetdef.Text); !ok || txt.Text != "changed" {
		t.Fatalf("%+v", ws[0].Definition.Blocks[0])
	}
	if err := svc.Remove(ctx, "agent", "card"); err != nil {
		t.Fatal(err)
	}
	if ws, _ := svc.Home().Widgets(ctx); len(ws) != 0 {
		t.Fatal(ws)
	}
}
