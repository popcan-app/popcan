package skills

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/scripthost"
)

type HiddenError struct{ Problems []scripthost.Problem }

func (e *HiddenError) Error() string {
	p := e.Problems[0]
	return fmt.Sprintf("%s: %s:%d:%d: %s", ErrInvalid.Error(), p.File, p.Line, p.Column, p.Message)
}

func (e *HiddenError) Unwrap() error { return ErrInvalid }

var hiddenRunes = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x00ad, Hi: 0x00ad, Stride: 1},
		{Lo: 0x034f, Hi: 0x034f, Stride: 1},
		{Lo: 0x061c, Hi: 0x061c, Stride: 1},
		{Lo: 0x115f, Hi: 0x1160, Stride: 1},
		{Lo: 0x17b4, Hi: 0x17b5, Stride: 1},
		{Lo: 0x180b, Hi: 0x180f, Stride: 1},
		{Lo: 0x200b, Hi: 0x200b, Stride: 1},
		{Lo: 0x200e, Hi: 0x200f, Stride: 1},
		{Lo: 0x2028, Hi: 0x202e, Stride: 1},
		{Lo: 0x2060, Hi: 0x206f, Stride: 1},
		{Lo: 0x2800, Hi: 0x2800, Stride: 1},
		{Lo: 0x3164, Hi: 0x3164, Stride: 1},
		{Lo: 0xfe00, Hi: 0xfe0d, Stride: 1},
		{Lo: 0xfeff, Hi: 0xfeff, Stride: 1},
		{Lo: 0xffa0, Hi: 0xffa0, Stride: 1},
		{Lo: 0xfff0, Hi: 0xfffb, Stride: 1},
	},
	R32: []unicode.Range32{
		{Lo: 0x16fe4, Hi: 0x16fe4, Stride: 1},
		{Lo: 0x1bca0, Hi: 0x1bca3, Stride: 1},
		{Lo: 0x1d159, Hi: 0x1d159, Stride: 1},
		{Lo: 0x1d173, Hi: 0x1d17a, Stride: 1},
		{Lo: 0xe0000, Hi: 0xe0fff, Stride: 1},
	},
	LatinOffset: 1,
}

var joiningScripts = []*unicode.RangeTable{
	unicode.Arabic, unicode.Syriac, unicode.Mongolian, unicode.Nko,
	unicode.Devanagari, unicode.Bengali, unicode.Gurmukhi, unicode.Gujarati, unicode.Oriya, unicode.Tamil,
	unicode.Telugu, unicode.Kannada, unicode.Malayalam, unicode.Sinhala, unicode.Khmer, unicode.Myanmar, unicode.Tibetan,
	{R16: []unicode.Range16{{Lo: 0x064b, Hi: 0x0655, Stride: 1}, {Lo: 0x0670, Hi: 0x0670, Stride: 1}}},
}

var symbolsWithVariants = []rune{0x203c, 0x2049, 0x2194, 0x25fb, 0x25fc, 0x25fd, 0x25fe, 0x2934, 0x2935, 0x3030, 0x303d}

func pictograph(r rune) bool {
	return unicode.Is(unicode.So, r) && !unicode.Is(unicode.Other_ID_Start, r)
}

func hiddenRune(prev, r, next rune) bool {
	const (
		nonJoiner, joiner  = 0x200c, 0x200d
		textStyle, emoji   = 0xfe0e, 0xfe0f
		keycap             = 0x20e3
		lightSkin, darkest = 0x1f3fb, 0x1f3ff
		information        = 0x2139
	)
	switch r {
	case nonJoiner:
		return !unicode.In(prev, joiningScripts...)
	case joiner:
		afterEmoji := pictograph(prev) || prev == emoji || prev >= lightSkin && prev <= darkest
		return !unicode.In(prev, joiningScripts...) && (!afterEmoji || !pictograph(next))
	case textStyle, emoji:
		if prev >= '0' && prev <= '9' || prev == '#' || prev == '*' {
			return next != keycap
		}
		return !pictograph(prev) && !slices.Contains(symbolsWithVariants, prev) && (prev != information || r != emoji)
	}
	return unicode.Is(hiddenRunes, r)
}

func hiddenIn(files scripthost.Files) error {
	var out []scripthost.Problem
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if path.Ext(name) == ".json" {
			continue
		}
		out = append(out, hiddenInFile(name, files[name], scripthost.MaxProblems-len(out))...)
	}
	if len(out) == 0 {
		return nil
	}
	return &HiddenError{Problems: out}
}

func hiddenInFile(name, src string, limit int) []scripthost.Problem {
	var out []scripthost.Problem
	line, col := 1, 1
	var prev rune
	for i, r := range src {
		if len(out) >= limit {
			break
		}
		if r == '\n' || r == '\r' {
			if r == '\r' || prev != '\r' {
				line, col = line+1, 1
			}
			prev = r
			continue
		}
		if r >= utf8.RuneSelf && r != utf8.RuneError && (r != 0xfeff || i > 0) {
			next, _ := utf8.DecodeRuneInString(src[i+utf8.RuneLen(r):])
			if hiddenRune(prev, r, next) {
				out = append(out, scripthost.Problem{File: name, Line: line, Column: col, Severity: scripthost.SeverityError, Message: hiddenMessage(r)})
			}
		}
		col += utf16Len(r)
		prev = r
	}
	return out
}

func utf16Len(r rune) int {
	if r > 0xffff {
		return 2
	}
	return 1
}

func hiddenMessage(r rune) string {
	escape := fmt.Sprintf(`\u%04x`, r)
	if r > 0xffff {
		escape = fmt.Sprintf(`\u{%x}`, r)
	}
	return fmt.Sprintf("hidden character U+%04X: remove it or write it as %s", r, escape)
}
