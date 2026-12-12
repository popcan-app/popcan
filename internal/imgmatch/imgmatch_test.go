package imgmatch

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand/v2"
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

func offer(kind string, seed uint64) *image.NRGBA {
	const w, h = 1280, 720
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	rng := rand.New(rand.NewPCG(seed, 7))
	n, pw, ph := 4, 150, 230
	if kind == "bottles" {
		n, pw, ph = 3, 110, 420
	}
	for i := range n {
		x0 := 400 + i*(480-pw)/max(n-1, 1) + rng.IntN(40) - 20
		y0 := 150 + rng.IntN(300-ph/2+50)
		if kind == "bottles" {
			y0 = 100 + rng.IntN(150)
		}
		base := color.NRGBA{uint8(200 + rng.IntN(55)), uint8(170 + rng.IntN(80)), uint8(110 + rng.IntN(120)), 255}
		if kind == "bottles" {
			base = []color.NRGBA{{230, 30, 70, 255}, {40, 140, 230, 255}, {220, 60, 110, 255}, {250, 200, 40, 255}, {60, 180, 90, 255}}[rng.IntN(5)]
		}
		fx, fy := 0.05+rng.Float64()*0.2, 0.05+rng.Float64()*0.2
		for y := y0; y < y0+ph; y++ {
			for x := x0; x < x0+pw; x++ {
				u, v := float64(x-x0)/float64(pw), float64(y-y0)/float64(ph)
				if math.Hypot(max(0.1-u, u-0.9, 0)/0.1, max(0.06-v, v-0.94, 0)/0.06) > 1 {
					continue
				}
				c := base
				shade := 0.75 + 0.25*math.Sin(float64(x)*fx+float64(y)*fy)
				c.R, c.G, c.B = uint8(float64(c.R)*shade), uint8(float64(c.G)*shade), uint8(float64(c.B)*shade)
				switch {
				case v > 0.12 && v < 0.2:
					c = color.NRGBA{30, 60, 140, 255}
				case v > 0.3 && v < 0.6 && int(u*14)%3 == 0 && int(v*40)%2 == 0:
					c = color.NRGBA{40, 30, 25, 255}
				case kind == "bottles" && v < 0.1:
					c = color.NRGBA{250, 250, 250, 255}
				}
				img.SetNRGBA(x, y, c)
			}
		}
	}
	return img
}

