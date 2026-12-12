package imgmatch

import (
	"encoding/binary"
	"errors"
	"image"
	"math"
	"math/bits"
	"slices"
)

const (
	CropSide      = 64
	CandidateSide = 256
	MinScore      = 0.9
	MinCoverage   = 0.5
	MaxDistance   = 16
	minContrast   = 6
	minGain       = 1e-3
	maxWindows    = 8
)

var ErrHashes = errors.New("imgmatch: malformed hashes")

var aspects = []float64{1, 4.0 / 3, 3.0 / 4, 16.0 / 9, 9.0 / 16, 2, 0.5}

type Grey struct {
	W, H int
	Pix  []float32
}

func (g Grey) at(x, y int) float32 { return g.Pix[y*g.W+x] }

func (g Grey) sample(x, y float64) float32 {
	x = min(max(x-0.5, 0), float64(g.W-1))
	y = min(max(y-0.5, 0), float64(g.H-1))
	x0, y0 := int(x), int(y)
	x1, y1 := min(x0+1, g.W-1), min(y0+1, g.H-1)
	fx, fy := float32(x-float64(x0)), float32(y-float64(y0))
	top := g.at(x0, y0)*(1-fx) + g.at(x1, y0)*fx
	bot := g.at(x0, y1)*(1-fx) + g.at(x1, y1)*fx
	return top*(1-fy) + bot*fy
}

func Thumb(img image.Image, side int) Grey {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || side <= 0 {
		return Grey{}
	}
	w, h := sw, sh
	if max(sw, sh) > side {
		if sw >= sh {
			w, h = side, max(1, int(math.Round(float64(sh)*float64(side)/float64(sw))))
		} else {
			w, h = max(1, int(math.Round(float64(sw)*float64(side)/float64(sh)))), side
		}
	}
	sum := make([]float32, w*h)
	cnt := make([]float32, w*h)
	col := make([]int, sw)
	for x := range sw {
		col[x] = x * w / sw
	}
	row := func(y int, lum func(x int) float32) {
		base := (y * h / sh) * w
		for x := range sw {
			i := base + col[x]
			sum[i] += lum(x)
			cnt[i]++
		}
	}
	switch m := img.(type) {
	case *image.YCbCr:
		for y := range sh {
			off := (b.Min.Y+y-m.Rect.Min.Y)*m.YStride + b.Min.X - m.Rect.Min.X
			ys := m.Y[off : off+sw]
			row(y, func(x int) float32 { return float32(ys[x]) })
		}
	case *image.Gray:
		for y := range sh {
			p := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			row(y, func(x int) float32 { return float32(p[x]) })
		}
	case *image.RGBA:
		for y := range sh {
			p := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			row(y, func(x int) float32 { return luma(p[4*x], p[4*x+1], p[4*x+2]) })
		}
	case *image.NRGBA:
		for y := range sh {
			p := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			row(y, func(x int) float32 {
				a := float32(p[4*x+3]) / 255
				return luma(p[4*x], p[4*x+1], p[4*x+2])*a + 255*(1-a)
			})
		}
	default:
		for y := range sh {
			row(y, func(x int) float32 {
				r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				return luma(uint8(r>>8), uint8(g>>8), uint8(bl>>8))
			})
		}
	}
	for i := range sum {
		if cnt[i] > 0 {
			sum[i] /= cnt[i]
		}
	}
	return Grey{W: w, H: h, Pix: sum}
}

func luma(r, g, b uint8) float32 { return 0.299*float32(r) + 0.587*float32(g) + 0.114*float32(b) }

type Rect struct{ X0, Y0, X1, Y1 float64 }

var whole = Rect{0, 0, 1, 1}

func (g Grey) dhash(r Rect) uint64 {
	var v [8][9]float32
	for y := range 8 {
		for x := range 9 {
			fx := r.X0 + (float64(x)+0.5)/9*(r.X1-r.X0)
			fy := r.Y0 + (float64(y)+0.5)/8*(r.Y1-r.Y0)
			v[y][x] = g.sample(fx*float64(g.W), fy*float64(g.H))
		}
	}
	var h uint64
	for y := range 8 {
		for x := range 8 {
			h <<= 1
			if v[y][x] < v[y][x+1] {
				h |= 1
			}
		}
	}
	return h
}

