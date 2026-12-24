package widgetimage

import (
	"image"
	"math"
	"slices"

	"github.com/popcan-app/popcan/internal/widgetdef"
)

const (
	maxPathChars    = 1 << 19
	maxPathCommands = 1 << 16
	maxCurve        = 64
)

type point struct{ x, y float64 }

func (p point) plus(q point) point          { return point{p.x + q.x, p.y + q.y} }
func (p point) minus(q point) point         { return point{p.x - q.x, p.y - q.y} }
func (p point) times(k float64) point       { return point{p.x * k, p.y * k} }
func (p point) to(q point, t float64) point { return p.plus(q.minus(p).times(t)) }

type polygon []point

// line is a polygon that may be open.
type line struct {
	p      polygon
	closed bool
}

// matrix maps x, y to a*x+c*y+e, b*x+d*y+f.
type matrix struct{ a, b, c, d, e, f float64 }

func (m matrix) at(p point) point {
	return point{m.a*p.x + m.c*p.y + m.e, m.b*p.x + m.d*p.y + m.f}
}

func (m matrix) scale() float64 { return math.Sqrt(math.Abs(m.a*m.d - m.b*m.c)) }

type tracer struct {
	m     matrix
	k     float64
	lines []line
	at    point
	start point
	open  bool
}

func newTracer(m matrix) *tracer { return &tracer{m: m, k: max(m.scale(), 1e-9)} }

func (t *tracer) move(p point) {
	t.at, t.start, t.open = p, p, false
}

func (t *tracer) begin() {
	if !t.open {
		t.lines = append(t.lines, line{p: polygon{t.m.at(t.at)}})
		t.open = true
	}
}

func (t *tracer) line(p point) {
	t.begin()
	l := &t.lines[len(t.lines)-1]
	l.p = append(l.p, t.m.at(p))
	t.at = p
}

func (t *tracer) close() {
	if t.open {
		t.lines[len(t.lines)-1].closed = true
	}
	t.at, t.open = t.start, false
}

func (t *tracer) steps(length float64) int {
	return min(max(int(math.Ceil(math.Sqrt(length*t.k)*2.2)), 2), maxCurve)
}

func size(p point) float64 { return math.Hypot(p.x, p.y) }

func (t *tracer) quad(c, to point) { t.cubic(t.at.to(c, 2.0/3), to.to(c, 2.0/3), to) }

func (t *tracer) cubic(c1, c2, to point) {
	from := t.at
	n := t.steps(size(c1.minus(from)) + size(c2.minus(c1)) + size(to.minus(c2)))
	for i := 1; i < n; i++ {
		u := float64(i) / float64(n)
		a, b, c := from.to(c1, u), c1.to(c2, u), c2.to(to, u)
		t.line(a.to(b, u).to(b.to(c, u), u))
	}
	t.line(to)
}

func (t *tracer) arc(rx, ry, turn float64, large, sweep bool, to point) {
	from := t.at
	if rx == 0 || ry == 0 || from == to {
		t.line(to)
		return
	}
	sin, cos := math.Sincos(turn * math.Pi / 180)
	half := from.minus(to).times(0.5)
	p := point{cos*half.x + sin*half.y, cos*half.y - sin*half.x}
	if l := p.x*p.x/(rx*rx) + p.y*p.y/(ry*ry); l > 1 {
		rx, ry = rx*math.Sqrt(l), ry*math.Sqrt(l)
	}
	den := rx*rx*p.y*p.y + ry*ry*p.x*p.x
	k := math.Sqrt(max(0, rx*rx*ry*ry-den) / den)
	if large == sweep {
		k = -k
	}
	c := point{k * rx * p.y / ry, -k * ry * p.x / rx}
	mid := from.to(to, 0.5)
	centre := point{cos*c.x - sin*c.y + mid.x, sin*c.x + cos*c.y + mid.y}
	a0 := math.Atan2((p.y-c.y)/ry, (p.x-c.x)/rx)
	a1 := math.Atan2((-p.y-c.y)/ry, (-p.x-c.x)/rx)
	d := a1 - a0
	switch {
	case sweep && d < 0:
		d += 2 * math.Pi
	case !sweep && d > 0:
		d -= 2 * math.Pi
	}
	n := min(max(int(math.Ceil(math.Abs(d)*math.Sqrt(max(rx, ry)*t.k)*2.2)), 2), 4*maxCurve)
	for i := 1; i < n; i++ {
		s, c := math.Sincos(a0 + d*float64(i)/float64(n))
		x, y := rx*c, ry*s
		t.line(point{cos*x - sin*y + centre.x, sin*x + cos*y + centre.y})
	}
	t.line(to)
}