func card(pic image.Image, w, h int, shown image.Rectangle, badge bool) (*image.RGBA, float64) {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	xdraw.BiLinear.Scale(img, shown, pic, pic.Bounds(), xdraw.Over, nil)
	if !badge {
		return img, 0
	}
	cx, cy, r := float64(w)*0.3, float64(h)*0.95, 0.265*math.Sqrt(float64(w*h))
	covered := 0
	for y := range h {
		for x := range w {
			dx, dy := float64(x)-cx, float64(y)-cy
			if math.Hypot(dx, dy) > r*(1+0.07*math.Sin(10*math.Atan2(dy, dx))) {
				continue
			}
			covered++
			c := color.RGBA{185, 0, 0, 255}
			if dy > -r*0.45 && dy < -r*0.05 && math.Abs(dx) < r*0.75 && int((dx+r)/(r*0.18))%2 == 0 {
				c = color.RGBA{255, 255, 255, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img, float64(covered) / float64(w*h)
}

func TestMatchesUnderOverlays(t *testing.T) {
	packs := offer("packages", 1)
	for _, c := range []struct {
		name  string
		w, h  int
		shown image.Rectangle
		edge  bool
		want  image.Rectangle
	}{
		{"fitted to the width at the top", 352, 278, image.Rect(5, 18, 346, 210), false, image.Rect(0, 0, 1280, 720)},
		{"part of a wider card", 278, 278, image.Rect(-60, 16, 297, 217), true, image.Rect(215, 0, 1212, 720)},
		{"centred and 4% too small", 300, 300, image.Rect(6, 66, 294, 228), false, image.Rect(0, 0, 1280, 720)},
	} {
		t.Run(c.name, func(t *testing.T) {
			crop, covered := card(packs, c.w, c.h, c.shown, true)
			if covered < 0.11 || covered > 0.16 {
				t.Fatalf("the badge covers %.2f of the crop", covered)
			}
			if c.edge {
				draw.Draw(crop, image.Rect(c.w-12, 0, c.w, c.h), image.NewUniform(color.RGBA{0, 110, 60, 255}), image.Point{}, draw.Src)
			}
			m, ok, d := match(t, crop, packs)
			t.Logf("score %.3f share %.3f detail %.3f distance %d region %v", m.Score, m.Share, m.Detail, d, m.Region)
			if !ok {
				t.Fatalf("refused with %.3f", m.Score)
			}
			if !near(m.Region, c.want, 40) {
				t.Fatalf("region %v, want %v", m.Region, c.want)
			}
		})
	}
}

func TestRefusesLookalikesUnderOverlays(t *testing.T) {
	crop, _ := card(offer("packages", 1), 352, 278, image.Rect(5, 18, 346, 210), true)
	for name, other := range map[string]image.Image{
		"a similar product":                  offer("packages", 2),
		"another arrangement of the product": offer("packages", 3),
		"another product in the same layout": offer("bottles", 1),
	} {
		t.Run(name, func(t *testing.T) {
			m, ok, _ := match(t, crop, other)
			t.Logf("score %.3f share %.3f detail %.3f", m.Score, m.Share, m.Detail)
			if ok {
				t.Fatalf("matched with %.3f", m.Score)
			}
		})
	}
	bottles, _ := card(offer("bottles", 1), 352, 278, image.Rect(5, 18, 346, 210), true)
	if m, ok, _ := match(t, bottles, offer("bottles", 2)); ok {
		t.Fatalf("other bottles matched with %.3f", m.Score)
	}
}

func TestRefusesCropsWithMoreThanThePicture(t *testing.T) {
	a, b := offer("packages", 1), offer("packages", 2)
	two := func(w, h int, ra, rb, clip image.Rectangle) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		xdraw.BiLinear.Scale(img, ra, a, a.Bounds(), xdraw.Over, nil)
		xdraw.BiLinear.Scale(img.SubImage(clip).(*image.RGBA), rb, b, b.Bounds(), xdraw.Over, nil)
		return img
	}
	for name, crop := range map[string]image.Image{
		"another offer below":       two(352, 278, image.Rect(0, 0, 352, 198), image.Rect(0, 198, 352, 396), image.Rect(0, 198, 352, 278)),
		"another offer on the side": two(278, 278, image.Rect(-314, 0, 180, 278), image.Rect(-20, 0, 474, 278), image.Rect(180, 0, 278, 278)),
	} {
		t.Run(name, func(t *testing.T) {
			m, ok, _ := match(t, crop, a)
			t.Logf("score %.3f share %.3f detail %.3f", m.Score, m.Share, m.Detail)
			if ok {
				t.Fatalf("matched with %.3f", m.Score)
			}
		})
	}
	t.Run("another inset in the same template", func(t *testing.T) {
		bg := photo(800, 600, 1.3)
		inset := func(seed float64) *image.RGBA {
			img := image.NewRGBA(bg.Bounds())
			draw.Draw(img, img.Bounds(), bg, image.Point{}, draw.Src)
			draw.Draw(img, image.Rect(250, 150, 550, 450), photo(300, 300, seed), image.Point{}, draw.Src)
			return img
		}
		other := inset(0.4)
		m, ok, _ := match(t, scaled(inset(2.9), bg.Bounds(), 400, 300), other)
		t.Logf("score %.3f share %.3f detail %.3f", m.Score, m.Share, m.Detail)
		if ok {
			t.Fatalf("matched with %.3f", m.Score)
		}
	})
}

func TestBoundedSearch(t *testing.T) {
	crop, _ := card(offer("packages", 1), 352, 278, image.Rect(5, 18, 346, 210), true)
	for _, size := range [][2]int{{352, 278}, {278, 278}, {100, 400}, {400, 100}} {
		q, ok := NewQuery(crop, size[0], size[1])
		if !ok {
			t.Fatal("query refused")
		}
		for _, own := range []float64{0.25, 9.0 / 16, 1, 16.0 / 9, 4, 16} {
			if n := len(q.hypotheses(own)); n > MaxHypotheses {
				t.Errorf("crop %v, picture aspect %.2f: %d hypotheses", size, own, n)
			}
		}
	}
}

func BenchmarkVerify(b *testing.B) {
	pic := offer("packages", 1)
	crop, _ := card(pic, 352, 278, image.Rect(5, 18, 346, 210), true)
	q, _ := NewQuery(crop, 352, 278)
	for b.Loop() {
		if _, ok := q.Verify(pic); !ok {
			b.Fatal("refused")
		}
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
	for name, img := range map[string]image.Image{"ycbcr": ycc, "gray": gray, "nrgba": nrgba, "sub": src.SubImage(src.Bounds()), "generic": image.Image(struct{ image.Image }{src})} {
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

func TestThumbTransparencyIsWhite(t *testing.T) {
	pal := image.NewPaletted(image.Rect(0, 0, 40, 20), color.Palette{color.Transparent, color.NRGBA{0, 0, 0, 255}, color.NRGBA{0, 0, 0, 128}})
	nrgba := image.NewNRGBA(pal.Bounds())
	rgba := image.NewRGBA(pal.Bounds())
	ycca := image.NewNYCbCrA(pal.Bounds(), image.YCbCrSubsampleRatio420)
	for y := range 20 {
		for x := range 40 {
			pal.SetColorIndex(x, y, uint8(x/14))
			nrgba.Set(x, y, pal.At(x, y))
			rgba.Set(x, y, pal.At(x, y))
			c := nrgba.NRGBAAt(x, y)
			ycca.Y[ycca.YOffset(x, y)], ycca.Cb[ycca.COffset(x, y)], ycca.Cr[ycca.COffset(x, y)] = color.RGBToYCbCr(c.R, c.G, c.B)
			ycca.A[ycca.AOffset(x, y)] = c.A
		}
	}
	want := Thumb(nrgba, 40)
	if want.Pix[0] != 255 || want.Pix[39] > 130 || want.Pix[39] < 125 {
		t.Fatalf("nrgba %v", want.Pix[:40])
	}
	for name, img := range map[string]image.Image{"paletted": pal, "rgba": rgba, "webp with alpha": ycca, "generic": image.Image(struct{ image.Image }{pal})} {
		got := Thumb(img, 40)
		for i := range got.Pix {
			if d := got.Pix[i] - want.Pix[i]; d > 1 || d < -1 {
				t.Fatalf("%s: pixel %d is %.1f, want %.1f", name, i, got.Pix[i], want.Pix[i])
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
