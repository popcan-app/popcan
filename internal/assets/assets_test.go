package assets_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/assets"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func pic(w, h int, c color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	return img
}

func pngBytes(t testing.TB, img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func setup(t *testing.T) (*apitest.Env, *assets.Service, *clock, string) {
	e := apitest.New(t)
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	dir := filepath.Join(t.TempDir(), "assets")
	svc, err := assets.New(dir, e.Store.Q, c.now)
	if err != nil {
		t.Fatal(err)
	}
	return e, svc, c, dir
}

func TestSave(t *testing.T) {
	_, svc, _, dir := setup(t)
	ctx := t.Context()
	red := pngBytes(t, pic(3, 2, color.RGBA{255, 0, 0, 255}))
	var jb bytes.Buffer
	_ = jpeg.Encode(&jb, pic(8, 8, color.RGBA{0, 0, 255, 255}), nil)
	var gb bytes.Buffer
	_ = gif.Encode(&gb, pic(4, 4, color.RGBA{0, 255, 0, 255}), nil)
	polyglot := append(bytes.Clone(red), []byte("<html><script>alert(1)</script>")...)

	cases := []struct {
		name string
		data []byte
		mime string
		w, h int
		err  error
	}{
		{"png", red, "image/png", 3, 2, nil},
		{"jpeg", jb.Bytes(), "image/jpeg", 8, 8, nil},
		{"gif becomes png", gb.Bytes(), "image/png", 4, 4, nil},
		{"trailing html is dropped", polyglot, "image/png", 3, 2, nil},
		{"empty", nil, "", 0, 0, assets.ErrInvalid},
		{"html", []byte("<html><body>hi</body></html>"), "", 0, 0, assets.ErrInvalid},
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), "", 0, 0, assets.ErrInvalid},
		{"truncated png", red[:len(red)/2], "", 0, 0, assets.ErrInvalid},
		{"too wide", pngBytes(t, image.NewGray(image.Rect(0, 0, assets.MaxSide+1, 1))), "", 0, 0, assets.ErrTooLarge},
		{"too many bytes", make([]byte, assets.MaxBytes+1), "", 0, 0, assets.ErrTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, err := svc.Save(ctx, "agent:a", tc.data)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err %v, want %v", err, tc.err)
			}
			if err != nil {
				return
			}
			if a.MIME != tc.mime || a.Width != tc.w || a.Height != tc.h || a.Ref != "asset:"+a.ID || !assets.ValidID(a.ID) {
				t.Fatalf("%+v", a)
			}
			stored, err := os.ReadFile(filepath.Join(dir, a.ID))
			if err != nil || int64(len(stored)) != a.Size || bytes.Contains(stored, []byte("<html")) {
				t.Fatalf("stored %d bytes, %v", len(stored), err)
			}
		})
	}
	a1, _ := svc.Save(ctx, "agent:a", red)
	a2, err := svc.Save(ctx, "skill:other", red)
	if err != nil || a1.ID != a2.ID {
		t.Fatalf("same image, two ids: %v", err)
	}
}

