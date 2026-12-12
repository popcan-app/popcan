package imgmatch

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"testing"

	xdraw "golang.org/x/image/draw"
)

func photo(w, h int, seed float64) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			fx, fy := float64(x)/float64(w), float64(y)/float64(h)
			r := 128 + 100*math.Sin(fx*7*seed+fy*3)
			g := 128 + 90*math.Cos(fy*9+seed*fx*2)
			b := 128 + 80*math.Sin((fx+fy)*5*seed)
			if math.Hypot(fx-0.3*seed/2, fy-0.6) < 0.15 {
				r, g, b = 240, 40, 40
			}
			if fx > 0.6 && fx < 0.8 && fy > 0.2 && fy < 0.35 {
				r, g, b = 20, 20, 200
			}
			img.Set(x, y, color.RGBA{uint8(r), uint8(g), uint8(b), 255})
		}
	}
	return img
}

func scaled(src image.Image, r image.Rectangle, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.BiLinear.Scale(dst, dst.Bounds(), src, r, xdraw.Src, nil)
	return dst
}

func badge(img *image.RGBA) {
	b := img.Bounds()
	draw.Draw(img, image.Rect(b.Max.X-b.Dx()/5, b.Min.Y, b.Max.X, b.Min.Y+b.Dy()/8), image.NewUniform(color.RGBA{255, 200, 0, 255}), image.Point{}, draw.Src)
	r := b.Dx() / 12
	for y := range r {
		for x := range r {
			if math.Hypot(float64(r-x), float64(r-y)) > float64(r) {
				img.Set(b.Min.X+x, b.Min.Y+y, color.White)
				img.Set(b.Max.X-1-x, b.Max.Y-1-y, color.White)
			}
		}
	}
}

func match(t *testing.T, crop image.Image, cand image.Image) (Match, bool, int) {
	t.Helper()
	b := crop.Bounds()
	q, ok := NewQuery(crop, b.Dx(), b.Dy())
	if !ok {
		t.Fatal("query refused")
	}
	cb := cand.Bounds()
	d := q.Distance(Hashes(Thumb(cand, CandidateSide), cb.Dx(), cb.Dy()))
	m, ok := q.Verify(cand)
	return m, ok, d
}

func near(a, b image.Rectangle, tol int) bool {
	abs := func(v int) int { return max(v, -v) }
	return abs(a.Min.X-b.Min.X) <= tol && abs(a.Min.Y-b.Min.Y) <= tol && abs(a.Max.X-b.Max.X) <= tol && abs(a.Max.Y-b.Max.Y) <= tol
}

func TestMatchesHowAppsShowPictures(t *testing.T) {
	orig := photo(800, 600, 1.3)
	fitXY := scaled(orig, orig.Bounds(), 400, 300)
	badge(fitXY)
	centreCrop := scaled(orig, image.Rect(100, 0, 700, 600), 300, 300)
	fitCenter := image.NewRGBA(image.Rect(0, 0, 400, 400))
	draw.Draw(fitCenter, fitCenter.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(fitCenter, image.Rect(0, 50, 400, 350), scaled(orig, orig.Bounds(), 400, 300), image.Point{}, draw.Src)
	partial := scaled(orig, orig.Bounds(), 400, 300).SubImage(image.Rect(40, 0, 400, 270))

	for _, c := range []struct {
		name string
		crop image.Image
		want image.Rectangle
	}{
		{"stretched with a badge and rounded corners", fitXY, image.Rect(0, 0, 800, 600)},
		{"cut to fill a square", centreCrop, image.Rect(100, 0, 700, 600)},
		{"fitted with bars", fitCenter, image.Rect(0, 0, 800, 600)},
		{"a crop of part of it", partial, image.Rect(80, 0, 800, 540)},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, ok, d := match(t, c.crop, orig)
			if !ok || d > MaxDistance {
				t.Fatalf("score %.3f distance %d", m.Score, d)
			}
			if !near(m.Region, c.want, 24) {
				t.Fatalf("region %v, want %v", m.Region, c.want)
			}
		})
	}
}