// trace turns SVG path data into lines under m. A path the kit would not draw has none.
func trace(d string, m matrix) []line {
	t := newTracer(m)
	var held point
	var last byte
	for _, cmd := range widgetdef.ParsePath(d, maxPathChars, maxPathCommands) {
		c, v := cmd.C, cmd.V
		var o point
		if c >= 'a' {
			o, c = t.at, c-'a'+'A'
		}
		pt := func(i int) point { return point{v[i] + o.x, v[i+1] + o.y} }
		mirror := t.at
		switch c {
		case 'S':
			if last == 'C' || last == 'S' {
				mirror = t.at.times(2).minus(held)
			}
		case 'T':
			if last == 'Q' || last == 'T' {
				mirror = t.at.times(2).minus(held)
			}
		}
		switch c {
		case 'M':
			t.move(pt(0))
		case 'L':
			t.line(pt(0))
		case 'H':
			t.line(point{v[0] + o.x, t.at.y})
		case 'V':
			t.line(point{t.at.x, v[0] + o.y})
		case 'C':
			held = pt(2)
			t.cubic(pt(0), held, pt(4))
		case 'S':
			held = pt(0)
			t.cubic(mirror, held, pt(2))
		case 'Q':
			held = pt(0)
			t.quad(held, pt(2))
		case 'T':
			held = mirror
			t.quad(held, pt(0))
		case 'A':
			t.arc(v[0], v[1], v[2], v[3] == 1, v[4] == 1, pt(5))
		case 'Z':
			t.close()
		}
		last = c
	}
	return t.lines
}

func polygons(lines []line) []polygon {
	out := make([]polygon, 0, len(lines))
	for _, l := range lines {
		out = append(out, l.p)
	}
	return out
}

// dashed cuts lines into the drawn parts of a dash pattern.
func dashed(lines []line, dash []float64) []line {
	total := 0.0
	for _, d := range dash {
		if d < 0 || math.IsNaN(d) || math.IsInf(d, 0) {
			return lines
		}
		total += d
	}
	if total < 0.5 {
		return lines
	}
	if len(dash)%2 == 1 {
		dash = append(slices.Clip(dash), dash...)
	}
	var out []line
	for _, l := range lines {
		p := l.p
		if l.closed {
			p = append(slices.Clip(p), p[0])
		}
		i, left := 0, dash[0]
		on := polygon{p[0]}
		for k := 1; k < len(p); k++ {
			from, to := p[k-1], p[k]
			for {
				length := size(to.minus(from))
				if length <= left {
					left -= length
					on = append(on, to)
					break
				}
				from = from.to(to, left/length)
				if i%2 == 0 {
					out = append(out, line{p: append(on, from)})
				}
				i = (i + 1) % len(dash)
				left = dash[i]
				on = polygon{from}
			}
		}
		if i%2 == 0 {
			out = append(out, line{p: on})
		}
	}
	return out
}

// stroked is the outline of lines of width w with round caps and joins, each as polygons to fill together.
func stroked(lines []line, w float64) []polygon {
	r := w / 2
	var out []polygon
	for _, l := range lines {
		p := distinct(l.p, l.closed)
		if len(p) == 1 {
			out = append(out, arcAround(nil, p[0], r, 0, 2*math.Pi))
			continue
		}
		back := make(polygon, len(p))
		for i := range p {
			back[len(p)-1-i] = p[i]
		}
		if l.closed && len(p) > 2 {
			out = append(out, side(nil, p, r, true), side(nil, back, r, true))
			continue
		}
		out = append(out, side(side(nil, p, r, false), back, r, false))
	}
	return out
}

