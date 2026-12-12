package imgmatch

import (
	"cmp"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"math"
	"math/bits"
	"slices"
)

const (
	Version       = 1
	CropSide      = 64
	MidSide       = 32
	CandidateSide = 256
	MinScore      = 0.78
	MinCoverage   = 0.5
	Tolerance     = 16
	MaxDistance   = 16
	minContrast   = 6
	minGain       = 1e-3
	maxWindows    = 8
	fitRounds     = 3
	minAlpha      = 0.6
	maxAlpha      = 1.6
	sweepLow      = 0.8
	sweepHigh     = 1.6
	sweepRatio    = 1.1
	sweepScales   = 16
	sweepStep     = 0.125
	sweepSteps    = 16
	seedsKept     = 3
	seedOverlap   = 0.7
	climbMoves    = 6
	midTolerance  = 24
	straddle      = 8
	unexplained   = 2
	MaxHypotheses = 8 + sweepScales*(sweepSteps+1)*(sweepSteps+1)
)

var (
	midSteps  = []float64{0.04, 0.02}
	fineSteps = []float64{0.01, 0.005}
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
			row(y, func(x int) float32 {
				w := 255 - p[4*x+3]
				return luma(p[4*x]+w, p[4*x+1]+w, p[4*x+2]+w)
			})
		}
	case *image.NRGBA:
		for y := range sh {
			p := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			row(y, func(x int) float32 {
				a := float32(p[4*x+3]) / 255
				return luma(p[4*x], p[4*x+1], p[4*x+2])*a + 255*(1-a)
			})
		}
	case *image.Paletted:
		lum := make([]float32, len(m.Palette))
		for i, c := range m.Palette {
			lum[i] = overWhite(c)
		}
		for y := range sh {
			p := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			row(y, func(x int) float32 {
				if int(p[x]) < len(lum) {
					return lum[p[x]]
				}
				return 255
			})
		}
	default:
		for y := range sh {
			row(y, func(x int) float32 { return overWhite(img.At(b.Min.X+x, b.Min.Y+y)) })
		}
	}
	for i := range sum {
		if cnt[i] > 0 {
			sum[i] /= cnt[i]
		}
	}
	return Grey{W: w, H: h, Pix: sum}
}

func overWhite(c color.Color) float32 {
	r, g, b, a := c.RGBA()
	w := 0xffff - a
	return luma(uint8((r+w)>>8), uint8((g+w)>>8), uint8((b+w)>>8))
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
	mid    Grey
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
	q := Query{grey: g, mid: Thumb(crop, MidSide), aspect: float64(w) / float64(h), full: g.dhash(whole)}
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
	Share  float64
	Detail float64
	Region image.Rectangle
}

type mapping struct{ x, y, w, h float64 }

func (m mapping) around(k, dx, dy, step float64) mapping {
	w, h := m.w*(1+k*step), m.h*(1+k*step)
	return mapping{m.x + (m.w-w)/2 + dx*step*w, m.y + (m.h-h)/2 + dy*step*h, w, h}
}

func (q Query) Verify(cand image.Image) (Match, bool) {
	b := cand.Bounds()
	W, H := b.Dx(), b.Dy()
	if W <= 0 || H <= 0 {
		return Match{}, false
	}
	own := float64(W) / float64(H)
	fine := newScorer(q.grey, Thumb(cand, CandidateSide), Tolerance)
	mid := fine.with(q.mid, midTolerance)
	best, bestM := fit{score: -1}, mapping{}
	for _, m := range q.seeds(mid, own) {
		f := mid.eval(m)
		for _, step := range midSteps {
			m, f = mid.climb(m, f, step)
		}
		f = fine.eval(m)
		for _, step := range fineSteps {
			m, f = fine.climb(m, f, step)
		}
		if f = fine.judge(m); f.score > best.score+minGain {
			best, bestM = f, m
		}
	}
	got := Match{Score: max(best.score, 0), Share: best.share, Detail: best.detail}
	if best.score < MinScore {
		return got, false
	}
	got.Region = image.Rect(
		int(math.Floor(bestM.x*float64(W))), int(math.Floor(bestM.y*float64(H))),
		int(math.Ceil((bestM.x+bestM.w)*float64(W))), int(math.Ceil((bestM.y+bestM.h)*float64(H))),
	).Intersect(image.Rect(0, 0, W, H)).Add(b.Min)
	if got.Region.Empty() {
		return got, false
	}
	return got, true
}

