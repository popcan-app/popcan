package toolbox_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/barcode"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func qrPNG(t *testing.T, text string, ec string) []byte {
	t.Helper()
	code, err := barcode.Encode(barcode.QR, text, barcode.Options{ECLevel: ec})
	if err != nil {
		t.Fatal(err)
	}
	const scale, quiet = 4, 16
	side := len(code.Modules)*scale + 2*quiet
	img := image.NewGray(image.Rect(0, 0, side, side))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for y, row := range code.Modules {
		for x := range len(row) {
			if row[x] == '1' {
				draw.Draw(img, image.Rect(quiet+x*scale, quiet+y*scale, quiet+(x+1)*scale, quiet+(y+1)*scale), image.Black, image.Point{}, draw.Src)
			}
		}
	}
	var b bytes.Buffer
	_ = (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&b, img)
	return b.Bytes()
}

type assetEnv struct {
	box *toolbox.Box
	svc *assets.Service
	srv *httptest.Server
}

func assetSetup(t *testing.T, body []byte) assetEnv {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc, err := assets.New(filepath.Join(t.TempDir(), "assets"), st.Q, func() time.Time { return time.Unix(1000, 0) })
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/page" {
			_, _ = w.Write([]byte("<html>not an image</html>"))
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	client := fetch.New(func(context.Context) fetch.Policy { return fetch.Policy{Allow: []string{"*"}, AllowPrivate: true} })
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Assets: svc, Fetch: client})
	if err != nil {
		t.Fatal(err)
	}
	return assetEnv{box: box, svc: svc, srv: srv}
}

func TestAssetsSave(t *testing.T) {
	t.Parallel()
	img := qrPNG(t, "https://example.com/offer", "Q")
	e := assetSetup(t, img)
	b64 := base64.StdEncoding.EncodeToString(img)
	writer := toolbox.Caller{Kind: "token", ID: "w", Can: scopes("widgets.write")}
	all := toolbox.Caller{Kind: "token", ID: "a", Can: scopes("widgets.write", "devices.read", "net.fetch")}
	cases := []struct {
		name string
		c    toolbox.Caller
		args string
		err  error
		w, h int
	}{
		{"data", writer, `{"data":"` + b64 + `"}`, nil, 0, 0},
		{"screenshot cropped", all, `{"screen":true,"crop":[2,4,10,20]}`, nil, 10, 20},
		{"url", all, `{"url":"` + e.srv.URL + `/qr.png"}`, nil, 0, 0},
		{"device of an older client", all, `{"device":"pixel-1","crop":[2,4,10,20]}`, nil, 10, 20},
		{"device of an older client needs devices.read", writer, `{"device":"pixel-1"}`, toolbox.ErrDenied, 0, 0},
		{"device and another source", all, `{"device":"pixel-1","data":"` + b64 + `"}`, toolbox.ErrArgs, 0, 0},
		{"empty device is no source", all, `{"device":""}`, toolbox.ErrArgs, 0, 0},
		{"screenshot needs devices.read", writer, `{"screen":true}`, toolbox.ErrDenied, 0, 0},
		{"url needs net.fetch", writer, `{"url":"` + e.srv.URL + `/qr.png"}`, toolbox.ErrDenied, 0, 0},
		{"html is no image", all, `{"url":"` + e.srv.URL + `/page"}`, assets.ErrInvalid, 0, 0},
		{"two sources", all, `{"data":"` + b64 + `","screen":true}`, toolbox.ErrArgs, 0, 0},
		{"no source", all, `{}`, toolbox.ErrArgs, 0, 0},
		{"short crop", all, `{"screen":true,"crop":[1,2]}`, toolbox.ErrArgs, 0, 0},
		{"not base64", writer, `{"data":"%%%"}`, toolbox.ErrArgs, 0, 0},
		{"base64 text", writer, `{"data":"` + base64.StdEncoding.EncodeToString([]byte("<svg/>")) + `"}`, assets.ErrInvalid, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := e.box.Call(t.Context(), tc.c, "assets_save", json.RawMessage(tc.args))
			if !errors.Is(err, tc.err) {
				t.Fatalf("err %v, want %v", err, tc.err)
			}
			if err != nil {
				if msg := toolbox.Message(err); msg == "the tool failed" {
					t.Fatalf("error hidden from the agent: %v", err)
				}
				return
			}
			var a assets.Asset
			if err := json.Unmarshal([]byte(res.Text), &a); err != nil || !strings.HasPrefix(a.Ref, "asset:") || a.MIME != "image/png" {
				t.Fatalf("%s %v", res.Text, err)
			}
			if tc.w != 0 && (a.Width != tc.w || a.Height != tc.h) {
				t.Fatalf("size %dx%d", a.Width, a.Height)
			}
		})
	}
	if _, err := e.box.Call(t.Context(), toolbox.Caller{Kind: "token", ID: "r", Can: scopes("devices.read")}, "assets_save", json.RawMessage(`{"screen":true}`)); !errors.Is(err, toolbox.ErrDenied) {
		t.Fatal("assets_save without widgets.write")
	}
}

func TestAssetsSaveLargeURL(t *testing.T) {
	t.Parallel()
	img := image.NewNRGBA(image.Rect(0, 0, 1400, 1000))
	_, _ = rand.NewChaCha8([32]byte{1, 2}).Read(img.Pix)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if b.Len() <= 4<<20 || b.Len() > assets.MaxBytes {
		t.Fatalf("fixture is %d bytes", b.Len())
	}
	e := assetSetup(t, b.Bytes())
	c := toolbox.Caller{Kind: "token", ID: "a", Can: scopes("widgets.write", "net.fetch")}
	if _, err := e.box.Call(t.Context(), c, "assets_save", json.RawMessage(`{"url":"`+e.srv.URL+`/big.png"}`)); err != nil {
		t.Fatalf("a %d byte image by url: %v", b.Len(), err)
	}
}

