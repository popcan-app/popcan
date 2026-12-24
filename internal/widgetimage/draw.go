package widgetimage

import (
	"bytes"
	"context"
	"image"
	"image/color"
	_ "image/jpeg" // stored pictures are PNG or JPEG
	_ "image/png"
	"math"
	"strconv"

	"golang.org/x/image/draw"
)

const (
	cardRadius   = 28
	borderWidth  = 3
	glassEdge    = 0.25
	glassBlur    = 12
	maxDepth     = 4
	maxPhoto     = 20 << 20
	maxAllPhotos = 40 << 20
)

// Pictures reads a stored picture by its address in the widget, such as /media/<id>.
type Pictures func(ctx context.Context, src string) ([]byte, error)

type canvas struct {
	ctx    context.Context
	img    *image.RGBA
	k      float64
	fonts  *fonts
	mask   mask
	photos Pictures
	spent  int
}

func hex(s string) color.NRGBA {
	if len(s) == 7 && s[0] == '#' {
		if v, err := strconv.ParseUint(s[1:], 16, 32); err == nil {
			return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}
		}
	}
	return color.NRGBA{A: 255}
}

func (c *canvas) paint(ps []polygon, clip image.Rectangle, ink color.NRGBA, alpha float64, evenOdd, crisp bool) {
	c.cover(ps, clip, evenOdd, crisp, func(x, y int, a float32) {
		c.over(x, y, float32(ink.R), float32(ink.G), float32(ink.B), a*float32(alpha))
	})
}

func (c *canvas) cover(ps []polygon, clip image.Rectangle, evenOdd, crisp bool, f func(x, y int, a float32)) {
	box := bounds(ps).Intersect(clip).Intersect(c.img.Rect)
	if box.Empty() || c.ctx.Err() != nil {
		return
	}
	c.mask.reset(box)
	for _, p := range ps {
		c.mask.add(p)
	}
	c.mask.rows(evenOdd, crisp, func(y int, cover []float32) {
		for i, a := range cover {
			if a > 0 {
				f(box.Min.X+i, y, a)
			}
		}
	})
}

func (c *canvas) over(x, y int, r, g, b, a float32) {
	p := c.img.Pix[c.img.PixOffset(x, y):]
	p = p[:4:4]
	for i, v := range [4]float32{r, g, b, 255} {
		p[i] = uint8(v*a + float32(p[i])*(1-a) + 0.5)
	}
}

func (c *canvas) rect(x, y, w, h float64) image.Rectangle {
	at := func(v float64) int { return int(math.Round(v * c.k)) }
	return image.Rect(at(x), at(y), at(x+w), at(y+h))
}

func (c *canvas) round(x, y, w, h, r float64) []polygon {
	return []polygon{roundRect(x*c.k, y*c.k, w*c.k, h*c.k, r*c.k)}
}

func (c *canvas) nodes(list []node, dx, dy float64, clip image.Rectangle, depth int) {
	for _, n := range list {
		if c.ctx.Err() != nil {
			return
		}
		n.X += dx
		n.Y += dy
		switch n.Kind {
		case "text":
			c.text(n, clip)
		case "box":
			c.box(n, clip)
		case "paths":
			c.paths(n, clip)
		case "image":
			ground := c.round(n.X, n.Y, n.W, n.H, n.R)
			c.paint(ground, clip, hex(n.Fill), 1, false, false)
			if n.Picture != nil {
				p := *n.Picture
				p.X, p.Y, p.W, p.H = n.X, n.Y, n.W, n.H
				c.photo(p, ground, clip, n.Dim)
			}
		case "glass":
			c.glass(n, clip, dx, dy)
		case "scroll":
			if depth < maxDepth {
				c.nodes(n.Nodes, n.X, n.Y, clip.Intersect(c.rect(n.X, n.Y, n.W, n.H)), depth+1)
			}
		}
	}
}