func centre(img, a float64) Rect {
	if a > img {
		h := img / a
		return Rect{0, (1 - h) / 2, 1, (1 + h) / 2}
	}
	w := a / img
	return Rect{(1 - w) / 2, 0, (1 + w) / 2, 1}
}

type Window struct {
	Aspect float64
	Hash   uint64
}

func Hashes(g Grey, w, h int) []Window {
	if g.W == 0 || w <= 0 || h <= 0 {
		return nil
	}
	own := float64(w) / float64(h)
	out := []Window{{0, g.dhash(whole)}}
	for _, a := range aspects {
		if math.Abs(math.Log(a/own)) < 0.05 {
			continue
		}
		out = append(out, Window{a, g.dhash(centre(own, a))})
	}
	return out
}

func EncodeHashes(ws []Window) []byte {
	ws = ws[:min(len(ws), maxWindows)]
	b := make([]byte, 0, 1+10*len(ws))
	b = append(b, byte(len(ws)))
	for _, w := range ws {
		b = binary.BigEndian.AppendUint16(b, uint16(math.Round(w.Aspect*1000)))
		b = binary.BigEndian.AppendUint64(b, w.Hash)
	}
	return b
}

func DecodeHashes(b []byte) ([]Window, error) {
	if len(b) == 0 || int(b[0]) > maxWindows || len(b) != 1+10*int(b[0]) {
		return nil, ErrHashes
	}
	out := make([]Window, b[0])
	for i := range out {
		p := b[1+10*i:]
		out[i] = Window{float64(binary.BigEndian.Uint16(p)) / 1000, binary.BigEndian.Uint64(p[2:])}
	}
	return out, nil
}

type Query struct {
	grey   Grey
	aspect float64
	full   uint64
	box    Rect
	boxed  bool
	inner  uint64
}

func NewQuery(crop image.Image, w, h int) (Query, bool) {
	g := Thumb(crop, CropSide)
	if g.W < 8 || g.H < 8 || w <= 0 || h <= 0 || contrast(g.Pix) < minContrast {
		return Query{}, false
	}
	q := Query{grey: g, aspect: float64(w) / float64(h), full: g.dhash(whole)}
	if box, ok := content(g); ok {
		q.box, q.boxed = box, true
		q.inner = g.dhash(box)
	}
	return q, true
}

func contrast(p []float32) float64 {
	var s, ss float64
	for _, v := range p {
		s += float64(v)
		ss += float64(v) * float64(v)
	}
	n := float64(len(p))
	return math.Sqrt(max(ss/n-(s/n)*(s/n), 0))
}

func content(g Grey) (Rect, bool) {
	edge := g.at(0, 0)
	flat := func(vals func(i int) float32, n int) bool {
		for i := range n {
			if d := vals(i) - edge; d > 6 || d < -6 {
				return false
			}
		}
		return true
	}
	x0, x1, y0, y1 := 0, g.W, 0, g.H
	for x0 < x1-4 && flat(func(i int) float32 { return g.at(x0, i) }, g.H) {
		x0++
	}
	for x1-1 > x0+4 && flat(func(i int) float32 { return g.at(x1-1, i) }, g.H) {
		x1--
	}
	for y0 < y1-4 && flat(func(i int) float32 { return g.at(i, y0) }, g.W) {
		y0++
	}
	for y1-1 > y0+4 && flat(func(i int) float32 { return g.at(i, y1-1) }, g.W) {
		y1--
	}
	if x0 == 0 && y0 == 0 && x1 == g.W && y1 == g.H {
		return Rect{}, false
	}
	return Rect{float64(x0) / float64(g.W), float64(y0) / float64(g.H), float64(x1) / float64(g.W), float64(y1) / float64(g.H)}, true
}

func (q Query) Distance(ws []Window) int {
	best := 65
	for _, win := range ws {
		switch {
		case win.Aspect == 0:
			best = min(best, bits.OnesCount64(q.full^win.Hash))
			if q.boxed {
				best = min(best, bits.OnesCount64(q.inner^win.Hash))
			}
		case math.Abs(math.Log(win.Aspect/q.aspect)) < 0.12:
			best = min(best, bits.OnesCount64(q.full^win.Hash))
		}
	}
	return best
}

func Plausible(w, h, cw, ch int) bool {
	if w < 16 || h < 16 || cw <= 0 || ch <= 0 {
		return false
	}
	ratio := (float64(w) / float64(h)) / (float64(cw) / float64(ch))
	if ratio > 4 || ratio < 0.25 {
		return false
	}
	return w*h > cw*ch
}

