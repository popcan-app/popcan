// Package chathints names chats and suggests what the owner may say next: the request to a model, the check of its
// answer, and the first words of a chat as its title until then.
package chathints

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	MaxTitle   = 60
	MaxReply   = 48
	MaxReplies = 3
	// Untitled is the title of a chat whose first message has no words to show.
	Untitled = "New chat"

	maxRead = 4000
	covered = "…"
)

var (
	link    = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://|\bwww\.|\bmailto:|\S@\S|[\p{L}\p{N}-]+\.\p{L}{2,}|\d+\.\d+\.\d+\.\d+`)
	digits  = regexp.MustCompile(`\p{Nd}{6,}`)
	grouped = regexp.MustCompile(`\p{Nd}(?:[ \x{00a0}.-]?\p{Nd}){11,}`)
)

// line is one line of plain text: no control characters and nothing else that is not seen, such as marks of direction.
func line(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) && r != '\u200c' && r != '\u200d' && !(r >= 0xe0020 && r <= 0xe007f) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\ufffd"))
	return textcap.Line(s, maxRead)
}

func joins(r rune) bool {
	return unicode.Is(unicode.M, r) || r == '\u200d' || r >= 0x1f3fb && r <= 0x1f3ff || r >= 0xe0020 && r <= 0xe007f
}

// cut shortens a line to n characters at a word, or inside one where a language has no spaces.
func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	at := n - 1
	for i := at; i > n/2; i-- {
		if unicode.IsSpace(r[i]) {
			return strings.TrimRight(string(r[:i]), " ,;:-") + covered
		}
	}
	for at > 1 && (joins(r[at]) || r[at-1] == '\u200d') {
		at--
	}
	return string(r[:at]) + covered
}

// sentence is the first sentence of a line.
func sentence(s string) string {
	r := []rune(s)
	for i, c := range r {
		switch c {
		case '。', '！', '？':
			return string(r[:i+1])
		case '.', '!', '?':
			if i+1 < len(r) && unicode.IsSpace(r[i+1]) && i > 0 && !unicode.IsDigit(r[i-1]) {
				return string(r[:i+1])
			}
		}
	}
	return s
}

func looksSecret(word string) bool {
	letters, numbers := false, false
	for _, r := range word {
		letters, numbers = letters || unicode.IsLetter(r), numbers || unicode.IsDigit(r)
	}
	return letters && numbers && utf8.RuneCountInString(word) >= 12
}

// FirstWords is the title of a chat until it has a better one: the first sentence of its first message without what
// looks like a link, a number of an account or a key. hide covers the owner's secrets with mark.
func FirstWords(text string, hide func(string) string, mark string) string {
	text = textcap.Clean(text, maxRead)
	if hide != nil {
		text = hide(text)
	}
	if mark != "" {
		text = strings.ReplaceAll(text, mark, covered)
	}
	for part := range strings.SplitSeq(text, "\n") {
		l := grouped.ReplaceAllString(line(part), covered)
		var out []string
		said := false
		for _, w := range strings.Fields(l) {
			switch {
			case link.MatchString(w) || looksSecret(w):
				w = covered
			default:
				w = digits.ReplaceAllString(w, covered)
			}
			if w == covered && len(out) > 0 && out[len(out)-1] == covered {
				continue
			}
			said = said || strings.IndexFunc(w, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.So, r) }) >= 0
			out = append(out, w)
		}
		if said {
			return cut(strings.TrimRight(sentence(strings.Join(out, " ")), ".。"), MaxTitle)
		}
	}
	return Untitled
}

// refused says that a text of a model is not for a title or a button.
func refused(s string, hide func(string) string) bool {
	return link.MatchString(s) || digits.MatchString(s) || grouped.MatchString(s) || askform.Secret(s) || hide != nil && hide(s) != s
}

func title(s string, hide func(string) string) string {
	s = strings.Trim(line(s), "\"'“”„«»`* ")
	s = strings.TrimSpace(strings.TrimRight(s, ".。"))
	if refused(s, hide) {
		return ""
	}
	return cut(s, MaxTitle)
}

func replies(in []string, hide func(string) string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range in {
		s = line(s)
		key := strings.ToLower(s)
		if s == "" || utf8.RuneCountInString(s) > MaxReply || seen[key] || refused(s, hide) {
			continue
		}
		seen[key] = true
		if out = append(out, s); len(out) == MaxReplies {
			break
		}
	}
	return out
}
