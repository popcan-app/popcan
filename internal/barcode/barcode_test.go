package barcode

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"strconv"
	"strings"
	"testing"
)

func raster(c Code, scale int) *image.Gray {
	quiet := 4 * scale
	if c.Bars != nil {
		quiet = 12 * scale
		w := 0
		for _, b := range c.Bars {
			w += b
		}
		img := image.NewGray(image.Rect(0, 0, w*scale+2*quiet, 60*scale+2*quiet))
		draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
		x := quiet
		for i, b := range c.Bars {
			if i%2 == 0 {
				draw.Draw(img, image.Rect(x, quiet, x+b*scale, quiet+60*scale), image.Black, image.Point{}, draw.Src)
			}
			x += b * scale
		}
		return img
	}
	h, w := len(c.Modules), len(c.Modules[0])
	img := image.NewGray(image.Rect(0, 0, w*scale+2*quiet, h*scale+2*quiet))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for y, row := range c.Modules {
		for x := range len(row) {
			if row[x] == '1' {
				draw.Draw(img, image.Rect(quiet+x*scale, quiet+y*scale, quiet+(x+1)*scale, quiet+(y+1)*scale), image.Black, image.Point{}, draw.Src)
			}
		}
	}
	return img
}

func TestRoundTrip(t *testing.T) {
	t.Parallel()
	cases := []struct {
		format Format
		text   string
		opts   Options
		want   string
	}{
		{QR, "https://example.com/card/12345", Options{}, ""},
		{QR, "Привет, карта 42", Options{ECLevel: "H"}, ""},
		{QR, "v7", Options{ECLevel: "L", Version: 7}, ""},
		{QR, strings.Repeat("0123456789", 30), Options{ECLevel: "Q"}, ""},
		{QR, "max", Options{ECLevel: "L", Version: 40}, ""},
		{Aztec, "AZTEC example 123", Options{}, ""},
		{DataMatrix, "DM-0042 example", Options{}, ""},
		{Code128, "Card 0042-AbC", Options{}, ""},
		{Code39, "CODE-39 TEST", Options{}, ""},
		{Code93, "Code93 mixed", Options{}, ""},
		{EAN13, "590123412345", Options{}, "5901234123457"},
		{EAN13, "4006381333931", Options{}, ""},
		{EAN8, "9638507", Options{}, "96385074"},
		{UPCA, "03600029145", Options{}, "036000291452"},
		{UPCE, "0123456", Options{}, "01234565"},
		{ITF, "12345678901231", Options{}, ""},
		{ITF, "123456", Options{}, ""},
		{Codabar, "40156", Options{}, ""},
		{Codabar, "12", Options{}, ""},
		{Codabar, "B12C", Options{}, "12"},
		{Codabar, "A40156B", Options{}, "40156"},
	}
	for _, tc := range cases {
		t.Run(string(tc.format)+"/"+tc.text[:min(12, len(tc.text))], func(t *testing.T) {
			t.Parallel()
			code, err := Encode(tc.format, tc.text, tc.opts)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			if code.Format != tc.format {
				t.Fatalf("format %s", code.Format)
			}
			found, err := Scan(raster(code, 4))
			if err != nil {
				t.Fatal(err)
			}
			want := tc.text
			if tc.want != "" {
				want = tc.want
			}
			if len(found) != 1 || found[0].Format != tc.format || found[0].Text != want {
				t.Fatalf("scan found %+v, want %s %q", found, tc.format, want)
			}
			if tc.format == QR {
				if found[0].Version != code.Version || found[0].ECLevel != code.ECLevel {
					t.Fatalf("qr v%d %s, scanned v%d %s", code.Version, code.ECLevel, found[0].Version, found[0].ECLevel)
				}
				if tc.opts.Version != 0 && code.Version != tc.opts.Version {
					t.Fatalf("version %d, want %d", code.Version, tc.opts.Version)
				}
			}
		})
	}
}

func TestQRVersions(t *testing.T) {
	t.Parallel()
	for v := 1; v <= MaxQRVersion; v++ {
		t.Run(strconv.Itoa(v), func(t *testing.T) {
			t.Parallel()
			for _, ec := range ECLevels {
				code, err := Encode(QR, "popcan", Options{ECLevel: ec, Version: v})
				if err != nil {
					t.Fatalf("v%d %s: %v", v, ec, err)
				}
				if len(code.Modules) != 17+4*v || code.Version != v || code.ECLevel != ec {
					t.Fatalf("v%d %s: %d modules, v%d %s", v, ec, len(code.Modules), code.Version, code.ECLevel)
				}
				found, err := Scan(raster(code, 2))
				if err != nil || len(found) != 1 || found[0].Version != v || found[0].ECLevel != ec {
					t.Fatalf("v%d %s scanned %+v %v", v, ec, found, err)
				}
			}
		})
	}
}

