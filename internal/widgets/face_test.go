package widgets_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const (
	cardSecret   = "4400 1234 5678"
	ticketSecret = "TICKET-99"
	secretDef    = `{"title":"Wallet","face":{"title":"Two codes","buttons":[{"label":"Refresh","action":"shop#sync"}]},"blocks":[
		{"type":"reveal","label":"Card number","button":"Show","secret":{"text":"` + cardSecret + `"}},
		{"type":"reveal","label":"Ticket","button":"Show","secret":{"code":{"format":"qr","value":"` + ticketSecret + `","label":"Ticket"}}},
		{"type":"counter","label":"Cups","value":2,"action":"shop#cup"}]}`
)

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRevealSecretNeverLeavesBeforeTheTap(t *testing.T) {
	e := apitest.New(t)
	now := int64(99)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(now, 0) })
	hs := home.New(e.Store, store.NopLogger())
	hs.Add(svc.Home())
	widgets.Register(e.API, svc)
	home.Register(e.API, hs)
	e.Start()
	ctx := t.Context()
	saved, err := svc.Define(ctx, "skill:shop", "wallet", def(t, secretDef))
	if err != nil {
		t.Fatal(err)
	}
	now = 100
	updated, err := svc.Update(ctx, "skill:shop", "wallet", nil, def(t, secretDef).Blocks)
	if err != nil {
		t.Fatal(err)
	}
	list, err := svc.List(ctx, "skill:shop")
	if err != nil {
		t.Fatal(err)
	}
	laid, err := svc.SetLayout(ctx, "wallet", widgets.Layout{Size: "l", Tone: "plain"})
	if err != nil {
		t.Fatal(err)
	}
	e.Owner()
	seen := map[string]string{}
	for name, v := range map[string]any{"define": saved, "update": updated, "list": list, "layout": laid} {
		raw, _ := json.Marshal(v)
		seen[name] = string(raw)
	}
	for _, path := range []string{"/api/v1/widgets", "/api/v1/home/widgets"} {
		code, body := e.Do(http.MethodGet, path, "")
		if code != http.StatusOK || !strings.Contains(body, "Card number") {
			t.Fatalf("%s: %d %s", path, code, body)
		}
		seen[path] = body
	}
	for name, body := range seen {
		for _, leak := range []string{cardSecret, ticketSecret, `"secret"`, `"modules"`} {
			if strings.Contains(body, leak) {
				t.Errorf("%s answers %q: %s", name, leak, body)
			}
		}
	}

	open := func(body string) (int, string) {
		return e.Do(http.MethodPost, "/api/v1/widgets/wallet/reveal", body)
	}
	if code, body := open(`{"block":0,"updatedAt":100}`); code != http.StatusOK || !strings.Contains(body, cardSecret) || strings.Contains(body, ticketSecret) {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := open(`{"block":1,"updatedAt":100}`); code != http.StatusOK || !strings.Contains(body, `"modules"`) || strings.Contains(body, ticketSecret) {
		t.Fatalf("%d %s", code, body)
	}
	for body, want := range map[string]int{`{"block":2,"updatedAt":100}`: 404, `{"block":9,"updatedAt":100}`: 404, `{"block":0,"updatedAt":99}`: 409, `{"block":-1,"updatedAt":100}`: 422, `{"block":0}`: 422} {
		if code, got := open(body); code != want || strings.Contains(got, cardSecret) {
			t.Errorf("%s: %d %s", body, code, got)
		}
	}
	for _, scopes := range [][]string{{"widgets.read", "widgets.write"}, {"widgets.read"}} {
		_, tok, err := e.Auth.CreateAPIToken(ctx, "agent", scopes)
		if err != nil {
			t.Fatal(err)
		}
		e.Token = tok
		if code, got := open(`{"block":0,"updatedAt":100}`); code != http.StatusForbidden || strings.Contains(got, cardSecret) {
			t.Errorf("a token with %v opened it: %d %s", scopes, code, got)
		}
	}
	e.Token = ""
	if code, got := open(`{"block":0,"updatedAt":100}`); code != http.StatusUnauthorized || strings.Contains(got, cardSecret) {
		t.Errorf("a stranger opened it: %d %s", code, got)
	}
}

