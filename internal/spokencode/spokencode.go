package spokencode

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const (
	MinDigits = 4
	MaxDigits = 10
	Pause     = 1500 * time.Millisecond
	Clear     = 0.6

	maxTimes = 4
	maxWords = 1000
	maxText  = 200
	maxRun   = 64
)

type Word struct {
	Text       string
	Start, End time.Duration
	Confidence float64
}

type Reading struct {
	Code  string
	Times int
	Sure  bool
}

type run struct {
	digits  string
	unclear bool
	paused  bool
	single  bool
	group   bool
}

func Known(lang string) bool {
	_, ok := languages[lang]
	return ok
}

func Read(lang string, words []Word, want int) Reading {
	if want < MinDigits || want > MaxDigits {
		want = 0
	}
	runs := join(listen(lang, words), want)
	counts := map[string]int{}
	clear := map[string]int{}
	var order []string
	odd := false
	for _, r := range runs {
		code, times := repeats(r.digits, want)
		if len(code) < MinDigits {
			continue
		}
		if len(code) > MaxDigits {
			odd = true
			continue
		}
		if counts[code] == 0 {
			order = append(order, code)
		}
		counts[code] += times
		if !r.unclear {
			clear[code] += times
		}
	}
	var best string
	for _, code := range order {
		if best == "" || better(code, best, counts, want) {
			best = code
		}
	}
	return Reading{
		Code: best, Times: counts[best],
		Sure: want > 0 && len(best) == want && clear[best] >= 2 && counts[best] <= maxTimes && len(order) == 1 && !odd,
	}
}

func better(a, b string, counts map[string]int, want int) bool {
	if want > 0 && (len(a) == want) != (len(b) == want) {
		return len(a) == want
	}
	return counts[a] >= counts[b]
}

func Digits(lang string, words []Word) string {
	var b strings.Builder
	for _, r := range listen(lang, words) {
		b.WriteString(r.digits)
	}
	return b.String()
}

func listen(lang string, words []Word) []run {
	l := languages[lang]
	var (
		runs    []run
		now     run
		factor  int
		last    time.Duration
		pending bool
	)
	end := func() {
		if now.digits != "" {
			runs = append(runs, now)
		}
		now = run{}
	}
	add := func(d byte, n int) {
		if len(now.digits)+n > maxRun {
			now.unclear = true
			return
		}
		now.digits += strings.Repeat(string(rune(d)), n)
	}
	for _, w := range words[:min(len(words), maxWords)] {
		if now.digits != "" && w.Start-last >= Pause {
			end()
			now.paused = true
		}
		doubt := !(w.Confidence >= Clear) || amount(w.Text)
		for _, text := range split(w.Text) {
			d, digit := l.digits[text]
			many, plural := l.many[text]
			times, multiplies := l.times[text]
			switch {
			case digit:
				add(d, max(1, factor))
			case plural && now.digits != "" && factor == 0 && strings.ContainsRune("234", rune(now.digits[len(now.digits)-1])):
				n := int(now.digits[len(now.digits)-1] - '0')
				now.digits = now.digits[:len(now.digits)-1]
				add(many, n)
				now.unclear = true
			case numeral(text):
				now.single = now.single || len(text) == 1
				now.group = now.group || len(text) > 1
				now.unclear = now.unclear || now.single && now.group || factor > 0 && len(text) > 1 && text[0] == text[1]
				for i := range len(text) {
					add(text[i], max(1, factor))
					factor = 0
				}
			case multiplies:
				if factor > 0 {
					now.unclear = true
				}
				factor = times
				now.unclear = now.unclear || doubt || pending
				pending = false
				continue
			case pending && l.and[text]:
				continue
			case l.isNumber(text) || plural || strings.ContainsFunc(text, unicode.IsDigit):
				now.unclear = true
				end()
				factor, pending = 0, true
				continue
			default:
				if factor > 0 {
					now.unclear = true
				}
				end()
				factor, pending = 0, false
				continue
			}
			now.unclear = now.unclear || doubt || pending
			factor, pending = 0, false
			last = w.End
		}
	}
	now.unclear = now.unclear || factor > 0
	end()
	return runs
}

func split(text string) []string {
	if len(text) > maxText {
		return []string{"?"}
	}
	text = norm.NFC.String(strings.ToLower(text))
	text = strings.NewReplacer("'", "", "’", "", "ʼ", "", "`", "", "ё", "е").Replace(text)
	return strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func amount(text string) bool {
	text = strings.Trim(text, ".,")
	if len(text) > maxText || !strings.ContainsAny(text, ".,") {
		return false
	}
	parts := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsDigit(r) })
	return len(parts) > 1 && slices.ContainsFunc(parts, func(p string) bool { return len(p) > 1 })
}

func numeral(text string) bool {
	return text != "" && strings.Trim(text, "0123456789") == ""
}

func join(runs []run, want int) []run {
	if want == 0 {
		return runs
	}
	var out []run
	for i := 0; i < len(runs); {
		all, next := runs[i], i+1
		for next < len(runs) && runs[next].paused && len(all.digits) < want {
			all.digits += runs[next].digits
			all.single = all.single || runs[next].single
			all.group = all.group || runs[next].group
			all.unclear = all.unclear || runs[next].unclear || all.single && all.group
			next++
		}
		if len(all.digits) != want {
			all, next = runs[i], i+1
		}
		out = append(out, all)
		i = next
	}
	return out
}

func repeats(digits string, want int) (string, int) {
	from, to := MinDigits, len(digits)/2
	if want > 0 {
		from, to = want, want
	}
	for n := from; n <= to && n < len(digits); n++ {
		if len(digits)%n == 0 && strings.Repeat(digits[:n], len(digits)/n) == digits {
			return digits[:n], len(digits) / n
		}
	}
	return digits, 1
}
