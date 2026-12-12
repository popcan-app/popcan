package images

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"math/bits"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/popcan-app/popcan/internal/agenttools"
)

const (
	MaxPixels     = 40_000_000
	MaxInputBytes = 32 << 20
	MaxSide       = 8192
)

type Info struct {
	Format string `json:"format"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func Decode(b []byte) (image.Image, Info, error) {
	if len(b) == 0 || len(b) > MaxInputBytes {
		return nil, Info{}, agenttools.ErrTooLarge
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, Info{}, fmt.Errorf("%w: not an image", agenttools.ErrInvalid)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxSide*4 || cfg.Height > MaxSide*4 || cfg.Width*cfg.Height > MaxPixels {
		return nil, Info{}, fmt.Errorf("%w: too many pixels", agenttools.ErrTooLarge)
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, Info{}, fmt.Errorf("%w: not an image", agenttools.ErrInvalid)
	}
	return img, Info{Format: format, Width: img.Bounds().Dx(), Height: img.Bounds().Dy()}, nil
}

func Encode(img image.Image, format string, quality int) ([]byte, error) {
	var buf bytes.Buffer
	switch format {
	case "", "png":
		if err := png.Encode(&buf, img); err != nil {
			return nil, fmt.Errorf("%w: encode", agenttools.ErrInvalid)
		}
	case "jpeg", "jpg":
		if quality <= 0 || quality > 100 {
			quality = 85
		}
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
			return nil, fmt.Errorf("%w: encode", agenttools.ErrInvalid)
		}
	default:
		return nil, fmt.Errorf("%w: format", agenttools.ErrInvalid)
	}
	return buf.Bytes(), nil
}

func Crop(img image.Image, x, y, w, h int) (image.Image, error) {
	r := image.Rect(x, y, x+w, y+h).Intersect(img.Bounds())
	if w <= 0 || h <= 0 || r.Empty() {
		b := img.Bounds()
		return nil, fmt.Errorf("%w: crop [%d,%d,%d,%d] is outside the %dx%d image", agenttools.ErrInvalid, x, y, w, h, b.Dx(), b.Dy())
	}
	dst := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(dst, dst.Bounds(), img, r.Min, draw.Src)
	return dst, nil
}

func Resize(img image.Image, w, h int) (image.Image, error) {
	b := img.Bounds()
	if w <= 0 && h <= 0 {
		return nil, fmt.Errorf("%w: size", agenttools.ErrInvalid)
	}
	if w <= 0 {
		w = max(1, b.Dx()*h/max(1, b.Dy()))
	}
	if h <= 0 {
		h = max(1, b.Dy()*w/max(1, b.Dx()))
	}
	if w > MaxSide || h > MaxSide || w*h > MaxPixels {
		return nil, agenttools.ErrTooLarge
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst, nil
}

func Thumb(img image.Image, side int) (image.Image, error) {
	b := img.Bounds()
	if b.Dx() >= b.Dy() {
		return Resize(img, min(side, b.Dx()), 0)
	}
	return Resize(img, 0, min(side, b.Dy()))
}

type Diff struct {
	Changed float64 `json:"changed"`
	Box     [4]int  `json:"box"`
	Hamming int     `json:"hamming"`
}

func Compare(a, b image.Image, tolerance int) (Diff, error) {
	ab, bb := a.Bounds(), b.Bounds()
	d := Diff{Hamming: bits.OnesCount64(DHash(a) ^ DHash(b))}
	if ab.Dx() != bb.Dx() || ab.Dy() != bb.Dy() {
		d.Changed = 1
		d.Box = [4]int{0, 0, max(ab.Dx(), bb.Dx()), max(ab.Dy(), bb.Dy())}
		return d, nil
	}
	if ab.Dx()*ab.Dy() > MaxPixels {
		return Diff{}, agenttools.ErrTooLarge
	}
	minX, minY, maxX, maxY := ab.Dx(), ab.Dy(), -1, -1
	changed := 0
	for y := range ab.Dy() {
		for x := range ab.Dx() {
			if !close(a.At(ab.Min.X+x, ab.Min.Y+y), b.At(bb.Min.X+x, bb.Min.Y+y), tolerance) {
				changed++
				minX, minY, maxX, maxY = min(minX, x), min(minY, y), max(maxX, x), max(maxY, y)
			}
		}
	}
	if changed > 0 {
		d.Box = [4]int{minX, minY, maxX + 1, maxY + 1}
	}
	d.Changed = float64(changed) / float64(max(1, ab.Dx()*ab.Dy()))
	return d, nil
}

func close(p, q color.Color, tol int) bool {
	r1, g1, b1, a1 := p.RGBA()
	r2, g2, b2, a2 := q.RGBA()
	t := uint32(max(0, tol)) * 257
	return absDiff(r1, r2) <= t && absDiff(g1, g2) <= t && absDiff(b1, b2) <= t && absDiff(a1, a2) <= t
}

func absDiff(a, b uint32) uint32 {
	if a > b {
		return a - b
	}
	return b - a
}

func DHash(img image.Image) uint64 {
	small := image.NewGray(image.Rect(0, 0, 9, 8))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
	var h uint64
	for y := range 8 {
		for x := range 8 {
			h <<= 1
			if small.GrayAt(x, y).Y < small.GrayAt(x+1, y).Y {
				h |= 1
			}
		}
	}
	return h
}