func TestRefs(t *testing.T) {
	id := strings.Repeat("ab", 32)
	if got, ok := assets.ParseRef("asset:" + id); !ok || got != id {
		t.Fatal("ref")
	}
	for _, bad := range []string{id, "asset:" + id[:63], "asset:" + strings.ToUpper(id), "asset:../" + id[3:], "asset:" + id + "0"} {
		if _, ok := assets.ParseRef(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	text := `{"image":"asset:` + id + `","logo":"asset:` + id + `","x":"asset:short"}`
	if refs := assets.Refs(text); len(refs) != 1 || refs[0] != id {
		t.Fatalf("refs %v", refs)
	}
}

func TestOwnerCap(t *testing.T) {
	_, svc, _, _ := setup(t)
	ctx := t.Context()
	for i := range assets.MaxPerOwner {
		if _, err := svc.Save(ctx, "agent:a", pngBytes(t, pic(1, 1, color.RGBA{uint8(i), uint8(i >> 8), 7, 255}))); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := svc.Save(ctx, "agent:a", pngBytes(t, pic(2, 1, color.White))); !errors.Is(err, assets.ErrTooMany) {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, "agent:b", pngBytes(t, pic(2, 1, color.White))); err != nil {
		t.Fatal(err)
	}
}

func TestOwnerCapReclaimsOldUnusedImages(t *testing.T) {
	_, svc, c, _ := setup(t)
	ctx := t.Context()
	var first []assets.Asset
	for i := range assets.MaxPerOwner {
		a, err := svc.Save(ctx, "agent:a", pngBytes(t, pic(1, 1, color.RGBA{uint8(i), uint8(i >> 8), 7, 255})))
		if err != nil {
			t.Fatal(i, err)
		}
		first = append(first, a)
	}
	svc.Used(func(context.Context) ([]string, error) { return []string{first[0].ID}, nil })
	if _, err := svc.Save(ctx, "agent:a", pngBytes(t, pic(2, 1, color.White))); !errors.Is(err, assets.ErrTooMany) {
		t.Fatalf("an image saved today must stay: %v", err)
	}
	c.t = c.t.Add(assets.ReclaimAfter + time.Minute)
	if _, err := svc.Save(ctx, "agent:a", pngBytes(t, pic(2, 1, color.White))); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, first[0].ID); err != nil {
		t.Fatal("a referenced image was reclaimed")
	}
	gone := 0
	for _, a := range first[1:] {
		if _, err := svc.Get(ctx, a.ID); errors.Is(err, assets.ErrNotFound) {
			gone++
		}
	}
	if gone != 1 {
		t.Fatalf("reclaimed %d images, want 1", gone)
	}
}

func TestSweep(t *testing.T) {
	_, svc, c, dir := setup(t)
	ctx := t.Context()
	kept, _ := svc.Save(ctx, "agent:a", pngBytes(t, pic(1, 1, color.White)))
	dropped, _ := svc.Save(ctx, "agent:a", pngBytes(t, pic(1, 1, color.Black)))
	young, _ := svc.Save(ctx, "agent:a", pngBytes(t, pic(2, 2, color.Black)))
	gone, _ := svc.Save(ctx, "agent:a", pngBytes(t, pic(3, 3, color.Black)))
	_ = os.Remove(filepath.Join(dir, gone.ID))
	stray := filepath.Join(dir, strings.Repeat("0", 64))
	_ = os.WriteFile(stray, []byte("x"), 0o600)
	_ = os.Chtimes(stray, c.t.Add(-2*time.Hour), c.t.Add(-2*time.Hour))

	fail := true
	svc.Used(func(context.Context) ([]string, error) {
		if fail {
			return nil, errors.New("source down")
		}
		return assets.Refs(`{"src":"asset:` + kept.ID + `"}`), nil
	})
	c.t = c.t.Add(assets.KeepUnused + time.Hour)
	if _, err := svc.Sweep(ctx); err == nil {
		t.Fatal("a failing source must stop the sweep")
	}
	if _, err := svc.Get(ctx, dropped.ID); err != nil {
		t.Fatal("removed while a source failed")
	}
	fail = false
	_, _ = svc.Save(ctx, "agent:a", pngBytes(t, pic(2, 2, color.Black)))
	res, err := svc.Sweep(ctx)
	if err != nil || res.Kept != 1 || res.Removed != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	for id, want := range map[string]error{kept.ID: nil, young.ID: nil, dropped.ID: assets.ErrNotFound, gone.ID: assets.ErrNotFound} {
		if _, err := svc.Get(ctx, id); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", id[:6], err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, dropped.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Error("file of a dropped asset stays")
	}
	if _, err := os.Stat(stray); !errors.Is(err, os.ErrNotExist) {
		t.Error("stray file stays")
	}
	c.t = c.t.Add(assets.KeepUnused - time.Hour)
	if _, err := svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, kept.ID); err != nil {
		t.Fatal("a referenced asset was dropped")
	}
}

func TestServe(t *testing.T) {
	e, svc, _, _ := setup(t)
	assets.Register(e.API, svc)
	e.Start()
	owner := e.Owner()
	a, err := svc.Save(t.Context(), "agent:a", pngBytes(t, pic(2, 2, color.White)))
	if err != nil {
		t.Fatal(err)
	}
	_, reader, _ := e.Auth.CreateAPIToken(t.Context(), "w", []string{"widgets.read"})
	_, other, _ := e.Auth.CreateAPIToken(t.Context(), "d", []string{"devices.read"})
	get := func(path string, auth func(*http.Request)) *http.Response {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.Server.URL+path, nil)
		if auth != nil {
			auth(req)
		}
		res, err := e.Server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res
	}
	bearer := func(tok string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
	}
	cookie := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "popcan_session", Value: owner}) }
	cases := []struct {
		name string
		path string
		auth func(*http.Request)
		code int
	}{
		{"no credentials", "/media/" + a.ID, nil, http.StatusUnauthorized},
		{"wrong scope", "/media/" + a.ID, bearer(other), http.StatusForbidden},
		{"token", "/media/" + a.ID, bearer(reader), http.StatusOK},
		{"owner cookie", "/media/" + a.ID, cookie, http.StatusOK},
		{"unknown", "/media/" + strings.Repeat("0", 64), bearer(reader), http.StatusNotFound},
		{"not an id", "/media/..%2Fpopcan.db", bearer(reader), http.StatusNotFound},
	}
	for _, tc := range cases {
		res := get(tc.path, tc.auth)
		if res.StatusCode != tc.code {
			t.Errorf("%s: %d, want %d", tc.name, res.StatusCode, tc.code)
		}
		if res.StatusCode == http.StatusOK {
			h := res.Header
			if h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(h.Get("Content-Security-Policy"), "default-src 'none'") || !strings.Contains(h.Get("Cache-Control"), "immutable") {
				t.Errorf("%s: headers %v", tc.name, h)
			}
		}
	}
}

