package widgetimage

import (
	"bytes"
	_ "embed"
	"errors"
	"strings"
	"unicode"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/segmenter"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

//go:embed fonts/Geist.ttf
var geistTTF []byte

//go:embed fonts/NotoEmoji.ttf
var emojiTTF []byte

//go:embed fonts/DroidSansFallbackFull.ttf
var wideTTF []byte

//go:embed fonts/NanumGothic-Regular.ttf
var hangulTTF []byte

const maxText = 4096

type family int

const (
	familyGeist family = iota
	familyEmoji
	familyWide
	familyHangul
)

func (f family) weights() bool { return f == familyGeist || f == familyEmoji }

type faceKey struct {
	family family
	weight int
}

// fonts are read once a renderer needs them: most widgets never need the two large ones.
type fonts struct {
	files  map[family]*font.Font
	faces  map[faceKey]*font.Face
	shaper shaping.HarfbuzzShaper
	split  segmenter.Segmenter
}

func newFonts() *fonts {
	return &fonts{files: map[family]*font.Font{}, faces: map[faceKey]*font.Face{}}
}

func (f *fonts) face(k faceKey) (*font.Face, error) {
	if !k.family.weights() {
		k.weight = 400
	}
	if have := f.faces[k]; have != nil {
		return have, nil
	}
	file := f.files[k.family]
	if file == nil {
		read, err := font.ParseTTF(bytes.NewReader(map[family][]byte{familyGeist: geistTTF, familyEmoji: emojiTTF, familyWide: wideTTF, familyHangul: hangulTTF}[k.family]))
		if err != nil {
			return nil, errors.New("widgetimage: a font of the server cannot be read")
		}
		file = read.Font
		f.files[k.family] = file
	}
	face := font.NewFace(file)
	if k.family.weights() {
		face.SetVariations([]font.Variation{{Tag: opentype.MustNewTag("wght"), Value: float32(k.weight)}})
	}
	f.faces[k] = face
	return face, nil
}

// style is how a text looks, in pixels of the picture.
type style struct {
	size, track float64
	weight      int
	tabular     bool
}

type glyph struct {
	face *font.Face
	id   font.GID
	x, y float64
	em   float64
	bold bool
}

type words struct {
	glyphs []glyph
	w      float64
}

func joins(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Me) || r == 0x200d || r >= 0xfe00 && r <= 0xfe0f || r >= 0x1f3fb && r <= 0x1f3ff || r >= 0xe0020 && r <= 0xe007f
}

func (f *fonts) familyOf(text []rune, i int) family {
	r := text[i]
	picture := i+1 < len(text) && text[i+1] == 0xfe0f
	for _, fam := range []family{familyGeist, familyEmoji, familyWide, familyHangul} {
		if fam == familyGeist && picture || fam == familyWide && unicode.Is(unicode.Hangul, r) {
			continue
		}
		face, err := f.face(faceKey{fam, 400})
		if err != nil {
			continue
		}
		if g, ok := face.NominalGlyph(r); ok && g != 0 {
			return fam
		}
	}
	return familyGeist
}

// shape lays text out on one line, each character in the first font that has it.
func (f *fonts) shape(text []rune, s style) words {
	var out words
	for from := 0; from < len(text); {
		fam := f.familyOf(text, from)
		to := from + 1
		for to < len(text) && (joins(text[to]) || f.familyOf(text, to) == fam) {
			to++
		}
		face, err := f.face(faceKey{fam, s.weight})
		if err != nil {
			from = to
			continue
		}
		in := shaping.Input{
			Text: text, RunStart: from, RunEnd: to, Direction: di.DirectionLTR, Face: face,
			Size: fixed.Int26_6(s.size * 64), Script: language.LookupScript(text[from]), Language: "en",
		}
		if s.tabular {
			in.FontFeatures = []shaping.FontFeature{{Tag: opentype.MustNewTag("tnum"), Value: 1}}
		}
		last := -1
		for _, g := range f.shaper.ShapeNoExtents(in).Glyphs {
			if last >= 0 && g.TextIndex() != last {
				out.w += s.track
			}
			last = g.TextIndex()
			out.glyphs = append(out.glyphs, glyph{
				face: face, id: g.GlyphID, x: out.w + float64(g.XOffset)/64, y: -float64(g.YOffset) / 64,
				em: s.size, bold: !fam.weights() && s.weight >= 600,
			})
			out.w += float64(g.Advance) / 64
		}
		if last >= 0 {
			out.w += s.track
		}
		from = to
	}
	return out
}