func TestImageCodes(t *testing.T) {
	t.Parallel()
	img := qrPNG(t, "LOYALTY-0042", "H")
	e := assetSetup(t, img)
	saved, err := e.svc.Save(t.Context(), "agent:x", img)
	if err != nil {
		t.Fatal(err)
	}
	reader := toolbox.Caller{Kind: "token", ID: "r", Can: scopes("devices.read", "widgets.read")}
	b64 := base64.StdEncoding.EncodeToString(img)
	side := image.Rect(0, 0, 0, 0)
	if cfg, err := png.DecodeConfig(bytes.NewReader(img)); err == nil {
		side = image.Rect(0, 0, cfg.Width, cfg.Height)
	}
	for _, args := range []string{`{"data":"` + b64 + `"}`, `{"asset":"` + saved.Ref + `"}`, `{"data":"` + b64 + `","crop":[8,8,140,140]}`} {
		res, err := e.box.Call(t.Context(), reader, "image_codes", json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			Codes  []barcode.Found `json:"codes"`
			Width  int             `json:"width"`
			Height int             `json:"height"`
		}
		if err := json.Unmarshal([]byte(res.Text), &out); err != nil || len(out.Codes) != 1 {
			t.Fatalf("%s %v", res.Text, err)
		}
		c := out.Codes[0]
		if c.Format != barcode.QR || c.Text != "LOYALTY-0042" || c.ECLevel != "H" || c.Version != 2 {
			t.Fatalf("%+v", c)
		}
		if out.Width != side.Dx() || out.Height != side.Dy() || c.Bounds.X < 12 || c.Bounds.X > 20 {
			t.Fatalf("%s: size %dx%d bounds %+v, want the source's %v", args[len(args)-20:], out.Width, out.Height, c.Bounds, side)
		}
	}
	if _, err := e.box.Call(t.Context(), toolbox.Caller{Kind: "token", ID: "d", Can: scopes("devices.read")}, "image_codes", json.RawMessage(`{"asset":"`+saved.Ref+`"}`)); !errors.Is(err, toolbox.ErrDenied) {
		t.Fatalf("asset without widgets.read: %v", err)
	}
	if _, err := e.box.Call(t.Context(), reader, "image_codes", json.RawMessage(`{"device":"pixel-1"}`)); err != nil {
		t.Fatalf("the device of an older client: %v", err)
	}
	res, err := e.box.Call(t.Context(), reader, "image_codes", json.RawMessage(`{"screen":true}`))
	if err != nil || !strings.Contains(res.Text, `"codes":[]`) {
		t.Fatalf("%s %v", res.Text, err)
	}
	for args, want := range map[string]error{
		`{"asset":"asset:` + strings.Repeat("0", 64) + `"}`: assets.ErrNotFound,
		`{"asset":"https://example.com/x.png"}`:             toolbox.ErrArgs,
		`{"data":"` + b64 + `","crop":[9000,9000,5,5]}`:     agenttools.ErrInvalid,
	} {
		if _, err := e.box.Call(t.Context(), reader, "image_codes", json.RawMessage(args)); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", args[:20], err, want)
		}
	}
	if _, err := e.box.Call(t.Context(), toolbox.Caller{Kind: "token", ID: "w", Can: scopes("widgets.write")}, "image_codes", json.RawMessage(`{"data":"`+b64+`"}`)); !errors.Is(err, toolbox.ErrDenied) {
		t.Fatal("image_codes without devices.read")
	}
}

func TestAssetsSaveURLs(t *testing.T) {
	t.Parallel()
	e := assetSetup(t, qrPNG(t, "OFFER-1", "Q"))
	c := toolbox.Caller{Kind: "token", ID: "a", Can: scopes("widgets.write", "net.fetch")}
	res, err := e.box.Call(t.Context(), c, "assets_save", json.RawMessage(`{"urls":["`+e.srv.URL+`/a.png","`+e.srv.URL+`/page","`+e.srv.URL+`/b.png"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Assets []struct {
			URL   string `json:"url"`
			Ref   string `json:"ref"`
			Error string `json:"error"`
		} `json:"assets"`
	}
	if err := json.Unmarshal([]byte(res.Text), &out); err != nil || len(out.Assets) != 3 {
		t.Fatal(res.Text, err)
	}
	if out.Assets[0].Ref == "" || out.Assets[2].Ref != out.Assets[0].Ref || out.Assets[1].Ref != "" || out.Assets[1].Error == "" || !strings.HasSuffix(out.Assets[1].URL, "/page") {
		t.Fatalf("%+v", out.Assets)
	}
	for _, args := range []string{`{"urls":["https://a.example/x.png"],"url":"https://a.example/y.png"}`, `{"urls":["https://a.example/x.png"],"crop":[0,0,1,1]}`} {
		if _, err := e.box.Call(t.Context(), c, "assets_save", json.RawMessage(args)); !errors.Is(err, toolbox.ErrArgs) {
			t.Errorf("%s: %v", args, err)
		}
	}
	if _, err := e.box.Call(t.Context(), toolbox.Caller{Kind: "token", ID: "w", Can: scopes("widgets.write")}, "assets_save", json.RawMessage(`{"urls":["`+e.srv.URL+`/a.png"]}`)); !errors.Is(err, toolbox.ErrDenied) {
		t.Fatalf("urls without net.fetch: %v", err)
	}
}