func TestUpgradeInPlace(t *testing.T) {
	e, svc, _, _ := setup(t)
	assets.Register(e.API, svc)
	e.Start()
	ctx := t.Context()
	_, reader, _ := e.Auth.CreateAPIToken(ctx, "w", []string{"widgets.read"})
	crop, err := svc.Save(ctx, "agent:a", pngBytes(t, pic(4, 3, color.RGBA{200, 10, 10, 255})))
	if err != nil {
		t.Fatal(err)
	}
	head := func() http.Header {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, e.Server.URL+"/media/"+crop.ID, nil)
		req.Header.Set("Authorization", "Bearer "+reader)
		res, err := e.Server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.Header
	}
	if _, err := svc.Upgrade(ctx, crop.ID, pngBytes(t, pic(8, 6, color.White))); !errors.Is(err, assets.ErrNotFound) {
		t.Fatalf("an asset nobody looked up was replaced: %v", err)
	}
	if a, err := svc.MarkPending(ctx, crop.ID, 1); err != nil || a.Upgrade != assets.UpgradePending {
		t.Fatalf("%+v %v", a, err)
	}
	if h := head(); h.Get("Cache-Control") != "private, no-cache" || h.Get("ETag") != `"`+crop.ID+`"` {
		t.Fatalf("pending headers %v", h)
	}
	var told []string
	svc.OnUpgrade(func(id string) { told = append(told, id) })
	var jb bytes.Buffer
	_ = jpeg.Encode(&jb, pic(8, 6, color.RGBA{200, 10, 10, 255}), nil)
	up, err := svc.Upgrade(ctx, crop.ID, jb.Bytes())
	if !slices.Equal(told, []string{crop.ID}) {
		t.Fatalf("upgrade hooks told %v", told)
	}
	if err != nil || up.ID != crop.ID || up.Width != 8 || up.MIME != "image/jpeg" || up.UpgradedFrom == nil || *up.UpgradedFrom != (assets.Size{Width: 4, Height: 3}) {
		t.Fatalf("%+v %v", up, err)
	}
	got, b, err := svc.Read(ctx, crop.ID)
	if err != nil || got.Upgrade != assets.UpgradeDone || got.Size != int64(len(b)) {
		t.Fatalf("%+v %v", got, err)
	}
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || format != "jpeg" || cfg.Width != 8 {
		t.Fatalf("stored %s %v", format, err)
	}
	if h := head(); !strings.Contains(h.Get("Cache-Control"), "immutable") || h.Get("ETag") != `"`+crop.ID+`-u"` || h.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("upgraded headers %v", h)
	}
	if again, err := svc.Save(ctx, "agent:a", pngBytes(t, pic(4, 3, color.RGBA{200, 10, 10, 255}))); err != nil || again.ID != crop.ID || again.Width != 8 {
		t.Fatalf("saving the crop again: %+v %v", again, err)
	}
	if err := svc.Settle(ctx, crop.ID); err != nil {
		t.Fatal(err)
	}
	if a, _ := svc.Get(ctx, crop.ID); a.Upgrade != assets.UpgradeDone {
		t.Fatalf("settling changed an upgraded asset: %+v", a)
	}
	other, _ := svc.Save(ctx, "agent:a", pngBytes(t, pic(5, 5, color.RGBA{0, 0, 200, 255})))
	_, _ = svc.MarkPending(ctx, other.ID, 1)
	if err := svc.SettleAll(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := svc.Get(ctx, other.ID); a.Upgrade != assets.UpgradeKept || a.UpgradedFrom != nil {
		t.Fatalf("%+v", a)
	}
}

