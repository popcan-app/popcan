package widgetimage

import (
	"bytes"
	"context"
	"image"
	"image/color"
	_ "image/jpeg" // stored pictures are PNG or JPEG
	_ "image/png"
	"math"

	"golang.org/x/image/draw"
)

const (
	maxPhoto     = 64 << 20
	maxAllPhotos = 160 << 20
)

// weight is how many bytes a picture takes once it is decoded, at most.
func weight(c image.Config) int {
	each := 4
	switch c.ColorModel {
	case color.NRGBA64Model, color.RGBA64Model:
		each = 8
	}
	if c.Width < 1 || c.Height < 1 || c.Width > math.MaxInt32/each/c.Height {
		return math.MaxInt32
	}
	return c.Width * c.Height * each
}

// load is nil for a photo that cannot be had. One that could not be read may be there the next time.
func (c *canvas) load(src string) image.Image {
	if c.photos == nil || src == "" {
		return nil
	}
	data, err := c.photos(c.ctx, src)
	if err != nil {
		c.partial = true
		return nil
	}
	head, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || weight(head) > min(maxPhoto, maxAllPhotos-c.spent) {
		return nil
	}
	c.spent += weight(head)
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return img
}

type span struct {
	from int
	w    []float32
}

// spans are the source pixels, of n, that each pixel from lo to hi is made of when the source starts at o and is
// drawn s times as large. A pixel outside of it has none.
func spans(lo, hi int, o, s float64, n int) []span {
	out := make([]span, hi-lo)
	wide := max(1/s, 1)
	for i := range out {
		p := float64(lo + i)
		if p+1 <= o || p >= o+float64(n)*s {
			continue
		}
		mid := min(max((p+0.5-o)/s, 0), float64(n))
		from, to := max(int(math.Floor(mid-2*wide)), 0), min(int(math.Ceil(mid+2*wide)), n)
		w := make([]float32, to-from)
		sum := 0.0
		for j := range w {
			if t := math.Abs(float64(from+j)+0.5-mid) / wide; t < draw.CatmullRom.Support {
				v := draw.CatmullRom.At(t)
				w[j] = float32(v)
				sum += v
			}
		}
		for j := range w {
			w[j] /= float32(sum)
		}
		out[i] = span{from, w}
	}
	return out
}

// resample draws the part of a picture that box shows, with the picture's corner at x, y. It holds only the rows one
// line is made of: draw.CatmullRom keeps all of them, 190 MB for a photo of 4096 rows.
func resample(ctx context.Context, img image.Image, box image.Rectangle, x, y, sx, sy float64) *image.RGBA {
	out := image.NewRGBA(box)
	b := img.Bounds()
	cols, lines := spans(box.Min.X, box.Max.X, x, sx, b.Dx()), spans(box.Min.Y, box.Max.Y, y, sy, b.Dy())
	left, right := b.Dx(), 0
	for _, c := range cols {
		if len(c.w) > 0 {
			left, right = min(left, c.from), max(right, c.from+len(c.w))
		}
	}
	deep := 0
	for _, l := range lines {
		deep = max(deep, len(l.w))
	}
	if left >= right || deep == 0 {
		return out
	}
	raw := image.NewRGBA(image.Rect(0, 0, right-left, 1))
	wide := 4 * len(cols)
	ring := make([]float32, deep*wide)
	next := 0
	sum := make([]float32, wide)
	for i, l := range lines {
		if len(l.w) == 0 {
			continue
		}
		if ctx.Err() != nil {
			return out
		}
		for next = max(next, l.from); next < l.from+len(l.w); next++ {
			draw.Draw(raw, raw.Rect, img, image.Pt(b.Min.X+left, b.Min.Y+next), draw.Src)
			squeeze(ring[next%deep*wide:][:wide], raw.Pix, cols, left)
		}
		clear(sum)
		for j, w := range l.w {
			for k, v := range ring[(l.from+j)%deep*wide:][:wide] {
				sum[k] += w * v
			}
		}
		to := out.Pix[i*out.Stride:][:wide]
		for k := 0; k < wide; k += 4 {
			a := min(max(sum[k+3], 0), 255)
			for d := range 3 {
				to[k+d] = uint8(min(max(sum[k+d], 0), a) + 0.5)
			}
			to[k+3] = uint8(a + 0.5)
		}
	}
	return out
}

func squeeze(to []float32, pix []uint8, cols []span, left int) {
	for i, c := range cols {
		var r, g, b, a float32
		if len(c.w) > 0 {
			from := pix[(c.from-left)*4:][:len(c.w)*4]
			for j, w := range c.w {
				p := from[j*4:][:4:4]
				r += w * float32(p[0])
				g += w * float32(p[1])
				b += w * float32(p[2])
				a += w * float32(p[3])
			}
		}
		p := to[i*4:][:4:4]
		p[0], p[1], p[2], p[3] = r, g, b, a
	}
}