func (q Query) hypotheses(own float64) []mapping {
	r := own / q.aspect
	hyps := []mapping{{0, 0, 1, 1}}
	if q.boxed {
		w, h := 1/(q.box.X1-q.box.X0), 1/(q.box.Y1-q.box.Y0)
		hyps = append(hyps, mapping{-q.box.X0 * w, -q.box.Y0 * h, w, h})
	}
	for _, k := range []float64{min(1, r), max(1, r)} {
		w, h := 1/k, r/k
		for _, at := range []float64{0, 0.5, 1} {
			hyps = append(hyps, mapping{(1 - w) * at, (1 - h) * at, w, h})
		}
	}
	lo, hi := sweepLow*min(1, r), sweepHigh*max(1, r)
	ratio := max(sweepRatio, math.Pow(hi/lo, 1/float64(sweepScales-1)))
	for k := lo; k <= hi*1.0001; k *= ratio {
		pw, ph := k, k/r
		for _, py := range steps(0.5-ph, 0.5) {
			for _, px := range steps(0.5-pw, 0.5) {
				hyps = append(hyps, mapping{-px / pw, -py / ph, 1 / pw, 1 / ph})
			}
		}
	}
	return hyps
}

func (q Query) seeds(s *scorer, own float64) []mapping {
	hyps := q.hypotheses(own)
	type hit struct {
		m mapping
		f fit
	}
	hits := make([]hit, 0, len(hyps))
	for _, m := range hyps {
		if f := s.eval(m); f.score > 0 {
			hits = append(hits, hit{m, f})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(math.Round(b.f.score/minGain), math.Round(a.f.score/minGain)) })
	var out []mapping
	for _, h := range hits {
		if len(out) == seedsKept {
			break
		}
		if !slices.ContainsFunc(out, func(o mapping) bool { return overlap(o, h.m) > seedOverlap }) {
			out = append(out, h.m)
		}
	}
	return out
}

func steps(from, to float64) []float64 {
	n := min(sweepSteps, int(math.Ceil((to-from)/sweepStep)))
	out := make([]float64, 0, n+1)
	for i := range n + 1 {
		out = append(out, from+(to-from)*float64(i)/float64(max(n, 1)))
	}
	return out
}

func overlap(a, b mapping) float64 {
	iw := min(a.x+a.w, b.x+b.w) - max(a.x, b.x)
	ih := min(a.y+a.h, b.y+b.h) - max(a.y, b.y)
	if iw <= 0 || ih <= 0 {
		return 0
	}
	in := iw * ih
	return in / (a.w*a.h + b.w*b.h - in)
}

func (s *scorer) climb(m mapping, f fit, step float64) (mapping, fit) {
	unit := []float64{-1, 0, 1}
	for range climbMoves {
		best, bestM := f, m
		for _, k := range unit {
			for _, dy := range unit {
				for _, dx := range unit {
					if k == 0 && dx == 0 && dy == 0 {
						continue
					}
					t := m.around(k, dx, dy, step)
					if g := s.eval(t); g.score > best.score+minGain {
						best, bestM = g, t
					}
				}
			}
		}
		if bestM == m {
			break
		}
		m, f = bestM, best
	}
	return m, f
}

type sat struct {
	w int
	s []float64
}

func newSat(g Grey) sat {
	w, h := g.W+1, g.H+1
	s := make([]float64, w*h)
	for y := 1; y < h; y++ {
		var row float64
		for x := 1; x < w; x++ {
			row += float64(g.at(x-1, y-1))
			s[y*w+x] = s[(y-1)*w+x] + row
		}
	}
	return sat{w, s}
}

type edge struct {
	i int
	f float64
}

func edgeAt(v float64, n int) edge {
	v = min(max(v, 0), float64(n))
	i := min(int(v), n-1)
	return edge{i, v - float64(i)}
}

