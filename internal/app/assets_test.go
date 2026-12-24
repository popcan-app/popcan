package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

func TestMediaServedAndSwept(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, 4, 4)))
	used, err := a.Agents.Assets.Save(ctx, "agent:builtin", b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Agents.Widgets.Define(ctx, "agent", "promo", widgets.Definition{Title: "Promo", Blocks: widgetdef.Blocks{&widgetdef.Image{Src: used.Ref, Alt: "Promo"}}}); err != nil {
		t.Fatal(err)
	}
	_, tok, err := a.Auth.CreateAPIToken(ctx, "reader", []string{"widgets.read"})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler())
	defer srv.Close()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/media/"+used.ID, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("media: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	res, err = srv.Client().Get(srv.URL + "/media/" + used.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous media: %d", res.StatusCode)
	}
	b.Reset()
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, 5, 5)))
	photo, err := a.Agents.Assets.Save(ctx, "agent:builtin", b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Agents.Widgets.Define(ctx, "agent", "photo", widgets.Definition{Title: "Photo", Face: &widgetdef.Face{Picture: &widgetdef.Picture{Kind: "photo", Src: photo.Ref, Alt: "Photo"}}}); err != nil {
		t.Fatal(err)
	}
	ws, err := a.Surfaces.Home.Widgets(ctx)
	at := slices.IndexFunc(ws.Items, func(w home.HomeWidget) bool { return w.Title == "Photo" })
	if err != nil || at < 0 || ws.Items[at].Definition.Face.Picture.Blur != "/media/"+photo.ID+"/blur" {
		t.Fatalf("no glass over the photo: %v", err)
	}
	sw, err := a.Agents.Assets.Sweep(ctx)
	if err != nil || sw.Kept != 2 {
		t.Fatalf("the widget's asset is in use: %+v %v", sw, err)
	}
}

func TestWidgetMakersHaveNames(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	id, _, err := a.Auth.CreateAPIToken(ctx, "Desktop assistant", []string{"widgets.write"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"agent:builtin": "Built-in agent", "token:" + id: "Desktop assistant", "skill:weather": "weather"}
	n := 0
	for owner := range want {
		n++
		if _, err := a.Agents.Widgets.Define(ctx, owner, fmt.Sprint("w", n), widgets.Definition{Title: "T", Blocks: widgetdef.Blocks{&widgetdef.Divider{}}}); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := a.Agents.Widgets.Home().Widgets(ctx)
	if err != nil || len(ws) != len(want) {
		t.Fatalf("%v %+v", err, ws)
	}
	got := map[string]bool{}
	for _, w := range ws {
		got[w.By] = true
	}
	for owner, name := range want {
		if !got[name] {
			t.Errorf("%s is not shown as %q: %+v", owner, name, ws)
		}
	}
}

func TestAPictureASkillsDatabaseNamesIsInUse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var ids []string
	for side := range 2 {
		var b bytes.Buffer
		_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, 4+side, 4)))
		pic, err := a.Agents.Assets.Save(ctx, "skill:docs", b.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, pic.Ref)
	}
	docs := agentdata.Owner{Kind: "skill", ID: "docs"}
	if _, err := a.Agents.Data.Exec(ctx, docs, "main", "CREATE TABLE docs (id INTEGER PRIMARY KEY, asset TEXT NOT NULL)", nil, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Agents.Data.Exec(ctx, docs, "main", "INSERT INTO docs (asset) VALUES (?)", []any{ids[0]}, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	sw, err := a.Agents.Assets.Sweep(ctx)
	if err != nil || sw.Kept != 1 {
		t.Fatalf("the picture a skill keeps in its database is not in use: %+v %v", sw, err)
	}
}