func (c *canvas) box(n node, clip image.Rectangle) {
	ps := c.round(n.X, n.Y, n.W, n.H, n.R)
	if n.Border == "" {
		if n.Fill != "" {
			c.paint(ps, clip, hex(n.Fill), 1, false, false)
		}
		return
	}
	c.paint(ps, clip, hex(n.Border), 1, false, false)
	if n.Fill != "" {
		const b = borderWidth
		c.paint(c.round(n.X+b, n.Y+b, n.W-2*b, n.H-2*b, n.R-b), clip, hex(n.Fill), 1, false, false)
	}
}

// paths draws shapes of a view box fitted and centred in the node, as an svg element does.
func (c *canvas) paths(n node, clip image.Rectangle) {
	if n.VW <= 0 || n.VH <= 0 {
		return
	}
	s := min(n.W/n.VW, n.H/n.VH) * c.k
	x, y := (n.X+n.W/2)*c.k, (n.Y+n.H/2)*c.k
	sin, cos := math.Sincos(n.Turn * math.Pi / 180)
	m := matrix{a: s * cos, b: s * sin, c: -s * sin, d: s * cos}
	m.e = x - (m.a*n.VW/2 + m.c*n.VH/2)
	m.f = y - (m.b*n.VW/2 + m.d*n.VH/2)
	if n.Turn == 0 {
		clip = clip.Intersect(c.rect(n.X, n.Y, n.W, n.H))
	}
	for _, sh := range n.Shapes {
		alpha := 1.0
		if sh.Opacity != nil {
			alpha = min(max(*sh.Opacity, 0), 1)
		}
		lines := trace(sh.D, m)
		if sh.Fill != "" {
			c.paint(polygons(lines), clip, hex(sh.Fill), alpha, sh.EvenOdd, n.Crisp)
		}
		if sh.Stroke != "" && sh.Width > 0 {
			if len(sh.Dash) > 0 {
				dash := make([]float64, len(sh.Dash))
				for i, d := range sh.Dash {
					dash[i] = d * s
				}
				lines = dashed(lines, dash)
			}
			c.paint(stroked(lines, sh.Width*s), clip, hex(sh.Stroke), alpha, false, n.Crisp)
		}
	}
}

func (c *canvas) text(n node, clip image.Rectangle) {
	s := style{size: n.Size * c.k, track: n.Track * c.k, weight: n.Weight, tabular: n.Tabular}
	ink := hex(n.Color)
	w := n.W * c.k
	base := n.Y*c.k + c.fonts.baseline(s.size, n.Line*c.k)
	for i, l := range c.fonts.layout(n.Value, s, w, max(n.Lines, 1)) {
		x := n.X * c.k
		switch room := w - l.w + s.track; n.Align {
		case "center":
			x += room / 2
		case "end":
			x += room
		}
		y := math.Round(base + float64(i)*n.Line*c.k)
		for _, g := range l.glyphs {
			ps := polygons(g.lines(x, y))
			c.paint(ps, clip, ink, 1, false, false)
			if g.bold {
				c.paint(polygons(g.lines(x+s.size/36, y)), clip, ink, 1, false, false)
			}
		}
	}
}