type Match struct {
	Score  float64
	Region image.Rectangle
}

type mapping struct{ ox, oy, sx, sy float64 }

func (q Query) Verify(cand image.Image) (Match, bool) {
	b := cand.Bounds()
	W, H := b.Dx(), b.Dy()
	if W <= 0 || H <= 0 {
		return Match{}, false
	}
	g := Thumb(cand, CandidateSide)
	cw, ch := float64(q.grey.W), float64(q.grey.H)
	own := float64(W) / float64(H)
	starts := []mapping{{0, 0, 1 / cw, 1 / ch}}
	c := centre(own, q.aspect)
	starts = append(starts, mapping{c.X0, c.Y0, (c.X1 - c.X0) / cw, (c.Y1 - c.Y0) / ch})
	if q.boxed {
		bw, bh := (q.box.X1-q.box.X0)*cw, (q.box.Y1-q.box.Y0)*ch
		sx, sy := 1/bw, 1/bh
		starts = append(starts, mapping{-q.box.X0 * cw * sx, -q.box.Y0 * ch * sy, sx, sy})
	}
	best, bestM := -1.0, mapping{}
	for _, m := range starts {
		for _, step := range []float64{0.04, 0.015} {
			m2, s := q.refine(g, m, step)
			if s > best+minGain {
				best, bestM = s, m2
			}
			m = m2
		}
	}
	if best < MinScore {
		return Match{Score: best}, false
	}
	r := image.Rect(
		int(math.Floor(bestM.ox*float64(W))), int(math.Floor(bestM.oy*float64(H))),
		int(math.Ceil((bestM.ox+cw*bestM.sx)*float64(W))), int(math.Ceil((bestM.oy+ch*bestM.sy)*float64(H))),
	).Intersect(image.Rect(0, 0, W, H)).Add(b.Min)
	if r.Empty() {
		return Match{Score: best}, false
	}
	return Match{Score: best, Region: r}, true
}

func (q Query) refine(g Grey, m mapping, step float64) (mapping, float64) {
	best, bestM := q.ncc(g, m), m
	steps := []float64{-2, -1, 0, 1, 2}
	cw, ch := float64(q.grey.W), float64(q.grey.H)
	for _, k := range steps {
		scale := 1 + k*step
		sx, sy := m.sx*scale, m.sy*scale
		cx, cy := m.ox+cw*m.sx/2, m.oy+ch*m.sy/2
		for _, dy := range steps {
			for _, dx := range steps {
				t := mapping{cx - cw*sx/2 + dx*step*cw*sx, cy - ch*sy/2 + dy*step*ch*sy, sx, sy}
				if s := q.ncc(g, t); s > best+minGain {
					best, bestM = s, t
				}
			}
		}
	}
	return bestM, best
}

func (q Query) ncc(g Grey, m mapping) float64 {
	var n, sa, sb, saa, sbb, sab float64
	gw, gh := float64(g.W), float64(g.H)
	for v := range q.grey.H {
		y := m.oy + (float64(v)+0.5)*m.sy
		if y < 0 || y >= 1 {
			continue
		}
		for u := range q.grey.W {
			x := m.ox + (float64(u)+0.5)*m.sx
			if x < 0 || x >= 1 {
				continue
			}
			a := float64(q.grey.at(u, v))
			c := float64(g.sample(x*gw, y*gh))
			n++
			sa += a
			sb += c
			saa += a * a
			sbb += c * c
			sab += a * c
		}
	}
	if n < MinCoverage*float64(len(q.grey.Pix)) {
		return -1
	}
	va, vb := saa-sa*sa/n, sbb-sb*sb/n
	if va <= 0 || vb <= 0 {
		return -1
	}
	return (sab - sa*sb/n) / math.Sqrt(va*vb)
}

func Rank(dist []int, pixels []int, k int) []int {
	var idx []int
	for i, d := range dist {
		if d <= MaxDistance {
			idx = append(idx, i)
		}
	}
	slices.SortStableFunc(idx, func(a, b int) int {
		if dist[a] != dist[b] {
			return dist[a] - dist[b]
		}
		return pixels[b] - pixels[a]
	})
	return idx[:min(len(idx), k)]
}