// layout breaks text as the panel does: at spaces, inside a word that has no room, and with dots at the end of the last
// line when something is left.
func (f *fonts) layout(value string, s style, room float64, lines int) []words {
	text := []rune(strings.Join(strings.Fields(visible(value)), " "))
	if len(text) == 0 {
		return nil
	}
	if len(text) > maxText {
		text = text[:maxText]
	}
	fits := func(part []rune) bool { return f.shape(trimmed(part), s).w-s.track <= room+0.5 }
	var out []words
	for len(text) > 0 {
		if fits(text) {
			return append(out, f.shape(trimmed(text), s))
		}
		if len(out) == lines-1 {
			return append(out, f.dotted(text, s, room))
		}
		n := f.breakAt(text, s, room)
		out = append(out, f.shape(trimmed(text[:n]), s))
		text = text[n:]
	}
	return out
}

func trimmed(part []rune) []rune {
	for len(part) > 0 && part[len(part)-1] == ' ' {
		part = part[:len(part)-1]
	}
	return part
}

func visible(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\ufffd"))
}

func (f *fonts) breakAt(text []rune, s style, room float64) int {
	f.split.Init(text)
	at := 0
	for it := f.split.LineIterator(); it.Next(); {
		l := it.Line()
		end := l.Offset + len(l.Text)
		if f.shape(trimmed(text[:end]), s).w-s.track > room+0.5 {
			break
		}
		at = end
	}
	if at > 0 {
		return at
	}
	return max(f.most(text, s, room), 1)
}

// most is how many characters fit, never cutting one that is made of several.
func (f *fonts) most(text []rune, s style, room float64) int {
	f.split.Init(text)
	at := 0
	for it := f.split.GraphemeIterator(); it.Next(); {
		g := it.Grapheme()
		end := g.Offset + len(g.Text)
		if f.shape(text[:end], s).w-s.track > room {
			break
		}
		at = end
	}
	return at
}

func (f *fonts) dotted(text []rune, s style, room float64) words {
	dots := f.shape([]rune{'…'}, s)
	n := f.most(text, s, room-dots.w)
	return f.shape(append(append([]rune{}, trimmed(text[:n])...), '…'), s)
}

// baseline is where the first line stands in its line box, by Geist's own height as in the panel.
func (f *fonts) baseline(size, line float64) float64 {
	face, err := f.face(faceKey{familyGeist, 400})
	if err != nil {
		return line * 0.75
	}
	e, _ := face.FontHExtents()
	k := size / float64(face.Upem())
	up, down := float64(e.Ascender)*k, -float64(e.Descender)*k
	return (line-up-down)/2 + up
}

func (g glyph) lines(x, y float64) []line {
	outline, ok := g.face.GlyphDataOutline(g.id)
	if !ok {
		return nil
	}
	k := g.em / float64(g.face.Upem())
	t := newTracer(matrix{a: k, d: -k, e: x + g.x, f: y + g.y})
	for _, s := range outline.Segments {
		p := func(i int) point { return point{float64(s.Args[i].X), float64(s.Args[i].Y)} }
		switch s.Op {
		case opentype.SegmentOpMoveTo:
			t.move(p(0))
		case opentype.SegmentOpLineTo:
			t.line(p(0))
		case opentype.SegmentOpQuadTo:
			t.quad(p(0), p(1))
		case opentype.SegmentOpCubeTo:
			t.cubic(p(0), p(1), p(2))
		}
	}
	return t.lines
}
