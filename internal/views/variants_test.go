package views_test

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/views"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

// declaring gives the page of the tests params, as a skill of protocol 2 declares them, and draws it with its params
// in the title.
type declaring struct {
	*skills.Service
	params scripthost.PageParams
	drawn  []string
}

func (d *declaring) with(sk skills.Skill) skills.Skill {
	for i, f := range sk.Functions {
		if f.View != nil && f.View.Kind == scripthost.ViewPage {
			v := *f.View
			v.Params, v.Name = d.params, "all"
			sk.Functions[i].View = &v
		}
	}
	return sk
}

func (d *declaring) Get(ctx context.Context, slug string) (skills.Skill, error) {
	sk, err := d.Service.Get(ctx, slug)
	return d.with(sk), err
}

func (d *declaring) List(ctx context.Context) ([]skills.Skill, error) {
	list, err := d.Service.List(ctx)
	for i := range list {
		list[i] = d.with(list[i])
	}
	return list, err
}

func (d *declaring) Render(ctx context.Context, slug, name string, params map[string]string, state widgetdef.States) (json.RawMessage, error) {
	raw, err := d.Service.Render(ctx, slug, name, nil, state)
	if err != nil || len(params) == 0 {
		return raw, err
	}
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(params)) {
		parts = append(parts, k+" "+params[k])
	}
	d.drawn = append(d.drawn, strings.Join(parts, ", "))
	var page map[string]any
	_ = json.Unmarshal(raw, &page)
	page["title"] = "Orders for " + strings.Join(parts, ", ")
	return json.Marshal(page)
}

func TestAPageIsDrawnWithTheParamsItIsAskedFor(t *testing.T) {
	e := newEnv(t)
	e.save(t, "shop", files(scripthost.Files{"pages/all.mdx": pageFile}))
	e.approve(t, "shop")
	d := &declaring{Service: e.svc, params: scripthost.PageParams{"mode": {Values: []string{"document", "qr"}}, "id": {Any: true}}}
	v := views.New(views.Deps{Q: e.st.Q, Skills: d, Data: e.data, Widgets: e.widgets, Wallet: e.wallet, Now: func() time.Time { return time.Unix(1_800_000_000, 0) }})
	v.TouchAll()
	v.Flush(t.Context())
	if _, err := v.PageRow(t.Context(), "shop", "page_all", "mode=qr"); err == nil || len(d.drawn) != 0 {
		t.Fatal("a page was drawn with params nobody asked for")
	}
	for _, q := range []string{"mode=qr", "id=7&mode=document", "mode=photo", "other=1", "mode=qr&mode=qr"} {
		if !v.WantPage(t.Context(), "shop", "page_all", q) {
			t.Fatal(q)
		}
	}
	v.Flush(t.Context())
	if !slices.Equal(d.drawn, []string{"id 7, mode document", "mode qr"}) {
		t.Fatalf("%q", d.drawn)
	}
	r, err := v.PageRow(t.Context(), "shop", "page_all", "mode=qr")
	p, perr := pagedef.Parse(r.Tree)
	if err != nil || perr != nil || p.Title != "Orders for mode qr" {
		t.Fatalf("%v %v %+v", err, perr, p)
	}
	if plain, err := v.PageRow(t.Context(), "shop", "page_all", ""); err != nil || !strings.Contains(plain.Tree, `"All orders"`) {
		t.Fatalf("%v %s", err, plain.Tree)
	}
	if _, err := v.Page(t.Context(), views.TableRequest{Skill: "shop", View: "page_all", Item: "all", Params: "mode=qr"}); err != nil {
		t.Fatalf("the table of a page with params: %v", err)
	}
	list, err := v.List(t.Context(), "shop")
	if err != nil || len(list) != 1 || len(list[0].Sizes) != 0 {
		t.Fatalf("%v %+v", err, list)
	}
	for _, c := range [][2]string{{"mode=qr", ""}, {"", "broken"}} {
		size, want := c[0], c[1]
		if err := e.st.Q.PutFailedView(t.Context(), db.PutFailedViewParams{Skill: "shop", Name: "page_all", Size: size, Kind: "page", Error: "broken", ErrorAt: 1}); err != nil {
			t.Fatal(err)
		}
		if list, err := v.List(t.Context(), "shop"); err != nil || list[0].Error != want {
			t.Fatalf("after %q failed the page says %q", size, list[0].Error)
		}
	}
	for _, size := range []string{"", "mode=qr"} {
		if err := e.st.Q.PutFailedView(t.Context(), db.PutFailedViewParams{Skill: "shop", Name: "page_all", Size: size, Kind: "page"}); err != nil {
			t.Fatal(err)
		}
	}
	d.drawn = nil
	e.exec(t, "shop", addOrder, "0a", "Baker", 1.5, 1)
	v.Touch("shop")
	v.Flush(t.Context())
	if len(d.drawn) != 2 {
		t.Fatalf("new data drew %q", d.drawn)
	}
	d.params = scripthost.PageParams{"mode": {Values: []string{"document"}}, "id": {Any: true}}
	v.TouchAll()
	v.Flush(t.Context())
	if _, err := v.PageRow(t.Context(), "shop", "page_all", "mode=qr"); err == nil {
		t.Fatal("a page kept params it no longer takes")
	}
	if _, err := v.PageRow(t.Context(), "shop", "page_all", "id=7&mode=document"); err != nil {
		t.Fatal(err)
	}
}

