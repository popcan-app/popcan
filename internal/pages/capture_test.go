package pages_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/contracts/phone"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/barcode"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

// withBlock stores the page as if the skill had drawn one more block, which a page of protocol 1 cannot.
func (e *env) withBlock(t *testing.T, block string) {
	t.Helper()
	r, err := e.views.PageRow(t.Context(), "shop", "page_orders", "")
	if err != nil {
		t.Fatal(err)
	}
	var tree map[string]json.RawMessage
	if err := json.Unmarshal([]byte(r.Tree), &tree); err != nil {
		t.Fatal(err)
	}
	var blocks []json.RawMessage
	_ = json.Unmarshal(tree["blocks"], &blocks)
	tree["blocks"], _ = json.Marshal(append(blocks, json.RawMessage(block)))
	raw, _ := json.Marshal(tree)
	if err := e.st.Q.PutRenderedView(t.Context(), db.PutRenderedViewParams{Skill: r.Skill, Name: r.Name, Size: r.Size, Kind: r.Kind, Tree: string(raw), Tables: r.Tables, DataVersion: r.DataVersion, CodeVersion: r.CodeVersion, RenderedAt: r.RenderedAt}); err != nil {
		t.Fatal(err)
	}
	e.look(t)
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 8, 8))
	img.Set(1, 1, color.White)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type fakeScan struct {
	found []barcode.Found
	calls int
}

func (f *fakeScan) scan(image.Image) ([]barcode.Found, error) {
	f.calls++
	return f.found, nil
}

func captureEnv(t *testing.T, mode string) (*env, *fakeScan) {
	t.Helper()
	e := newEnv(t)
	pics, err := assets.New(t.TempDir(), e.st.Q, func() time.Time { return e.now })
	if err != nil {
		t.Fatal(err)
	}
	scan := &fakeScan{}
	e.Pictures, e.Scan = pics, scan.scan
	e.withBlock(t, `{"type":"capture","mode":"`+mode+`","action":"shop#sync","label":"Scan"}`)
	if e.tap["Scan"] == "" {
		t.Fatal("the capture has no tap")
	}
	return e, scan
}

