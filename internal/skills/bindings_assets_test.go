package skills

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/barcode"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store"
)

func codePNG(t *testing.T, format barcode.Format, text string) string {
	t.Helper()
	code, err := barcode.Encode(format, text, barcode.Options{})
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewGray(image.Rect(0, 0, 400, 300))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	x := 40
	for i, w := range code.Bars {
		if i%2 == 0 {
			draw.Draw(img, image.Rect(x, 40, x+w*2, 200), image.Black, image.Point{}, draw.Src)
		}
		x += w * 2
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestImageCodes(t *testing.T) {
	data := codePNG(t, barcode.EAN13, "4006381333931")
	codes := imageModule(nil)["codes"]
	if codes.Need != "image" {
		t.Fatal(codes.Need)
	}
	for _, arg := range []any{data, map[string]any{"format": "png", "data": data}} {
		out, err := codes.Call(t.Context(), []any{arg})
		if err != nil {
			t.Fatal(err)
		}
		found := out.([]barcode.Found)
		if len(found) != 1 || found[0].Format != barcode.EAN13 || found[0].Text != "4006381333931" {
			t.Fatal(found)
		}
	}
	for _, bad := range []any{42, map[string]any{"data": 1}, "%%%", base64.StdEncoding.EncodeToString([]byte("text"))} {
		if _, err := codes.Call(t.Context(), []any{bad}); !errors.Is(err, scripthost.ErrScript) {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

func TestAssetsModule(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc, err := assets.New(filepath.Join(t.TempDir(), "assets"), st.Q, func() time.Time { return time.Unix(10, 0) })
	if err != nil {
		t.Fatal(err)
	}
	data := codePNG(t, barcode.Code128, "PROMO-1")
	save := assetsModule(svc, nil, "skill:greenleaf", nil)["save"]
	if save.Need != "widgets" {
		t.Fatal(save.Need)
	}
	ref, err := save.Call(t.Context(), []any{map[string]any{"data": data}})
	if err != nil {
		t.Fatal(err)
	}
	id, ok := assets.ParseRef(ref.(string))
	if !ok {
		t.Fatal(ref)
	}
	if _, err := svc.Get(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	fake, err := testAssetsModule()["save"].Call(t.Context(), []any{data})
	if err != nil || fake != ref {
		t.Fatalf("test module gives %v, want %v (%v)", fake, ref, err)
	}
	if _, err := save.Call(t.Context(), []any{base64.StdEncoding.EncodeToString([]byte("<svg/>"))}); err == nil || !strings.Contains(err.Error(), "not a supported image") {
		t.Fatal(err)
	}
	if _, err := assetsModule(nil, nil, "skill:x", nil)["save"].Call(t.Context(), []any{data}); !errors.Is(err, scripthost.ErrScript) {
		t.Fatal(err)
	}
}
