package assets

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"slices"

	"github.com/popcan-app/popcan/internal/agenttools/images"
)

const (
	thumbSide   = 64
	maxSwatches = 4
	kmeansRuns  = 10
)

type Swatch struct {
	Color string
	Share float64
}

type rgb [3]float64

func Colors(data []byte) ([]Swatch, error) {
	if len(data) == 0 {
		return nil, ErrInvalid
	}
	if len(data) > MaxBytes {
		return nil, ErrTooLarge
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !slices.Contains([]string{"png", "jpeg", "gif", "webp"}, format) {
		return nil, ErrInvalid
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxSide || cfg.Height > MaxSide {
		return nil, ErrTooLarge
	}
	img, _, err := images.Decode(data)
	if err != nil {
		return nil, ErrInvalid
	}
	return Dominant(img), nil
}

func Dominant(img image.Image) []Swatch {
	px := thumb(img)
	if len(px) == 0 {
		return nil
	}
	centres := seeds(px, maxSwatches)
	counts := make([]int, len(centres))
	for range kmeansRuns {
		sums := make([]rgb, len(centres))
		clear(counts)
		for _, p := range px {
			i := nearest(centres, p)
			counts[i]++
			for c := range 3 {
				sums[i][c] += p[c]
			}
		}
		for i := range centres {
			if counts[i] > 0 {
				for c := range 3 {
					centres[i][c] = sums[i][c] / float64(counts[i])
				}
			}
		}
	}
	out := make([]Swatch, 0, len(centres))
	for i, c := range centres {
		if counts[i] > 0 {
			out = append(out, Swatch{Color: hexOf(c), Share: float64(counts[i]) / float64(len(px))})
		}
	}
	slices.SortStableFunc(out, func(a, b Swatch) int {
		switch {
		case a.Share > b.Share:
			return -1
		case a.Share < b.Share:
			return 1
		}
		return 0
	})
	return out
}

func thumb(img image.Image) []rgb {
	b := img.Bounds()
	if b.Empty() {
		return nil
	}
	w, h := min(b.Dx(), thumbSide), min(b.Dy(), thumbSide)
	out := make([]rgb, 0, w*h)
	for y := range h {
		for x := range w {
			r, g, bl, a := img.At(b.Min.X+x*b.Dx()/w, b.Min.Y+y*b.Dy()/h).RGBA()
			if a < 0x8000 {
				continue
			}
			out = append(out, rgb{float64(r) * 255 / float64(a), float64(g) * 255 / float64(a), float64(bl) * 255 / float64(a)})
		}
	}
	return out
}

func seeds(px []rgb, k int) []rgb {
	out := []rgb{px[0]}
	for len(out) < k {
		best, far := -1, 0.0
		for i, p := range px {
			if d := dist(p, out[nearest(out, p)]); d > far {
				best, far = i, d
			}
		}
		if best < 0 {
			break
		}
		out = append(out, px[best])
	}
	return out
}

func nearest(centres []rgb, p rgb) int {
	best, bd := 0, math.Inf(1)
	for i, c := range centres {
		if d := dist(c, p); d < bd {
			best, bd = i, d
		}
	}
	return best
}

func dist(a, b rgb) float64 {
	dr, dg, db := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return dr*dr + dg*dg + db*db
}

func hexOf(c rgb) string {
	ch := func(v float64) int { return int(math.Round(min(max(v, 0), 255))) }
	return fmt.Sprintf("#%02x%02x%02x", ch(c[0]), ch(c[1]), ch(c[2]))
}