func (t sat) at(x, y edge) float64 {
	p := t.s[y.i*t.w+x.i:]
	q := t.s[(y.i+1)*t.w+x.i:]
	top := p[0] + (p[1]-p[0])*x.f
	bot := q[0] + (q[1]-q[0])*x.f
	return top + (bot-top)*y.f
}

type span struct {
	lo, hi edge
	size   float64
	u      int
}

type scorer struct {
	tol        float64
	q          Grey
	t          sat
	gw, gh     int
	a, c       []float64
	in         []bool
	cols, rows []span
}

func newScorer(q, g Grey, tol float64) *scorer {
	s := &scorer{t: newSat(g), gw: g.W, gh: g.H}
	return s.with(q, tol)
}

func (s *scorer) with(q Grey, tol float64) *scorer {
	n := len(q.Pix)
	return &scorer{
		tol: tol, q: q, t: s.t, gw: s.gw, gh: s.gh,
		a: make([]float64, 0, n), c: make([]float64, 0, n), in: make([]bool, n),
		cols: make([]span, 0, q.W), rows: make([]span, 0, q.H),
	}
}

func spans(out []span, n int, from, size float64, cells int) []span {
	out = out[:0]
	half := max(size*float64(cells), 1) / 2
	for u := range n {
		p := from + (float64(u)+0.5)*size
		if p < 0 || p >= 1 {
			continue
		}
		c := p * float64(cells)
		lo, hi := edgeAt(c-half, cells), edgeAt(c+half, cells)
		w := float64(hi.i-lo.i) + hi.f - lo.f
		if w <= 1e-9 {
			continue
		}
		out = append(out, span{lo, hi, w, u})
	}
	return out
}

type fit struct{ score, share, detail, r, alpha, mean, total, kept float64 }

func (s *scorer) eval(m mapping) fit {
	s.cols = spans(s.cols, s.q.W, m.x, m.w/float64(s.q.W), s.gw)
	s.rows = spans(s.rows, s.q.H, m.y, m.h/float64(s.q.H), s.gh)
	n := len(s.cols) * len(s.rows)
	if n < 2 || float64(n) < MinCoverage*float64(len(s.q.Pix)) {
		return fit{score: -1}
	}
	a, c := s.a[:0], s.c[:0]
	for _, r := range s.rows {
		for _, col := range s.cols {
			a = append(a, float64(s.q.Pix[r.u*s.q.W+col.u]))
			sum := s.t.at(col.hi, r.hi) - s.t.at(col.lo, r.hi) - s.t.at(col.hi, r.lo) + s.t.at(col.lo, r.lo)
			c = append(c, sum/(col.size*r.size))
		}
	}
	s.a, s.c = a, c
	in := s.in[:n]
	for i := range in {
		in[i] = true
	}
	alpha, beta, _, ok := regress(a, c, in)
	if !ok {
		return fit{score: -1}
	}
	for range fitRounds {
		alpha = min(max(alpha, minAlpha), maxAlpha)
		for i := range in {
			d := a[i] - alpha*c[i] - beta
			in[i] = d <= s.tol && d >= -s.tol
		}
		if alpha, beta, _, ok = regress(a, c, in); !ok {
			return fit{score: 0}
		}
	}
	_, _, r, _ := regress(a, c, in)
	var mean float64
	for _, v := range c {
		mean += v
	}
	mean /= float64(n)
	var total, kept float64
	inliers := 0
	for i, v := range c {
		d := (v - mean) * (v - mean)
		total += d
		if in[i] {
			kept += d
			inliers++
		}
	}
	f := fit{share: float64(inliers) / float64(n), detail: kept / max(total, 1e-9), r: r, alpha: alpha, mean: mean, total: total, kept: kept}
	f.score = min(f.share, f.detail) * max(r, 0)
	return f
}

const (
	uncovered = iota
	inlier
	outlier
	foreign
)

