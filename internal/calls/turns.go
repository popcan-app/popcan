package calls

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	framesPerSecond = 50
	msPerFrame      = 1000 / framesPerSecond

	// A turn is sent as one recording: at most a minute, well under what providers take.
	maxTurn  = 60 * framesPerSecond
	maxTurns = 600
	turnGap  = framesPerSecond
	turnEdge = framesPerSecond / 5
	// Somebody who speaks alone may pause for this many gaps within a turn.
	alone    = 3
	minVoice = framesPerSecond / 4
	cutFrom  = 5 * framesPerSecond
)

type turn struct {
	channel  int
	from, to int
	voiced   int
}

// cutTurns turns the speech of each channel into what is sent: who spoke when, in order. Long calls with many short
// turns are cut more coarsely, so their number stays bounded.
func cutTurns(levels [][]int32) []turn {
	var runs []turn
	total := 0
	for ch, l := range levels {
		total = max(total, len(l))
		for _, s := range audio.Speech(l) {
			for s.To-s.From > maxTurn {
				cut := s.From + maxTurn
				quiet := slices.Min(l[cut-cutFrom : cut])
				cut += slices.Index(l[cut-cutFrom:cut], quiet) - cutFrom + 1
				runs = append(runs, turn{ch, s.From, cut, cut - s.From})
				s.From = cut
			}
			runs = append(runs, turn{ch, s.From, s.To, s.To - s.From})
		}
	}
	order := func(a, b turn) int { return cmp.Or(cmp.Compare(a.from, b.from), cmp.Compare(a.channel, b.channel)) }
	slices.SortFunc(runs, order)
	for gap := turnGap; ; gap *= 2 {
		var out []turn
		last := map[int]int{}
		for _, r := range runs {
			i, ok := last[r.channel]
			if ok && r.to-out[i].from <= maxTurn && (r.from-out[i].to <= gap || i == len(out)-1 && r.from-out[i].to <= alone*gap) {
				out[i].to, out[i].voiced = r.to, out[i].voiced+r.voiced
				continue
			}
			last[r.channel] = len(out)
			out = append(out, r)
		}
		if out = slices.DeleteFunc(out, func(t turn) bool { return t.voiced < minVoice }); len(out) <= maxTurns || gap > total {
			return out
		}
	}
}

const fastestSpeech = 40

// Speech models answer these to a recording without words: they learned them from subtitles of films.
var subtitles = []string{
	"thanks for watching", "thank you for watching", "subtitles by the amara.org community", "субтитры сделал dimatorzok",
	"продолжение следует", "untertitel der amara.org-community", "sous-titres réalisés par la communauté d'amara.org",
	"subtítulos realizados por la comunidad de amara.org", "ご視聴ありがとうございました",
}

// spoken is what an answer of a model says somebody said. "" means nobody spoke: notes about sounds and known inventions.
// It is not ok when there are more words than fit into the time, which is a model repeating itself.
func spoken(text string, frames int) (string, bool) {
	limit := fastestSpeech*frames/framesPerSecond + fastestSpeech
	text = textcap.Line(dropNotes(text), limit+1)
	if utf8.RuneCountInString(text) > limit {
		return "", false
	}
	if !strings.ContainsFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return "", true
	}
	if slices.Contains(subtitles, strings.Trim(strings.ToLower(text), " .!…\"")) {
		return "", true
	}
	return text, true
}

// dropNotes empties an answer that is nothing but notes such as [BLANK_AUDIO] or (silence).
func dropNotes(text string) string {
	depth := 0
	for _, r := range text {
		switch {
		case strings.ContainsRune("([{<", r):
			depth++
		case strings.ContainsRune(")]}>", r):
			depth = max(depth-1, 0)
		case depth == 0 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			return text
		}
	}
	return ""
}