func distinct(p polygon, closed bool) polygon {
	out := p[:1:1]
	for _, q := range p[1:] {
		if size(q.minus(out[len(out)-1])) > 1e-3 {
			out = append(out, q)
		}
	}
	for closed && len(out) > 1 && size(out[0].minus(out[len(out)-1])) <= 1e-3 {
		out = out[:len(out)-1]
	}
	return out
}

func arcAround(out polygon, c point, r, from, turn float64) polygon {
	n := max(int(math.Ceil(math.Abs(turn)*math.Sqrt(max(r, 0.25))*2.2)), 1)
	for i := 0; i <= n; i++ {
		s, k := math.Sincos(from + turn*float64(i)/float64(n))
		out = append(out, point{c.x + r*k, c.y + r*s})
	}
	return out
}

// side is the edge of a stroke on one side of p. An open one ends with half a circle around the last point.
func side(out, p polygon, r float64, closed bool) polygon {
	n := len(p)
	segments := n - 1
	if closed {
		segments = n
	}
	angle := func(i int) float64 {
		d := p[(i+1)%n].minus(p[i%n])
		return math.Atan2(d.y, d.x)
	}
	for i := range segments {
		a := angle(i)
		normal := a - math.Pi/2
		s, c := math.Sincos(normal)
		off := point{r * c, r * s}
		out = append(out, p[i].plus(off), p[(i+1)%n].plus(off))
		if i == segments-1 && !closed {
			return arcAround(out, p[n-1], r, normal, math.Pi)
		}
		turn := math.Remainder(angle((i+1)%n)-a, 2*math.Pi)
		if turn > 0 {
			out = arcAround(out, p[(i+1)%n], r, normal, turn)
		} else if turn < 0 {
			out = append(out, p[(i+1)%n])
		}
	}
	return out
}

func roundRect(x, y, w, h, r float64) polygon {
	r = max(min(r, w/2, h/2), 0)
	if r == 0 {
		return polygon{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}
	}
	var out polygon
	out = arcAround(out, point{x + r, y + r}, r, math.Pi, math.Pi/2)
	out = arcAround(out, point{x + w - r, y + r}, r, -math.Pi/2, math.Pi/2)
	out = arcAround(out, point{x + w - r, y + h - r}, r, 0, math.Pi/2)
	return arcAround(out, point{x + r, y + h - r}, r, math.Pi/2, math.Pi/2)
}

// squircle is a rectangle with the corners of CSS superellipse(2), the kit's card.
func squircle(w, h, r float64) polygon {
	r = max(min(r, w/2, h/2), 0)
	const n = 48
	var out polygon
	corner := func(c point, from float64) {
		for i := 0; i <= n; i++ {
			s, k := math.Sincos(from + math.Pi/2*float64(i)/n)
			bend := func(v float64) float64 { return math.Copysign(math.Sqrt(math.Abs(v)), v) }
			out = append(out, point{c.x + r*bend(k), c.y + r*bend(s)})
		}
	}
	corner(point{r, r}, math.Pi)
	corner(point{w - r, r}, -math.Pi/2)
	corner(point{w - r, h - r}, 0)
	corner(point{r, h - r}, math.Pi/2)
	return out
}

func bounds(ps []polygon) image.Rectangle {
	lo, hi := point{math.Inf(1), math.Inf(1)}, point{math.Inf(-1), math.Inf(-1)}
	for _, p := range ps {
		for _, q := range p {
			lo = point{min(lo.x, q.x), min(lo.y, q.y)}
			hi = point{max(hi.x, q.x), max(hi.y, q.y)}
		}
	}
	const far = 1 << 20
	if !(lo.x <= hi.x) || !(lo.y <= hi.y) {
		return image.Rectangle{}
	}
	at := func(v float64) int { return int(min(max(v, -far), far)) }
	return image.Rect(at(math.Floor(lo.x)), at(math.Floor(lo.y)), at(math.Ceil(hi.x)), at(math.Ceil(hi.y)))
}
