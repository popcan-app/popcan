package assets

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"math"

	"github.com/popcan-app/popcan/internal/agenttools/images"
)

const (
	// GlassSide is the longer side of a photo's blurred copy; a screen stretches it over the photo.
	GlassSide    = 96
	glassRadius  = 3
	glassQuality = 85
	maxGlasses   = 64
)

// Glass is what the glass over a photo is made of: a small blurred copy and its lightest, darkest and average colour.
type Glass struct {
	JPEG    []byte
	Light   string
	Dark    string
	Average string
}

// Frost blurs an image a saved photo holds. It reads whatever Normalize accepts.
func Frost(data []byte) (Glass, error) {
	if len(data) > MaxBytes {
		return Glass{}, ErrTooLarge
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Glass{}, ErrInvalid
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxSide || cfg.Height > MaxSide {
		return Glass{}, ErrTooLarge
	}
	img, _, err := images.Decode(data)
	if err != nil {
		return Glass{}, ErrInvalid
	}
	b := img.Bounds()
	k := min(1, GlassSide/float64(max(b.Dx(), b.Dy())))
	w, h := max(1, int(math.Round(float64(b.Dx())*k))), max(1, int(math.Round(float64(b.Dy())*k)))
	px, clear := shrink(img, w, h)
	for range 3 {
		px = boxBlur(px, w, h, 1, w)
		px = boxBlur(px, h, w, w, 1)
	}
	return develop(px, w, h, clear)
}

func shrink(img image.Image, w, h int) (px []rgb, clear bool) {
	b := img.Bounds()
	px = make([]rgb, w*h)
	for y := range h {
		y0, y1 := b.Min.Y+y*b.Dy()/h, b.Min.Y+(y+1)*b.Dy()/h
		for x := range w {
			x0, x1 := b.Min.X+x*b.Dx()/w, b.Min.X+(x+1)*b.Dx()/w
			var sum rgb
			n := 0.0
			for j := y0; j < max(y1, y0+1); j += max(1, (y1-y0)/4) {
				for i := x0; i < max(x1, x0+1); i += max(1, (x1-x0)/4) {
					r, g, bl, a := img.At(i, j).RGBA()
					clear = clear || a < 0xffff
					sum[0], sum[1], sum[2] = sum[0]+float64(r)/257, sum[1]+float64(g)/257, sum[2]+float64(bl)/257
					n++
				}
			}
			px[y*w+x] = rgb{sum[0] / n, sum[1] / n, sum[2] / n}
		}
	}
	return px, clear
}

func boxBlur(px []rgb, n, lines, step, stride int) []rgb {
	out := make([]rgb, len(px))
	for l := range lines {
		at := func(i int) rgb { return px[l*stride+min(max(i, 0), n-1)*step] }
		for i := range n {
			var sum rgb
			for d := -glassRadius; d <= glassRadius; d++ {
				p := at(i + d)
				sum[0], sum[1], sum[2] = sum[0]+p[0], sum[1]+p[1], sum[2]+p[2]
			}
			const k = 2*glassRadius + 1
			out[l*stride+i*step] = rgb{sum[0] / k, sum[1] / k, sum[2] / k}
		}
	}
	return out
}

func luminance(p rgb) float64 {
	lin := func(v float64) float64 {
		if v /= 255; v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(p[0]) + 0.7152*lin(p[1]) + 0.0722*lin(p[2])
}

func develop(px []rgb, w, h int, clear bool) (Glass, error) {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	light, dark := px[0], px[0]
	lo, hi := luminance(px[0]), luminance(px[0])
	var sum rgb
	for i, p := range px {
		ch := func(v float64) uint8 { return uint8(math.Round(min(max(v, 0), 255))) }
		out.SetRGBA(i%w, i/w, color.RGBA{ch(p[0]), ch(p[1]), ch(p[2]), 255})
		if l := luminance(p); l > hi {
			light, hi = p, l
		} else if l < lo {
			dark, lo = p, l
		}
		sum[0], sum[1], sum[2] = sum[0]+p[0], sum[1]+p[1], sum[2]+p[2]
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: glassQuality}); err != nil {
		return Glass{}, ErrInvalid
	}
	n := float64(len(px))
	g := Glass{JPEG: buf.Bytes(), Light: hexOf(light), Dark: hexOf(dark), Average: hexOf(rgb{sum[0] / n, sum[1] / n, sum[2] / n})}
	if clear {
		g.Light, g.Dark = "#ffffff", "#000000"
	}
	return g, nil
}

// Glass is the glass of a stored photo, made once and kept in memory.
func (s *Service) Glass(ctx context.Context, id string) (Glass, error) {
	a, err := s.Get(ctx, id)
	if err != nil {
		return Glass{}, err
	}
	s.glassMu.Lock()
	defer s.glassMu.Unlock()
	if g, ok := s.glasses[id]; ok && g.upgrade == a.Upgrade {
		return g.Glass, nil
	}
	_, raw, err := s.Read(ctx, id)
	if err != nil {
		return Glass{}, err
	}
	g, err := Frost(raw)
	if err != nil {
		return Glass{}, err
	}
	if s.glasses == nil || len(s.glasses) >= maxGlasses {
		s.glasses = map[string]keptGlass{}
	}
	s.glasses[id] = keptGlass{g, a.Upgrade}
	return g, nil
}

type keptGlass struct {
	Glass
	upgrade string
}
