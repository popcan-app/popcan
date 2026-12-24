package widgetimage

import (
	"image"
	"math"
)

// mask is the coverage of one shape: signed areas per pixel, summed along each row.
type mask struct {
	box image.Rectangle
	w   int
	a   []float32
}

func (m *mask) reset(box image.Rectangle) {
	m.box, m.w = box, box.Dx()+2
	n := m.w * box.Dy()
	if cap(m.a) < n {
		m.a = make([]float32, n)
		return
	}
	m.a = m.a[:n]
	clear(m.a)
}

func (m *mask) add(p polygon) {
	for i := range p {
		m.line(p[i], p[(i+1)%len(p)])
	}
}

func (m *mask) line(p, q point) {
	x0, y0 := p.x-float64(m.box.Min.X), p.y-float64(m.box.Min.Y)
	x1, y1 := q.x-float64(m.box.Min.X), q.y-float64(m.box.Min.Y)
	if y0 == y1 {
		return
	}
	dir := 1.0
	if y0 > y1 {
		x0, y0, x1, y1, dir = x1, y1, x0, y0, -1
	}
	h := float64(m.box.Dy())
	if y1 <= 0 || y0 >= h {
		return
	}
	slope := (x1 - x0) / (y1 - y0)
	if y0 < 0 {
		x0, y0 = x0-y0*slope, 0
	}
	y1 = min(y1, h)
	right := float64(m.w - 2)
	x := x0
	for y := int(y0); float64(y) < y1; y++ {
		dy := min(float64(y+1), y1) - max(float64(y), y0)
		next := x + slope*dy
		m.span(m.a[y*m.w:(y+1)*m.w], min(max(x, 0), right), min(max(next, 0), right), dy*dir)
		x = next
	}
}

func (m *mask) span(row []float32, from, to, d float64) {
	if from > to {
		from, to = to, from
	}
	first := math.Floor(from)
	i := int(first)
	last := int(math.Ceil(to))
	if last <= i+1 {
		mid := 0.5*(from+to) - first
		row[i] += float32(d - d*mid)
		row[i+1] += float32(d * mid)
		return
	}
	s := 1 / (to - from)
	f0 := from - first
	a0 := 0.5 * s * (1 - f0) * (1 - f0)
	f1 := to - float64(last) + 1
	am := 0.5 * s * f1 * f1
	row[i] += float32(d * a0)
	if last == i+2 {
		row[i+1] += float32(d * (1 - a0 - am))
	} else {
		a1 := s * (1.5 - f0)
		row[i+1] += float32(d * (a1 - a0))
		for k := i + 2; k < last-1; k++ {
			row[k] += float32(d * s)
		}
		a2 := a1 + float64(last-i-3)*s
		row[last-1] += float32(d * (1 - a2 - am))
	}
	row[last] += float32(d * am)
}

// rows gives the coverage of each row, 0 to 1. A crisp mask has only whole pixels.
func (m *mask) rows(evenOdd, crisp bool, f func(y int, cover []float32)) {
	line := make([]float32, m.w-2)
	for y := range m.box.Dy() {
		var sum float32
		some := false
		for x, v := range m.a[y*m.w : (y+1)*m.w-2] {
			sum += v
			c := sum
			if c < 0 {
				c = -c
			}
			if evenOdd && c > 1 {
				c = float32(math.Mod(float64(c), 2))
				if c > 1 {
					c = 2 - c
				}
			}
			switch {
			case crisp && c >= 0.5, c > 1:
				c = 1
			case crisp || c < 1.0/512:
				c = 0
			}
			line[x] = c
			some = some || c > 0
		}
		if some {
			f(m.box.Min.Y+y, line)
		}
	}
}
