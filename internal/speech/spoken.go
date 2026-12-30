package speech

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	// maxAloud is how many characters of an answer are read aloud.
	maxAloud = 1500
	// A sentence shorter than minSentence takes the next one along, one longer than maxSentence is parted at a pause.
	minSentence = 40
	maxSentence = 300
)

var marks = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile("(?s)```.*?(?:```|$)"), "\n"},
	{regexp.MustCompile("`([^`]*)`"), "$1"},
	{regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`), "$1"},
	{regexp.MustCompile(`https?://\S+`), " "},
	{regexp.MustCompile(`(?m)^[ \t]{0,3}#{1,6}[ \t]+(.*)$`), "\n$1\n"},
	{regexp.MustCompile(`(?m)^[ \t]*(?:>|[-*+]|\d{1,9}[.)])[ \t]+`), "\n"},
	{regexp.MustCompile(`[*_~|]+`), ""},
	{regexp.MustCompile(`\n[\s\p{Z}]*\n`), "\x00"},
	{regexp.MustCompile(`[\s\p{Z}]+`), " "},
	{regexp.MustCompile(` ?\x00[ \x00]*`), "\n"},
}

// plain keeps the words of Markdown that are worth reading aloud: no code, no addresses, no marks. A line is a paragraph.
func plain(text string) string {
	text = strings.ReplaceAll(text, "\x00", " ")
	for _, m := range marks {
		text = m.re.ReplaceAllString(text, m.to)
	}
	return strings.TrimSpace(text)
}

const (
	ends  = ".!?…।؟"
	wide  = "。！？"
	after = `"'”’»)]」』`
	rests = ",;:，、；：،–—"
)

func has(set string, r rune) bool { return strings.ContainsRune(set, r) }

// ended says whether a sentence ends before t[i], which follows its last mark.
func ended(t []rune, i int) bool {
	if i == len(t) || t[i] == '\n' {
		return true
	}
	last := i - 1
	for last > 0 && has(after, t[last]) {
		last--
	}
	if has(wide, t[last]) {
		return !has(after, t[i]) && !has(wide, t[i])
	}
	if !has(ends, t[last]) || t[i] != ' ' {
		return false
	}
	if i+1 < len(t) && unicode.IsLower(t[i+1]) {
		return false
	}
	if t[last] != '.' {
		return true
	}
	// "J. Smith" and "3. May" go on.
	from := last
	for from > 0 && !unicode.IsSpace(t[from-1]) {
		from--
	}
	word := t[from:last]
	return len(word) != 1 && slices.ContainsFunc(word, func(r rune) bool { return !unicode.IsDigit(r) })
}

func pause(t []rune) int {
	space := 0
	for i := maxSentence - 1; i >= minSentence; i-- {
		if t[i] != ' ' {
			continue
		}
		if has(rests, t[i-1]) {
			return i
		}
		space = max(space, i)
	}
	if space > 0 {
		return space
	}
	return maxSentence
}

// sentences parts words that are ready to be spoken. The same text always gives the same sentences.
func sentences(text string) []string {
	var out []string
	add := func(t []rune) {
		if s := strings.TrimSpace(string(t)); strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			out = append(out, s)
		}
	}
	t := []rune(text)
	for i := 1; i <= len(t); i++ {
		switch {
		case i >= minSentence && ended(t, i) || i == len(t):
			add(t[:i])
			t, i = t[i:], 0
		case i == maxSentence:
			n := pause(t)
			add(t[:n])
			t, i = t[n:], 0
		}
	}
	return out
}

// aloud is an answer in the sentences it is read in. Secrets are hidden in the whole of it, before anything is cut: half of one is
// known to nobody. They are looked for again without the marks of Markdown, which can stand inside of one.
func (s *Service) aloud(text string) []string {
	words := s.hide(plain(s.hide(text)))
	if t := []rune(words); len(t) > maxAloud {
		n := maxAloud
		for i := maxAloud; i > maxAloud/2; i-- {
			if ended(t, i) {
				n = i
				break
			}
		}
		words = string(t[:n])
	}
	return sentences(words)
}

func (s *Service) hide(text string) string {
	if s.d.Hide == nil {
		return text
	}
	return s.d.Hide(text)
}