func TestRevealFollowsTheShownBlocks(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	ctx := t.Context()
	if _, err := svc.Define(ctx, "agent", "w", def(t, secretDef)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.DB.ExecContext(ctx, `UPDATE widgets SET blocks = replace(blocks, '"action":"shop#cup"', '"action":"gone"') WHERE id = 'w'`); err != nil {
		t.Fatal(err)
	}
	list, err := svc.List(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	v := widgets.View(list[0])
	if len(v.Blocks) != 2 || v.Blocks[1].Type() != "reveal" {
		t.Fatalf("%+v", v.Blocks)
	}
	if s, err := svc.Reveal(ctx, "w", 1, 100, ""); err != nil || s.Code == nil {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := svc.Reveal(ctx, "w", 2, 100, ""); !errors.Is(err, widgets.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestUpdateKeepsOrReplacesTheFace(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	ctx := t.Context()
	if _, err := svc.Define(ctx, "skill:shop", "w", def(t, `{"title":"Cups","face":{"palette":"rust","big":"2"},"blocks":[{"type":"counter","label":"Cups","value":2,"action":"shop#cup"}]}`)); err != nil {
		t.Fatal(err)
	}
	three := blocks(t, `[{"type":"counter","label":"Cups","value":3,"action":"shop#cup"}]`)
	w, err := svc.Update(ctx, "skill:shop", "w", nil, three)
	if err != nil || w.Face == nil || w.Face.Big != "2" {
		t.Fatalf("%+v %v", w, err)
	}
	w, err = svc.Update(ctx, "skill:shop", "w", &widgetdef.Face{Big: "3"}, three)
	if err != nil || w.Face.Big != "3" || w.Face.Palette != "" {
		t.Fatalf("%+v %v", w, err)
	}
	if _, err := svc.Update(ctx, "skill:shop", "w", nil, blocks(t, `[{"type":"stat","value":"1"}]`)); !errors.Is(err, widgets.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, "skill:shop", "w", nil, blocks(t, `[{"type":"counter","label":"Cups","value":3,"action":"bank#pay"}]`)); !errors.Is(err, widgets.ErrInvalid) {
		t.Fatal("a skill's block runs another skill", err)
	}
	for _, face := range []*widgetdef.Face{{Rows: []widgetdef.FaceRow{{Title: "Pay", Action: "bank#pay"}}}, {S: &widgetdef.FaceSize{Buttons: []widgetdef.FaceButton{{Label: "Pay", Action: "bank#pay"}}}}} {
		if _, err := svc.Update(ctx, "skill:shop", "w", face, nil); !errors.Is(err, widgets.ErrInvalid) {
			t.Fatal("a skill's face runs another skill", err)
		}
	}
	made, err := svc.Define(ctx, "agent", "alone", def(t, `{"title":"Cups","blocks":[{"type":"counter","label":"Cups","value":2,"action":"shop#cup"}]}`))
	if err != nil || made.Face == nil {
		t.Fatalf("blocks alone got no face: %+v %v", made, err)
	}
}

func TestStoredWidgetsWithoutAFaceStay(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	ctx := t.Context()
	const old = `INSERT INTO widgets (id, owner, title, icon, accent, blocks, size, tone, position, created_at, updated_at) VALUES (?, 'agent', 'Old', 'cart', 'ok', ?, 'm', 'tint', 0, 1, 1)`
	for id, blocks := range map[string]string{
		"flat":  `[{"kind":"stat","value":"12","values":[1,2]}]`,
		"typed": `[{"type":"stat","value":"12"},{"type":"hologram","fallback":"Words"},{"type":"hologram"},{"type":"text","text":"Hi"}]`,
	} {
		if _, err := e.Store.DB.ExecContext(ctx, old, id, blocks); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string][]string{"flat": {"stat", "chart"}, "typed": {"stat", "text", "text"}}
	list, err := svc.List(ctx, "")
	if err != nil || len(list) != 2 {
		t.Fatal(err, list)
	}
	for _, w := range list {
		v := widgets.View(w)
		var got []string
		for _, b := range v.Blocks {
			got = append(got, b.Type())
		}
		if v.Face != nil || !slices.Equal(got, want[w.ID]) {
			t.Errorf("%s: %v", w.ID, got)
		}
		if _, has := asMap(t, v)["face"]; has {
			t.Errorf("%s got a face", w.ID)
		}
	}
}

func TestFaceOnHome(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	svc.SetAssets(func(_ context.Context, id string) bool { return id == sha })
	svc.SetGlass(func(_ context.Context, id string) (widgetdef.PhotoTones, bool) {
		return widgetdef.PhotoTones{Light: "#ffffff", Dark: "#000000", Average: "#808080"}, id == sha
	})
	svc.SetHealth(func(_ context.Context, refs []string) map[string]bool {
		return map[string]bool{"shop#cup": slices.Contains(refs, "shop#cup"), "shop#sync": slices.Contains(refs, "shop#sync")}
	})
	hs := home.New(e.Store, store.NopLogger())
	hs.Add(svc.Home())
	ctx := t.Context()
	if _, err := svc.Define(ctx, "skill:shop", "photo", def(t, `{"title":"Beach","face":{"picture":{"kind":"photo","src":"asset:`+sha+`","alt":"Beach"},"buttons":[{"label":"Sync","action":"shop#sync"}]},"blocks":[]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Define(ctx, "skill:shop", "cup", def(t, `{"title":"Cups","blocks":[{"type":"counter","label":"Cups","value":2,"action":"shop#cup"}]}`)); err != nil {
		t.Fatal(err)
	}
	ws, err := hs.Widgets(ctx)
	if err != nil || len(ws.Items) != 2 {
		t.Fatalf("%+v %v", ws, err)
	}
	for _, w := range ws.Items {
		if w.Definition == nil || w.Definition.Face == nil || len(w.Failing) != 1 {
			t.Errorf("%+v", w)
		}
	}
	at := slices.IndexFunc(ws.Items, func(w home.HomeWidget) bool { return w.Title == "Beach" })
	if p := ws.Items[at].Definition.Face.Picture; p.Blur != "/media/"+sha+"/blur" || p.Average != "#808080" {
		t.Errorf("%+v", p)
	}
	other := strings.Repeat("f", 64)
	for _, js := range []string{
		`{"title":"x","face":{"picture":{"kind":"photo","src":"asset:` + other + `","alt":"x"}}}`,
		`{"title":"x","face":{"m":{"rows":[{"title":"x","image":"asset:` + other + `"}]}}}`,
		`{"title":"x","face":{},"blocks":[{"type":"scroll","items":[{"id":"a","title":"x","image":"asset:` + other + `"}]}]}`,
	} {
		if _, err := svc.Define(ctx, "agent", "missing", def(t, js)); err == nil || !strings.Contains(err.Error(), "not stored") {
			t.Errorf("%s: %v", js, err)
		}
	}
}

func TestTwoSavesInOneSecondAreTwoVersions(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	ctx := t.Context()
	seen, err := svc.Define(ctx, "agent", "w", def(t, secretDef))
	if err != nil {
		t.Fatal(err)
	}
	const other = `[{"type":"reveal","label":"Door code","button":"Show","secret":{"text":"9001"}}]`
	if _, err := svc.Update(ctx, "agent", "w", nil, blocks(t, other)); err != nil {
		t.Fatal(err)
	}
	if s, err := svc.Reveal(ctx, "w", 0, seen.UpdatedAt, ""); !errors.Is(err, widgets.ErrChanged) {
		t.Fatalf("a tap on the card number opened %+v %v", s, err)
	}
	again, err := svc.Define(ctx, "agent", "w", def(t, secretDef))
	if err != nil || again.UpdatedAt <= seen.UpdatedAt+1 {
		t.Fatalf("%d %v", again.UpdatedAt, err)
	}
}

func TestGlassIsTriedAgainAfterACancelledRequest(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	ctx, cancel := context.WithCancel(t.Context())
	svc.SetGlass(func(ctx context.Context, _ string) (widgetdef.PhotoTones, bool) {
		cancel()
		return widgetdef.PhotoTones{Light: "#ffffff", Dark: "#000000", Average: "#808080"}, ctx.Err() == nil
	})
	if _, err := svc.Define(t.Context(), "agent", "photo", def(t, `{"title":"Beach","face":{"picture":{"kind":"photo","src":"asset:`+sha+`","alt":"Beach"}}}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Home().Widgets(ctx); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	ws, err := svc.Home().Widgets(t.Context())
	if err != nil || len(ws) != 1 || ws[0].Definition.Face.Picture.Blur == "" {
		t.Fatalf("the photo stays without glass: %+v %v", ws, err)
	}
}