func (s *scorer) judge(m mapping) fit {
	f := s.eval(m)
	if f.score <= 0 {
		return f
	}
	W, H := s.q.W, s.q.H
	kind := make([]uint8, W*H)
	diff := make([]float64, W*H)
	i := 0
	for _, r := range s.rows {
		for _, col := range s.cols {
			p := r.u*W + col.u
			kind[p] = outlier
			if s.in[i] {
				kind[p] = inlier
			}
			diff[p] = (s.c[i] - f.mean) * (s.c[i] - f.mean)
			i++
		}
	}
	level, gain := s.background(kind), min(max(f.alpha, minAlpha), maxAlpha)
	for p, k := range kind {
		if d := float64(s.q.Pix[p]) - level; k == uncovered && (d > s.tol || d < -s.tol) {
			kind[p] = foreign
			diff[p] = d * d / (gain * gain)
		}
	}
	type blob struct {
		over, size     int
		edge           bool
		x0, y0, x1, y1 int
	}
	id := make([]int, W*H)
	var blobs []blob
	var stack []int
	for p0, k := range kind {
		if id[p0] != 0 || k < outlier {
			continue
		}
		bl := blob{x0: W, y0: H}
		blobs = append(blobs, bl)
		n := len(blobs)
		id[p0] = n
		stack = append(stack[:0], p0)
		for len(stack) > 0 {
			p := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := p%W, p/W
			bl.size++
			if kind[p] == outlier {
				bl.over++
			}
			bl.x0, bl.y0, bl.x1, bl.y1 = min(bl.x0, x), min(bl.y0, y), max(bl.x1, x), max(bl.y1, y)
			if x == 0 || y == 0 || x == W-1 || y == H-1 {
				bl.edge = true
			}
			for _, q := range [4]int{p - 1, p + 1, p - W, p + W} {
				if q < 0 || q >= W*H || (q == p-1 || q == p+1) && q/W != y {
					continue
				}
				switch {
				case kind[q] == uncovered:
					bl.edge = true
				case kind[q] >= outlier && id[q] == 0:
					id[q] = n
					stack = append(stack, q)
				}
			}
		}
		blobs[n-1] = bl
	}
	overlay := func(x, y int) bool {
		for _, bl := range blobs {
			if bl.over < bl.size && bl.over*straddle >= bl.size && x >= bl.x0 && x <= bl.x1 && y >= bl.y0 && y <= bl.y1 {
				return true
			}
		}
		return false
	}
	var lost, extra float64
	var strays int
	for p, k := range kind {
		x, y := p%W, p/W
		switch {
		case k == foreign && !overlay(x, y):
			strays++
			extra += diff[p]
		case k == outlier && !blobs[id[p]-1].edge && x > 0 && y > 0 && x < W-1 && y < H-1 &&
			kind[p-1] >= outlier && kind[p+1] >= outlier && kind[p-W] >= outlier && kind[p+W] >= outlier:
			lost += diff[p]
		}
	}
	n := float64(len(s.rows) * len(s.cols))
	f.share = f.share * n / (n + float64(strays))
	f.detail = f.kept / max(f.total+unexplained*(lost+extra), 1e-9)
	f.score = min(f.share, f.detail) * max(f.r, 0)
	return f
}

func (s *scorer) background(kind []uint8) float64 {
	var hist [257]int
	for p, k := range kind {
		if k == uncovered {
			hist[int(min(max(s.q.Pix[p], 0), 255))+1]++
		}
	}
	for v := 1; v < len(hist); v++ {
		hist[v] += hist[v-1]
	}
	t := int(s.tol)
	best, level := -1, 255
	for v := range 256 {
		if c := hist[min(v+t, 255)+1] - hist[max(v-t, 0)]; c > best {
			best, level = c, v
		}
	}
	return float64(level)
}

func regress(a, c []float64, in []bool) (alpha, beta, r float64, ok bool) {
	var k, sa, sc, saa, scc, sac float64
	for i := range a {
		if !in[i] {
			continue
		}
		k++
		sa += a[i]
		sc += c[i]
		saa += a[i] * a[i]
		scc += c[i] * c[i]
		sac += a[i] * c[i]
	}
	if k < 2 {
		return 0, 0, 0, false
	}
	va, vc, cov := saa-sa*sa/k, scc-sc*sc/k, sac-sa*sc/k
	if va <= 1e-9 || vc <= 1e-9 {
		return 0, 0, 0, false
	}
	alpha = cov / vc
	return alpha, (sa - alpha*sc) / k, cov / math.Sqrt(va*vc), true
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