func exifJPEG(t testing.TB, orientation uint16, bigEndian bool) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			c := color.RGBA{0, 0, 255, 255}
			if x < 20 {
				c = color.RGBA{255, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, byte(orientation), 0, 0, 0, 0, 0, 0, 0}
	if bigEndian {
		tiff = []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, byte(orientation), 0, 0, 0, 0, 0, 0}
	}
	seg := append([]byte("Exif\x00\x00"), tiff...)
	app1 := append([]byte{0xff, 0xe1, byte((len(seg) + 2) >> 8), byte(len(seg) + 2)}, seg...)
	raw := jb.Bytes()
	return append(append(append([]byte{}, raw[:2]...), app1...), raw[2:]...)
}

func TestNormalizeOrientation(t *testing.T) {
	isRed := func(c color.Color) bool { r, _, b, _ := c.RGBA(); return r > 0xc000 && b < 0x4000 }
	cases := []struct {
		o      uint16
		big    bool
		w, h   int
		redAt  image.Point
		blueAt image.Point
	}{
		{1, false, 40, 20, image.Pt(5, 10), image.Pt(35, 10)},
		{3, false, 40, 20, image.Pt(35, 10), image.Pt(5, 10)},
		{6, false, 20, 40, image.Pt(10, 5), image.Pt(10, 35)},
		{6, true, 20, 40, image.Pt(10, 5), image.Pt(10, 35)},
		{8, false, 20, 40, image.Pt(10, 35), image.Pt(10, 5)},
		{2, true, 40, 20, image.Pt(35, 10), image.Pt(5, 10)},
	}
	for _, tc := range cases {
		out, mime, cfg, err := assets.Normalize(exifJPEG(t, tc.o, tc.big))
		if err != nil || mime != "image/jpeg" || cfg.Width != tc.w || cfg.Height != tc.h {
			t.Fatalf("orientation %d: %s %dx%d %v", tc.o, mime, cfg.Width, cfg.Height, err)
		}
		img, err := jpeg.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() != tc.w || !isRed(img.At(tc.redAt.X, tc.redAt.Y)) || isRed(img.At(tc.blueAt.X, tc.blueAt.Y)) {
			t.Fatalf("orientation %d not applied", tc.o)
		}
		if bytes.Contains(out, []byte("Exif")) {
			t.Fatalf("orientation %d: EXIF kept", tc.o)
		}
	}
}

func TestReset(t *testing.T) {
	_, svc, _, dir := setup(t)
	ctx := t.Context()
	a, err := svc.Save(ctx, "agent:a", pngBytes(t, pic(2, 2, color.White)))
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, ".tmp-1"), []byte("x"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("x"), 0o600)
	if err := svc.Reset(); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "keep.txt" {
		t.Fatalf("left %v", entries)
	}
	if _, _, err := svc.Read(ctx, a.ID); !errors.Is(err, assets.ErrNotFound) {
		t.Fatalf("read after reset: %v", err)
	}
}

func FuzzNormalize(f *testing.F) {
	f.Add(exifJPEG(f, 6, false))
	f.Add(pngBytes(f, pic(2, 2, color.White)))
	f.Add([]byte("GIF89a"))
	f.Add([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "))
	f.Fuzz(func(t *testing.T, data []byte) {
		if sw, err := assets.Colors(data); err == nil && len(sw) > 4 {
			t.Fatalf("%d swatches", len(sw))
		}
		out, mime, cfg, err := assets.Normalize(data)
		if err != nil {
			return
		}
		if (mime != "image/png" && mime != "image/jpeg") || len(out) > assets.MaxBytes || cfg.Width > assets.MaxSide || cfg.Height > assets.MaxSide {
			t.Fatalf("normalized to %s %dx%d", mime, cfg.Width, cfg.Height)
		}
	})
}
