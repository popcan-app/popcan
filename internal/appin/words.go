package appin

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/textcap"
)

// Title is one line an app wrote, as a post takes it.
func Title(s string) string { return cut(textcap.Line(seen(s), appposts.MaxTitle), appposts.MaxTitle) }

// Text is what an app wrote, as a post takes it. Two empty lines or more are one: mails are full of them, and of lines of
// signs nobody sees.
func Text(s string) string {
	lines, out := strings.Split(textcap.Clean(seen(s), appposts.MaxText), "\n"), []string{}
	for _, l := range lines {
		l = strings.TrimRightFunc(l, unicode.IsSpace)
		if l != "" || len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, l)
		}
	}
	return cut(strings.Join(out, "\n"), appposts.MaxText)
}

// seen leaves out the signs nobody sees.
func seen(s string) string {
	in, out, prev := []rune(strings.ToValidUTF8(s, "\uFFFD")), strings.Builder{}, rune(0)
	for i, r := range in {
		next := rune(0)
		if i+1 < len(in) {
			next = in[i+1]
		}
		if !textcap.Hidden(prev, r, next) {
			out.WriteRune(r)
			prev = r
		}
	}
	return out.String()
}

func cut(s string, most int) string {
	if len(s) <= most {
		return s
	}
	for !utf8.RuneStart(s[most]) {
		most--
	}
	return strings.TrimSpace(s[:most])
}

// Links are the addresses of the web in a post, each once: those of first in their order, then those in the text.
func Links(first []msgscan.Anchor, text string) []msgscan.Anchor {
	out, had := []msgscan.Anchor{}, map[string]bool{}
	add := func(found []msgscan.Link, label string) {
		for _, l := range found {
			if utf8.ValidString(l.URL) && !had[l.URL] && len(out) < appposts.MaxLinks {
				had[l.URL] = true
				out = append(out, msgscan.Anchor{URL: l.URL, Text: label})
			}
		}
	}
	for _, a := range first {
		add(msgscan.Links("", []msgscan.Anchor{a}), Title(a.Text))
	}
	for word := range strings.FieldsSeq(text) {
		if len(out) == appposts.MaxLinks {
			break
		}
		if strings.Contains(word, "http") {
			add(msgscan.Links(word, nil), "")
		}
	}
	return out
}