func TestPDF417(t *testing.T) {
	t.Parallel()
	code, err := Encode(PDF417, "PDF 417", Options{})
	if err != nil {
		t.Fatal(err)
	}
	w := len(code.Modules[0])
	if (w-1)%17 != 0 || w > MaxModules || len(code.Modules) < 4 {
		t.Fatalf("pdf417 %dx%d", w, len(code.Modules))
	}
	if !strings.HasPrefix(code.Modules[0], "11111111010101000") {
		t.Fatalf("no start pattern: %s", code.Modules[0][:17])
	}
	if code.Kind() != "qr" || len(code.Matrix()) != len(code.Modules) {
		t.Fatal("pdf417 is a module matrix")
	}
	if _, err := Encode(PDF417, strings.Repeat("long text ", 60), Options{}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("wide pdf417: %v", err)
	}
}

func TestShapes(t *testing.T) {
	t.Parallel()
	code, err := Encode(EAN13, "5901234123457", Options{})
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, b := range code.Bars {
		if b < 1 || b > MaxBarWidth {
			t.Fatalf("bar width %d", b)
		}
		total += b
	}
	if total != 95 || len(code.Bars)%2 != 1 || code.Kind() != "barcode" {
		t.Fatalf("ean13 is 95 modules starting and ending with a bar: %d, %d", total, len(code.Bars))
	}
	q, _ := Encode(QR, "x", Options{})
	for _, row := range q.Modules {
		if len(row) != len(q.Modules) || strings.Trim(row, "01") != "" {
			t.Fatal("qr rows are square strings of 0 and 1")
		}
	}
}

func TestRefuse(t *testing.T) {
	t.Parallel()
	cases := []struct {
		format Format
		text   string
		opts   Options
		want   error
	}{
		{"maxicode", "x", Options{}, ErrFormat},
		{QR, "", Options{}, ErrEmpty},
		{QR, "x", Options{ECLevel: "X"}, ErrOption},
		{QR, "x", Options{Version: 41}, ErrOption},
		{QR, strings.Repeat("x", 200), Options{Version: 1}, ErrTooLarge},
		{QR, strings.Repeat("x", 3001), Options{}, ErrTooLarge},
		{QR, "\xff", Options{}, ErrCharset},
		{Code128, "x", Options{ECLevel: "H"}, ErrOption},
		{Aztec, "ü", Options{}, ErrCharset},
		{DataMatrix, "\x00", Options{}, ErrCharset},
		{DataMatrix, strings.Repeat("abc", 1000), Options{}, ErrTooLarge},
		{Code128, "tab\there", Options{}, ErrCharset},
		{Code128, strings.Repeat("x", 81), Options{}, ErrLength},
		{Code39, "lower", Options{}, ErrCharset},
		{EAN13, "590123412345x", Options{}, ErrCharset},
		{EAN13, "59012341234", Options{}, ErrLength},
		{EAN13, "5901234123458", Options{}, ErrCheck},
		{EAN8, "96385075", Options{}, ErrCheck},
		{UPCA, "036000291453", Options{}, ErrCheck},
		{UPCE, "2123456", Options{}, ErrCharset},
		{UPCE, "01234566", Options{}, ErrCheck},
		{ITF, "123", Options{}, ErrLength},
		{ITF, "1234", Options{}, ErrLength},
		{Codabar, "1", Options{}, ErrLength},
		{Codabar, "A1B", Options{}, ErrLength},
		{ITF, "12a4", Options{}, ErrCharset},
		{Codabar, "12AB34", Options{}, ErrCharset},
	}
	for _, tc := range cases {
		_, err := Encode(tc.format, tc.text, tc.opts)
		typed, ok := errors.AsType[*Error](err)
		if !errors.Is(err, tc.want) || !ok || typed.Format != tc.format {
			t.Errorf("%s %q: %v, want %v", tc.format, tc.text, err, tc.want)
		}
	}
}

func TestErrorsCarryNoText(t *testing.T) {
	t.Parallel()
	_, err := Encode(EAN13, "secret-0042", Options{})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error %v", err)
	}
}

