package assets_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"testing"

	"github.com/popcan-app/popcan/internal/assets"
)

func halves(w, h int, left, right color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			if x < w/2 {
				img.Set(x, y, left)
			} else {
				img.Set(x, y, right)
			}
		}
	}
	return img
}

func TestFrost(t *testing.T) {
	g, err := assets.Frost(pngBytes(t, halves(800, 400, color.White, color.Black)))
	if err != nil {
		t.Fatal(err)
	}
	if g.Light != "#ffffff" || g.Dark != "#000000" || g.Average != "#808080" {
		t.Fatalf("%s %s %s", g.Light, g.Dark, g.Average)
	}
	img, err := jpeg.Decode(bytes.NewReader(g.JPEG))
	if err != nil || img.Bounds().Dx() != assets.GlassSide || img.Bounds().Dy() != assets.GlassSide/2 || len(g.JPEG) > 8<<10 {
		t.Fatalf("%v %v %d", err, img.Bounds(), len(g.JPEG))
	}
	if r, _, _, _ := img.At(assets.GlassSide/2, 10).RGBA(); r>>8 < 60 || r>>8 > 200 {
		t.Fatalf("the edge is still sharp: %d", r>>8)
	}
	tall, err := assets.Frost(pngBytes(t, pic(1, 1000, color.White)))
	if err != nil || tall.Light != "#ffffff" {
		t.Fatal(err)
	}
	clear, err := assets.Frost(pngBytes(t, pic(40, 40, color.NRGBA{200, 10, 10, 10})))
	if err != nil || clear.Light != "#ffffff" || clear.Dark != "#000000" {
		t.Fatalf("a see-through photo was measured: %+v %v", clear, err)
	}
	for _, bad := range [][]byte{nil, []byte("<svg/>"), make([]byte, assets.MaxBytes+1)} {
		if _, err := assets.Frost(bad); !errors.Is(err, assets.ErrInvalid) && !errors.Is(err, assets.ErrTooLarge) {
			t.Fatal(err)
		}
	}
}

func TestServeBlur(t *testing.T) {
	env, svc, _, _ := setup(t)
	assets.Register(env.API, svc)
	env.Start()
	_, reader, _ := env.Auth.CreateAPIToken(t.Context(), "w", []string{"widgets.read"})
	_, blind, _ := env.Auth.CreateAPIToken(t.Context(), "n", []string{"inbox.read"})
	a, err := svc.Save(t.Context(), "agent:a", pngBytes(t, halves(300, 200, color.White, color.Black)))
	if err != nil {
		t.Fatal(err)
	}
	get := func(id string, token string) *http.Response {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, env.Server.URL+"/media/"+id+"/blur", http.NoBody)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := env.Server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		return res
	}
	res := get(a.ID, reader)
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/jpeg" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("%d %v", res.StatusCode, res.Header)
	}
	if res := get(a.ID, ""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("served to a stranger: %d", res.StatusCode)
	}
	if res := get(a.ID, blind); res.StatusCode != http.StatusForbidden {
		t.Fatalf("served without the scope: %d", res.StatusCode)
	}
	for _, id := range []string{"0123", "..%2f..%2fetc"} {
		if res := get(id, reader); res.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: %d", id, res.StatusCode)
		}
	}
}

func FuzzFrost(f *testing.F) {
	f.Add(pngBytes(f, pic(3, 2, color.White)))
	f.Add(exifJPEG(f, 6, true))
	f.Add([]byte("GIF89a"))
	f.Fuzz(func(t *testing.T, data []byte) {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err == nil && cfg.Width*cfg.Height > 1<<20 {
			t.Skip()
		}
		g, err := assets.Frost(data)
		if err != nil {
			return
		}
		if len(g.JPEG) == 0 || len(g.Light) != 7 || len(g.Dark) != 7 || len(g.Average) != 7 {
			t.Fatalf("%+v", g)
		}
	})
}