func TestAPageKeepsTheSetsOfParamsLastOpened(t *testing.T) {
	e := newEnv(t)
	e.save(t, "shop", files(scripthost.Files{"pages/all.mdx": pageFile}))
	e.approve(t, "shop")
	d := &declaring{Service: e.svc, params: scripthost.PageParams{"id": {Any: true}}}
	now := time.Unix(1_800_000_000, 0)
	v := views.New(views.Deps{Q: e.st.Q, Skills: d, Data: e.data, Widgets: e.widgets, Wallet: e.wallet, Now: func() time.Time { return now }})
	v.TouchAll()
	v.Flush(t.Context())
	kept := func() []string {
		t.Helper()
		var out []string
		for i := range 26 {
			q := "id=" + string(rune('a'+i))
			if _, err := v.PageRow(t.Context(), "shop", "page_all", q); err == nil {
				out = append(out, q)
			}
		}
		return out
	}
	for i := range views.MaxVariants {
		if !v.WantPage(t.Context(), "shop", "page_all", "id="+string(rune('a'+i))) {
			t.Fatal(i)
		}
	}
	if v.WantPage(t.Context(), "shop", "page_all", "id=z") {
		t.Fatal("a reader asked for more new sets of params in an hour than a page is kept drawn with")
	}
	v.Flush(t.Context())
	if len(d.drawn) != views.MaxVariants || len(kept()) != views.MaxVariants {
		t.Fatalf("%q %q", d.drawn, kept())
	}
	now = now.Add(time.Hour)
	v.SeenPageWith(t.Context(), "shop", "page_all", "id=a")
	now = now.Add(time.Minute)
	if !v.WantPage(t.Context(), "shop", "page_all", "id=z") {
		t.Fatal("a full page refused a new set of params for good")
	}
	v.Flush(t.Context())
	got := kept()
	if len(got) != views.MaxVariants || !slices.Contains(got, "id=a") || !slices.Contains(got, "id=z") {
		t.Fatalf("the set opened last or the one seen lately went: %q", got)
	}
	d.drawn = nil
	e.exec(t, "shop", addOrder, "0a", "Baker", 1.5, 1)
	v.Touch("shop")
	v.Flush(t.Context())
	if len(d.drawn) != views.MaxVariants {
		t.Fatalf("new data drew %d sets", len(d.drawn))
	}
	now = now.Add(views.VariantIdle + time.Minute)
	v.TouchAll()
	v.Flush(t.Context())
	if got := kept(); len(got) != 0 {
		t.Fatalf("sets nobody opened for a week are still drawn: %q", got)
	}
	if _, err := v.PageRow(t.Context(), "shop", "page_all", ""); err != nil {
		t.Fatal(err)
	}
}

func TestAWidgetTapWhoseFunctionNeedsWordsIsReported(t *testing.T) {
	e := newEnv(t)
	index := `import { fn, s } from "popcan"
export const meta = { name: "Shop", description: "d" }
export const sync = fn({ why: "Sync", needs: ["db"], params: s.object({ note: s.string(), id: s.optional(s.string()) }) }, () => 1)
`
	e.save(t, "shop", scripthost.Files{"index.ts": index, "db.ts": dbFile, "widgets.tsx": widgetFile})
	e.approve(t, "shop")
	e.flush(t)
	e.exec(t, "shop", addOrder, "0a", "Baker", 1.5, 1)
	e.flush(t)
	list, err := e.views.List(t.Context(), "shop")
	if err != nil || len(list) != 1 {
		t.Fatal(err, list)
	}
	if a := list[0].Advice; len(a) != 1 || a[0].Function != "sync" || !slices.Equal(a[0].Needs, []string{"note"}) {
		t.Fatalf("%+v", a)
	}
}
