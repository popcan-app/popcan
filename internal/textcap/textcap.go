package textcap

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func Clean(s string, maxRunes int) string {
	s = strings.ToValidUTF8(s, "�")
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n >= maxRunes {
			break
		}
		if r == '\n' || r == '\t' || (!unicode.IsControl(r) && !bidiControl(r)) {
			b.WriteRune(r)
			n++
		}
	}
	return strings.TrimSpace(b.String())
}

func Line(s string, maxRunes int) string {
	s = strings.Map(func(r rune) rune {
		if !unicode.IsSpace(r) && (unicode.IsControl(r) || bidiControl(r)) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "�"))
	return Clean(strings.Join(strings.Fields(s), " "), maxRunes)
}

func List(in []string, maxItems, maxRunes int) []string {
	out := make([]string, 0, min(len(in), maxItems))
	for _, s := range in {
		if len(out) == maxItems {
			break
		}
		if v := Line(s, maxRunes); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func Valid(s string, maxRunes int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= maxRunes && !strings.ContainsRune(s, 0)
}

func bidiControl(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069)
}

// Quote puts text of somebody else into a sentence of Popcan: one line, cut at maxRunes with a mark, in quotes it cannot close.
func Quote(s string, maxRunes int) string {
	s = strings.NewReplacer("“", "'", "”", "'", `"`, "'").Replace(Line(s, maxRunes+1))
	if r := []rune(s); len(r) > maxRunes {
		s = string(r[:maxRunes]) + "…"
	}
	return "“" + s + "”"
}