func (c *canvas) load(src string) image.Image {
	if c.photos == nil || src == "" {
		return nil
	}
	data, err := c.photos(c.ctx, src)
	if err != nil {
		return nil
	}
	head, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || head.Width < 1 || head.Height < 1 || head.Width > maxPhoto/head.Height {
		return nil
	}
	if c.spent += head.Width * head.Height; c.spent > maxAllPhotos {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return img
}

// photo fills p's box with a picture, cut as object-fit: cover does around its focus, and shows it inside shape.
func (c *canvas) photo(p picture, shape []polygon, clip image.Rectangle, dim float64) {
	img := c.load(p.Src)
	box := bounds(shape).Intersect(clip).Intersect(c.img.Rect)
	if img == nil || box.Empty() {
		return
	}
	b := img.Bounds()
	w, h := p.W*c.k, p.H*c.k
	s := max(w/float64(b.Dx()), h/float64(b.Dy()))
	x := p.X*c.k + (w-float64(b.Dx())*s)*p.FX/100
	y := p.Y*c.k + (h-float64(b.Dy())*s)*p.FY/100
	if p.Zoom > 0 && p.Zoom != 1 {
		ox, oy := p.X*c.k+w*p.FX/100, p.Y*c.k+h*p.FY/100
		x, y, s = ox+(x-ox)*p.Zoom, oy+(y-oy)*p.Zoom, s*p.Zoom
	}
	part := image.Rect(
		b.Min.X+int(math.Floor((float64(box.Min.X)-x)/s)), b.Min.Y+int(math.Floor((float64(box.Min.Y)-y)/s)),
		b.Min.X+int(math.Ceil((float64(box.Max.X)-x)/s)), b.Min.Y+int(math.Ceil((float64(box.Max.Y)-y)/s)),
	).Intersect(b)
	if part.Empty() {
		return
	}
	at := func(v, o float64, from int) int { return int(math.Round((v-float64(from))*s + o)) }
	dst := image.Rect(
		at(float64(part.Min.X), x, b.Min.X), at(float64(part.Min.Y), y, b.Min.Y),
		at(float64(part.Max.X), x, b.Min.X), at(float64(part.Max.Y), y, b.Min.Y),
	)
	small := image.NewRGBA(box)
	draw.CatmullRom.Scale(small, dst, img, part, draw.Src, nil)
	if dim <= 0 || dim > 1 {
		dim = 1
	}
	c.cover(shape, clip, false, false, func(x, y int, a float32) {
		q := small.Pix[small.PixOffset(x, y):]
		if q[3] == 0 {
			return
		}
		full := float32(q[3]) / 255
		k := float32(dim) / full
		c.over(x, y, float32(q[0])*k, float32(q[1])*k, float32(q[2])*k, a*full)
	})
}

func (c *canvas) glass(n node, clip image.Rectangle, dx, dy float64) {
	shape := c.round(n.X, n.Y, n.W, n.H, n.R)
	if n.Behind != nil {
		p := *n.Behind
		p.X += dx
		p.Y += dy
		c.photo(p, shape, clip, n.Dim)
	} else {
		c.blur(shape, clip)
	}
	c.paint(shape, clip, hex(n.Fill), min(max(n.Alpha, 0), 1), false, false)
	edge := append(c.round(n.X, n.Y, n.W, n.H, n.R), c.round(n.X+1, n.Y+1, n.W-2, n.H-2, n.R-1)...)
	c.paint(edge, clip, color.NRGBA{R: 255, G: 255, B: 255}, glassEdge, true, false)
}

func (c *canvas) blur(shape []polygon, clip image.Rectangle) {
	r := int(glassBlur * c.k)
	box := bounds(shape).Inset(-r).Intersect(c.img.Rect)
	if box.Empty() {
		return
	}
	small := image.NewRGBA(image.Rect(0, 0, max(box.Dx()*2/max(r, 2), 1), max(box.Dy()*2/max(r, 2), 1)))
	draw.ApproxBiLinear.Scale(small, small.Rect, c.img, box, draw.Src, nil)
	soft := image.NewRGBA(box)
	draw.CatmullRom.Scale(soft, box, small, small.Rect, draw.Src, nil)
	c.cover(shape, clip, false, false, func(x, y int, a float32) {
		q := soft.Pix[soft.PixOffset(x, y):]
		c.over(x, y, float32(q[0]), float32(q[1]), float32(q[2]), a)
	})
}

// corners cuts the card's shape out of the picture and leaves the rest clear.
func (c *canvas) corners(w, h float64) {
	keep := image.NewAlpha(c.img.Rect)
	c.cover([]polygon{squircle(w*c.k, h*c.k, cardRadius*c.k)}, c.img.Rect, false, false, func(x, y int, a float32) {
		keep.Pix[keep.PixOffset(x, y)] = uint8(a*255 + 0.5)
	})
	for i, a := range keep.Pix {
		if a == 255 {
			continue
		}
		p := c.img.Pix[i*4 : i*4+4]
		for j := range p {
			p[j] = uint8(int(p[j]) * int(a) / 255)
		}
	}
}
