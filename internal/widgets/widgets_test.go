package widgets_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/widgets"
)

func TestService(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	ctx := t.Context()
	def := widgets.Definition{Title: "Points", Icon: "star", Accent: "ok", Blocks: []widgets.Block{{Kind: "stat", Value: "18,450", Unit: "pts"}}}
	w, err := svc.Define(ctx, "skill:greenleaf", "points", def)
	if err != nil || w.Size != "s" || w.Blocks[0].Value != "18,450" {
		t.Fatal(err, w)
	}
	if _, err := svc.Define(ctx, "skill:other", "points", def); !errors.Is(err, widgets.ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, "skill:other", "points", nil); !errors.Is(err, widgets.ErrForbidden) {
		t.Fatal(err)
	}
	if err := svc.Remove(ctx, "skill:other", "points"); !errors.Is(err, widgets.ErrForbidden) {
		t.Fatal(err)
	}
	w, err = svc.Update(ctx, "skill:greenleaf", "points", []widgets.Block{{Kind: "list", Items: []widgets.Item{{ID: "a", Title: "EX-1", Status: "ok"}}}})
	if err != nil || w.Blocks[0].Items[0].Title != "EX-1" {
		t.Fatal(err, w)
	}
	if _, err := svc.SetLayout(ctx, "points", widgets.Layout{Size: "m", Tone: "tint", Position: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Define(ctx, "skill:greenleaf", "points", def); err != nil {
		t.Fatal(err)
	}
	w, _ = svc.Get(ctx, "points")
	if w.Size != "m" || w.Tone != "tint" {
		t.Fatalf("code changed the owner's layout: %+v", w)
	}
	for i := range widgets.MaxPerOwner + 1 {
		_, err = svc.Define(ctx, "skill:many", "w"+strings.Repeat("x", i+1), def)
	}
	if !errors.Is(err, widgets.ErrTooMany) {
		t.Fatal(err)
	}
}

func TestValidation(t *testing.T) {
	cases := []struct {
		name string
		def  widgets.Definition
		ok   bool
	}{
		{"ok", widgets.Definition{Title: "A", Blocks: []widgets.Block{{Kind: "chart", Chart: "bar", Values: []float64{1, 2}}}}, true},
		{"empty title", widgets.Definition{Title: " "}, false},
		{"long title", widgets.Definition{Title: strings.Repeat("a", 81)}, false},
		{"control chars", widgets.Definition{Title: "a\x1b[31m"}, false},
		{"icon", widgets.Definition{Title: "a", Icon: "<script>"}, false},
		{"accent", widgets.Definition{Title: "a", Accent: "red"}, false},
		{"kind", widgets.Definition{Title: "a", Blocks: []widgets.Block{{Kind: "html"}}}, false},
		{"chart", widgets.Definition{Title: "a", Blocks: []widgets.Block{{Kind: "chart", Chart: "pie"}}}, false},
		{"status", widgets.Definition{Title: "a", Blocks: []widgets.Block{{Kind: "list", Items: []widgets.Item{{ID: "a", Title: "b", Status: "red"}}}}}, false},
		{"item id", widgets.Definition{Title: "a", Blocks: []widgets.Block{{Kind: "list", Items: []widgets.Item{{Title: "b"}}}}}, false},
		{"too many blocks", widgets.Definition{Title: "a", Blocks: make([]widgets.Block, 9)}, false},
	}
	for _, c := range cases {
		if err := c.def.Validate(); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	for in, ok := range map[string]bool{"points": true, "a-1": true, "-a": false, "A": false, "a/b": false, "": false} {
		if widgets.ValidID(in) != ok {
			t.Errorf("%q", in)
		}
	}
}

func TestAPI(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, time.Now)
	widgets.Register(e.API, svc)
	e.Start()
	e.Owner()
	if _, err := svc.Define(t.Context(), "agent", "today", widgets.Definition{Title: "Today", Blocks: []widgets.Block{{Kind: "text", Text: "Milk"}}}); err != nil {
		t.Fatal(err)
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/widgets", ""); c != 200 || !strings.Contains(b, `"today"`) {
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

func FuzzParseBlocks(f *testing.F) {
	f.Add(`[{"kind":"stat","value":"1"}]`)
	f.Add(`[{"kind":"list","items":[{"id":"a","title":"b"}]}]`)
	f.Add(`[{"kind":"chart","values":[1e400]}]`)
	f.Fuzz(func(t *testing.T, s string) {
		bs, err := widgets.ParseBlocks([]byte(s))
		if err == nil && len(bs) > widgets.MaxBlocks {
			t.Fatal("too many blocks accepted")
		}
	})
}