func (e *env) capture(t *testing.T, in pages.PageCapture, picture []byte) pages.PageAnswer {
	t.Helper()
	if in.Key == "" {
		in.Key = e.key()
	}
	a, err := e.Capture(t.Context(), "shop", "page_orders", in, picture)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestACaptureGivesItsFunctionTheAssetAndTheCode(t *testing.T) {
	e, scan := captureEnv(t, "qr")
	scan.found = []barcode.Found{{Format: barcode.QR, Text: "TICKET-42"}, {Format: barcode.EAN13, Text: "4006381333931"}}
	pic := pngBytes(t)
	in := pages.PageCapture{Action: e.tap["Scan"], Key: e.key()}
	a := e.capture(t, in, pic)
	if a.Outcome != "started" || len(e.f.runs) != 1 {
		t.Fatalf("%+v", a)
	}
	var got struct {
		Asset string              `json:"asset"`
		Code  *pages.CapturedCode `json:"code"`
	}
	r := e.f.runs[0]
	if err := json.Unmarshal([]byte(r.params), &got); err != nil || r.ref != "shop#sync" {
		t.Fatal(r, err)
	}
	if id, ok := assets.ParseRef(got.Asset); !ok || got.Code == nil || *got.Code != (pages.CapturedCode{Format: "qr", Value: "TICKET-42"}) {
		t.Fatalf("%s %+v", id, got)
	}
	var keys map[string]any
	if _ = json.Unmarshal([]byte(r.params), &keys); len(keys) != 2 {
		t.Fatalf("more than asset and code went along: %s", r.params)
	}
	if again := e.capture(t, in, pic); !again.Repeated || len(e.f.runs) != 1 || scan.calls != 1 {
		t.Fatalf("the same picture ran twice: %+v", again)
	}
	if _, err := e.Capture(t.Context(), "shop", "page_orders", in, append(pngBytes(t), 0)); !errors.Is(err, pages.ErrKeyUsed) {
		t.Fatalf("another picture under the same key: %v", err)
	}
}

func TestACodeCaptureWithoutACodeRunsNothing(t *testing.T) {
	e, _ := captureEnv(t, "qr")
	if a := e.capture(t, pages.PageCapture{Action: e.tap["Scan"]}, pngBytes(t)); a.Reason != pages.ReasonNoCode || len(e.f.runs) != 0 {
		t.Fatalf("%+v", a)
	}
}

func TestADocumentCaptureGoesWithoutACode(t *testing.T) {
	e, _ := captureEnv(t, "document")
	if a := e.capture(t, pages.PageCapture{Action: e.tap["Scan"]}, pngBytes(t)); a.Outcome != "started" || len(e.f.runs) != 1 || strings.Contains(e.f.runs[0].params, "code") {
		t.Fatalf("%+v %+v", a, e.f.runs)
	}
}

func TestWhatACaptureRefuses(t *testing.T) {
	e, scan := captureEnv(t, "photo")
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><rect width="8" height="8"/></svg>`)
	html := []byte("<!doctype html><script>alert(1)</script>")
	broken := append([]byte("GIF89a"), html...)
	for name, c := range map[string]struct {
		in      pages.PageCapture
		picture []byte
		reason  string
	}{
		"an svg":             {pages.PageCapture{Action: e.tap["Scan"]}, svg, pages.ReasonPicture},
		"a web page":         {pages.PageCapture{Action: e.tap["Scan"]}, html, pages.ReasonPicture},
		"a broken gif":       {pages.PageCapture{Action: e.tap["Scan"]}, broken, pages.ReasonPicture},
		"nothing":            {pages.PageCapture{Action: e.tap["Scan"]}, nil, pages.ReasonPicture},
		"too much":           {pages.PageCapture{Action: e.tap["Scan"]}, make([]byte, assets.MaxBytes+1), pages.ReasonPicture},
		"a button's tap":     {pages.PageCapture{Action: e.tap["Pay"]}, pngBytes(t), "input"},
		"an unknown capture": {pages.PageCapture{Action: strings.Repeat("a", 16)}, pngBytes(t), "changed"},
	} {
		if a := e.capture(t, c.in, c.picture); a.Reason != c.reason {
			t.Errorf("%s: %+v", name, a)
		}
	}
	if len(e.f.runs)+len(e.f.asked) != 0 || scan.calls != 0 {
		t.Fatalf("something ran: %+v", e.f.runs)
	}
	if a := e.press(t, pages.PagePress{Action: e.tap["Scan"]}); a.Reason != "input" || len(e.f.runs) != 0 {
		t.Fatalf("a press of a capture ran its function: %+v", a)
	}
	e.Pictures = nil
	if a := e.capture(t, pages.PageCapture{Action: e.tap["Scan"]}, pngBytes(t)); a.Reason != "gone" {
		t.Fatalf("%+v", a)
	}
}

// declared is the skills with the page of the tests declaring params, as a skill of protocol 2 would.
type declared struct {
	pages.Skills
	params scripthost.PageParams
	route  string
}

func (d declared) Get(ctx context.Context, slug string) (skills.Skill, error) {
	sk, err := d.Skills.Get(ctx, slug)
	for i, f := range sk.Functions {
		if f.Name == "page_orders" && f.View != nil {
			v := *f.View
			v.Params, v.Name = d.params, d.route
			sk.Functions[i].View = &v
		}
	}
	return sk, err
}

func withParams(e *env, route string) {
	e.Skills = declared{Skills: e.Skills, route: route, params: scripthost.PageParams{
		"mode": {Values: []string{"document", "qr"}},
		"id":   {Any: true},
	}}
}

func TestAPageOpensWithTheParamsItDeclares(t *testing.T) {
	e := newEnv(t)
	withParams(e, "orders")
	p, err := e.Get(t.Context(), "shop", "orders", "mode=qr")
	if err != nil || !p.Waiting || p.Page != nil || p.Name != "page_orders" || p.Params != "mode=qr" || p.Title != "Orders" {
		t.Fatalf("%v %+v", err, p)
	}
	if p, err := e.Get(t.Context(), "shop", "orders", ""); err != nil || p.Page == nil || p.Waiting {
		t.Fatalf("%v %+v", err, p)
	}
	for _, q := range []string{"mode=photo", "other=1", "mode=qr&id=1", "mode=a b", "mode=qr&mode=qr"} {
		if _, err := e.Get(t.Context(), "shop", "orders", q); !errors.Is(err, pages.ErrParams) {
			t.Errorf("%s: %v", q, err)
		}
	}
	if _, err := e.Get(t.Context(), "shop", "nothing", ""); !errors.Is(err, pages.ErrNotFound) {
		t.Fatal(err)
	}
	if a := e.press(t, pages.PagePress{Action: e.tap["Pay"], Params: "id=7"}); a.Reason != "changed" || len(e.f.asked) != 0 {
		t.Fatalf("a press on a page never drawn with its params: %+v", a)
	}
}

func TestResolve(t *testing.T) {
	e := newEnv(t)
	withParams(e, "orders")
	for target, want := range map[string]pages.Resolved{
		"open:/wallet":                         {Kind: "route", Path: "/wallet"},
		"open:page:shop/orders":                {Kind: "page", Path: "/pages/shop/page_orders"},
		"open:page:shop/page_orders?mode=qr":   {Kind: "page", Path: "/pages/shop/page_orders", Params: map[string]string{"mode": "qr"}},
		"open:page:shop/orders?id=x.1&mode=qr": {Kind: "page", Path: "/pages/shop/page_orders", Params: map[string]string{"id": "x.1", "mode": "qr"}},
	} {
		got, err := e.Resolve(t.Context(), target)
		if err != nil || got.Kind != want.Kind || got.Path != want.Path || len(got.Params) != len(want.Params) {
			t.Errorf("%s: %v %+v", target, err, got)
		}
		raw, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if read, err := phone.DecodeResolved(raw); err != nil || read.Path != got.Path || len(read.Params) != len(got.Params) {
			t.Errorf("%s: the phone contract reads %s as %+v: %v", target, raw, read, err)
		}
		for k, v := range want.Params {
			if got.Params[k] != v {
				t.Errorf("%s: %+v", target, got)
			}
		}
	}
	for target, want := range map[string]error{
		"open:page:shop/orders?mode=photo":      pages.ErrParams,
		"open:page:shop/orders?x=1":             pages.ErrParams,
		"open:page:shop/other":                  pages.ErrNotFound,
		"open:page:bank/orders":                 pages.ErrNotFound,
		"open:/home":                            pages.ErrLink,
		"https://example.com":                   pages.ErrLink,
		"open:page:shop":                        pages.ErrLink,
		"open:page:shop/orders?mode=qr&mode=qr": pages.ErrLink,
	} {
		if _, err := e.Resolve(t.Context(), target); !errors.Is(err, want) {
			t.Errorf("%s: %v", target, err)
		}
	}
	if _, err := widgetdef.ParseLink("open:page:shop/orders"); err != nil {
		t.Fatal(err)
	}
}

func TestAPictureWithAPageAppendedIsKeptWithoutIt(t *testing.T) {
	e, _ := captureEnv(t, "document")
	var b bytes.Buffer
	if err := gif.Encode(&b, image.NewPaletted(image.Rect(0, 0, 8, 8), color.Palette{color.Black, color.White}), nil); err != nil {
		t.Fatal(err)
	}
	polyglot := append(b.Bytes(), "<!doctype html><script>alert(1)</script>"...)
	if a := e.capture(t, pages.PageCapture{Action: e.tap["Scan"]}, polyglot); a.Outcome != "started" {
		t.Fatalf("%+v", a)
	}
	var got struct {
		Asset string `json:"asset"`
	}
	if err := json.Unmarshal([]byte(e.f.runs[0].params), &got); err != nil {
		t.Fatal(err)
	}
	id, _ := assets.ParseRef(got.Asset)
	_, kept, err := e.Pictures.Read(t.Context(), id)
	if err != nil || bytes.Contains(kept, []byte("<script")) || bytes.Equal(kept, polyglot) {
		t.Fatalf("%v: the picture was kept as it came", err)
	}
}