func TestRefusesOtherPictures(t *testing.T) {
	crop := scaled(photo(800, 600, 1.3), image.Rect(0, 0, 800, 600), 400, 300)
	for _, other := range []image.Image{photo(800, 600, 2.9), photo(600, 800, 0.4), image.NewUniform(color.Gray{128})} {
		if _, ok := other.(*image.Uniform); ok {
			other = scaled(other, image.Rect(0, 0, 800, 600), 800, 600)
		}
		if m, ok, _ := match(t, crop, other); ok {
			t.Fatalf("matched another picture with %.3f", m.Score)
		}
	}
	flat := image.NewRGBA(image.Rect(0, 0, 200, 100))
	draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	if _, ok := NewQuery(flat, 200, 100); ok {
		t.Fatal("a flat crop was accepted")
	}
}

func TestHashesRoundTrip(t *testing.T) {
	ws := Hashes(Thumb(photo(320, 240, 1), CandidateSide), 320, 240)
	if len(ws) != 7 || ws[0].Aspect != 0 {
		t.Fatalf("%d windows", len(ws))
	}
	got, err := DecodeHashes(EncodeHashes(ws))
	if err != nil || len(got) != len(ws) {
		t.Fatal(err)
	}
	for i := range ws {
		if got[i].Hash != ws[i].Hash || math.Abs(got[i].Aspect-ws[i].Aspect) > 0.001 {
			t.Fatalf("%d: %+v != %+v", i, got[i], ws[i])
		}
	}
	for _, bad := range [][]byte{nil, {9}, {1, 0}, {0, 1}} {
		if _, err := DecodeHashes(bad); err == nil {
			t.Fatalf("%v decoded", bad)
		}
	}
}

func TestPlausible(t *testing.T) {
	for _, c := range []struct {
		w, h, cw, ch int
		want         bool
	}{
		{800, 600, 400, 300, true},
		{400, 300, 400, 300, false},
		{200, 150, 400, 300, false},
		{2000, 200, 300, 300, false},
		{12, 12, 6, 6, false},
		{800, 800, 400, 300, true},
	} {
		if got := Plausible(c.w, c.h, c.cw, c.ch); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestThumbFormats(t *testing.T) {
	src := photo(130, 70, 1)
	want := Thumb(src, 32)
	ycc := image.NewYCbCr(src.Bounds(), image.YCbCrSubsampleRatio420)
	gray := image.NewGray(src.Bounds())
	nrgba := image.NewNRGBA(src.Bounds())
	for y := range 70 {
		for x := range 130 {
			c := src.RGBAAt(x, y)
			yy, cb, cr := color.RGBToYCbCr(c.R, c.G, c.B)
			ycc.Y[ycc.YOffset(x, y)] = yy
			ycc.Cb[ycc.COffset(x, y)], ycc.Cr[ycc.COffset(x, y)] = cb, cr
			gray.Set(x, y, c)
			nrgba.Set(x, y, c)
		}
	}
	for name, img := range map[string]image.Image{"ycbcr": ycc, "gray": gray, "nrgba": nrgba, "sub": src.SubImage(src.Bounds())} {
		got := Thumb(img, 32)
		if got.W != want.W || got.H != want.H {
			t.Fatalf("%s: %dx%d", name, got.W, got.H)
		}
		for i := range got.Pix {
			if d := got.Pix[i] - want.Pix[i]; d > 3 || d < -3 {
				t.Fatalf("%s: pixel %d off by %.1f", name, i, d)
			}
		}
	}
}

func FuzzDecodeHashes(f *testing.F) {
	f.Add(EncodeHashes([]Window{{0, 1}, {1.333, 2}}))
	f.Fuzz(func(t *testing.T, b []byte) {
		ws, err := DecodeHashes(b)
		if err == nil && len(ws) > maxWindows {
			t.Fatal(len(ws))
		}
	})
}