func TestScanSeveral(t *testing.T) {
	t.Parallel()
	a, _ := Encode(QR, "first example", Options{})
	b, _ := Encode(QR, "second example", Options{})
	c, _ := Encode(EAN13, "4006381333931", Options{})
	d, _ := Encode(Code128, "LINE-2", Options{})
	parts := []*image.Gray{raster(a, 4), raster(b, 4), raster(c, 3), raster(d, 3)}
	canvas := image.NewGray(image.Rect(0, 0, 1400, 900))
	draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
	at := []image.Point{{20, 20}, {700, 40}, {20, 560}, {700, 600}}
	for i, p := range parts {
		draw.Draw(canvas, p.Bounds().Add(at[i]), p, image.Point{}, draw.Src)
	}
	found, err := Scan(canvas)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Format{}
	for _, f := range found {
		got[f.Text] = f.Format
	}
	for text, format := range map[string]Format{"first example": QR, "second example": QR, "4006381333931": EAN13, "LINE-2": Code128} {
		if got[text] != format {
			t.Errorf("missing %s %q in %+v", format, text, found)
		}
	}
	for _, f := range found {
		if f.Text == "first example" && (f.Bounds.X < 10 || f.Bounds.X > 40 || f.Bounds.W < 80) {
			t.Errorf("first qr bounds %+v", f.Bounds)
		}
		if f.Format == EAN13 && (f.Bounds.H < f.Bounds.W/2 || f.Bounds.Y >= 560+72*3 || f.Bounds.Y+f.Bounds.H <= 560+12*3) {
			t.Errorf("ean13 bounds %+v", f.Bounds)
		}
	}
}

func TestScanInverted(t *testing.T) {
	t.Parallel()
	code, _ := Encode(QR, "inverted", Options{})
	img := raster(code, 4)
	for i, v := range img.Pix {
		img.Pix[i] = 0xff - v
	}
	found, err := Scan(img)
	if err != nil || len(found) != 1 || found[0].Text != "inverted" {
		t.Fatalf("%+v %v", found, err)
	}
}

func TestScanLimits(t *testing.T) {
	t.Parallel()
	if _, err := Scan(image.NewGray(image.Rect(0, 0, MaxScanSide+1, 1))); !errors.Is(err, ErrImage) {
		t.Fatal(err)
	}
	if _, err := Scan(image.NewGray(image.Rect(0, 0, 0, 0))); !errors.Is(err, ErrImage) {
		t.Fatal(err)
	}
	if _, err := Scan(nil); !errors.Is(err, ErrImage) {
		t.Fatal(err)
	}
	blank := image.NewGray(image.Rect(0, 0, 300, 200))
	if found, err := Scan(blank); err != nil || len(found) != 0 {
		t.Fatalf("blank: %+v %v", found, err)
	}
}

func FuzzScan(f *testing.F) {
	code, _ := Encode(QR, "seed", Options{})
	var buf bytes.Buffer
	_ = png.Encode(&buf, raster(code, 2))
	f.Add(buf.Bytes())
	f.Add([]byte("not an image"))
	f.Fuzz(func(t *testing.T, data []byte) {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width*cfg.Height > 1<<20 {
			return
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return
		}
		found, err := Scan(img)
		if err == nil && len(found) > MaxFound {
			t.Fatal("too many codes")
		}
	})
}

func FuzzEncode(f *testing.F) {
	for _, s := range []string{"5901234123457", "hello", "A123B", "0123456"} {
		f.Add(s, uint8(0), "", 0)
	}
	f.Fuzz(func(t *testing.T, text string, fi uint8, ec string, version int) {
		format := Formats[int(fi)%len(Formats)]
		code, err := Encode(format, text, Options{ECLevel: ec, Version: version})
		if err != nil {
			if _, ok := errors.AsType[*Error](err); !ok {
				t.Fatalf("untyped error %v", err)
			}
			return
		}
		if len(code.Modules) > MaxModules || len(code.Bars) > MaxBars {
			t.Fatal("over the caps")
		}
		for _, row := range code.Modules {
			if len(row) > MaxModules || len(row) != len(code.Modules[0]) {
				t.Fatal("ragged or wide matrix")
			}
		}
		for _, b := range code.Bars {
			if b < 1 || b > MaxBarWidth {
				t.Fatal("bar width")
			}
		}
	})
}
