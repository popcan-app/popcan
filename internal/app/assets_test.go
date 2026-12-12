package app

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

func TestMediaServedAndSwept(t *testing.T) {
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
	sw, err := a.Agents.Assets.Sweep(ctx)
	if err != nil || sw.Kept != 1 {
		t.Fatalf("the widget's asset is in use: %+v %v", sw, err)
	}
}
