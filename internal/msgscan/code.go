package msgscan

import (
	"strings"
	"unicode"
)

const (
	nearTokens    = 10
	carriedTokens = 25
	aloneTokens   = 60
	labelTokens   = 5
)

type token struct {
	text       string
	low        string
	code       string
	start, end int
	sentence   int
	clause     int
	line       int
	alnum      bool
	number     bool
	noun       bool
	act        bool
}

// Code finds the one-time code of a message: the number, or the mix of capitals and digits, that
// belongs to a word for a code. Numbers with another label are never taken.
func Code(text string) string {
	rs, ts := parse(text)
	best, cost := "", 0
	for i, t := range ts {
		if t.code == "" {
			continue
		}
		if c, ok := costOf(rs, ts, i); ok && (best == "" || c < cost) {
			best, cost = t.code, c
		}
	}
	return best
}

// Suspect finds what may be a code, for hiding it: Code, or else any number of its length in a text that speaks of codes or
// of signing in, whatever stands around it.
func Suspect(text string) string {
	if code := Code(text); code != "" {
		return code
	}
	rs, ts := parse(text)
	found, spoken := "", false
	for _, t := range ts {
		spoken = spoken || t.noun || t.act || otherCodes[t.low] || isCode(t.low, "", "")
		code := t.code
		if code == "" && t.number && digitsOnly(t.text) {
			code = strings.NewReplacer("-", " ", "\u00a0", " ").Replace(string(rs[t.start:t.end]))
			if d := strings.ReplaceAll(code, " ", ""); len(d) < 4 || len(d) > 8 || !digitsOnly(d) {
				continue
			}
		}
		if found == "" && !year(strings.SplitN(code, " ", 2)[0]) {
			found = code
		}
	}
	if !spoken {
		return ""
	}
	return found
}

// Cut puts with in place of a code wherever it stands in the text, however its digits are grouped.
func Cut(text, code, with string) string {
	want := []rune(strings.NewReplacer(" ", "", "-", "").Replace(code))
	if len(want) == 0 {
		return text
	}
	rs := []rune(text)
	var b strings.Builder
	for i := 0; i < len(rs); {
		if end := codeEnd(rs, i, want); end > i {
			b.WriteString(with)
			i = end
			continue
		}
		b.WriteRune(rs[i])
		i++
	}
	return b.String()
}

func codeEnd(rs []rune, i int, want []rune) int {
	for n, w := range want {
		if n > 0 && i < len(rs) && (rs[i] == ' ' || rs[i] == '-' || rs[i] == '\u00a0') {
			i++
		}
		if i >= len(rs) || rs[i] != w {
			return -1
		}
		i++
	}
	return i
}

func parse(text string) ([]rune, []token) {
	if len(text) > maxScan {
		text = text[:maxScan]
	}
	rs := []rune(strings.ToValidUTF8(text, " "))
	return rs, tokens(rs)
}

func costOf(rs []rune, ts []token, i int) (int, bool) {
	t := ts[i]
	alone := (i == 0 || ts[i-1].line != t.line) && (i+1 == len(ts) || ts[i+1].line != t.line)
	if labelled(rs, ts, i, alone) || offered(rs, ts, i) || counted(rs, ts, i) {
		return 0, false
	}
	if !t.alnum && year(t.code) && !follows(rs, ts, i) {
		return 0, false
	}
	if i > 0 && ts[i-1].line == t.line && targetWords[ts[i-1].low] && !colon(rs, ts, i) {
		return 0, false
	}
	base := 0
	if t.alnum {
		base = 100
	}
	carried := i > 0 && !ts[i-1].number && ts[i-1].sentence == t.sentence && (carryWords[ts[i-1].low] || linkWords[ts[i-1].low]) || colon(rs, ts, i)
	reach := nearTokens
	switch {
	case alone:
		reach = aloneTokens
	case carried:
		reach = carriedTokens
	}
	act := -1
	for j := i - 1; j >= 0 && i-j <= reach; j-- {
		w := ts[j]
		if w.noun {
			if w.sentence == t.sentence || alone || carried {
				return base + i - j + min(6, 6*(t.sentence-w.sentence)), true
			}
			break
		}
		if w.act && act < 0 && (alone || carried && w.sentence == t.sentence) {
			act = i - j
		}
	}
	first := i == 0 || ts[i-1].clause != t.clause
	linked := i+1 < len(ts) && linkWords[ts[i+1].low]
	for j := i + 1; j < len(ts) && j-i <= nearTokens; j++ {
		w := ts[j]
		if w.sentence != t.sentence && (!alone || w.line > t.line+2) {
			break
		}
		if w.noun && (first || linked || carried) {
			return base + j - i + 2, true
		}
		if w.act && act < 0 && (carried || alone || first && linked) {
			act = j - i
		}
	}
	if act >= 0 {
		return base + 200 + act, true
	}
	return 0, false
}

// labelled says that the number belongs to a word for something else: an order, a card, an amount.
func labelled(rs []rune, ts []token, i int, alone bool) bool {
	t := ts[i]
	for j := i - 1; j >= 0 && i-j <= labelTokens; j-- {
		w := ts[j]
		if w.number || w.noun {
			return false
		}
		if w.clause != t.clause && (!alone || w.line != ts[i-1].line || !shortLine(ts, j)) {
			return false
		}
		if isLabel(w.low) {
			return !headed(rs, ts, i, j)
		}
		if codeWordOfAnotherKind(ts, j) {
			return true
		}
		if !labelLinks[w.low] && !linkWords[w.low] {
			return false
		}
	}
	return false
}

func codeWordOfAnotherKind(ts []token, j int) bool {
	return !ts[j].noun && isCode(ts[j].low, "", "")
}

func shortLine(ts []token, j int) bool {
	n := 0
	for k := j; k >= 0 && ts[k].line == ts[j].line; k-- {
		n++
	}
	for k := j + 1; k < len(ts) && ts[k].line == ts[j].line; k++ {
		n++
	}
	return n <= 4
}

// headed is "the code to confirm your order: 5512", where the label only tells what the code is for.
func headed(rs []rune, ts []token, i, label int) bool {
	if !colon(rs, ts, i) && !linkWords[ts[i-1].low] {
		return false
	}
	for j := label - 1; j >= 0 && ts[j].clause == ts[label].clause && label-j <= nearTokens; j-- {
		if ts[j].number {
			return false
		}
		if ts[j].noun {
			return true
		}
	}
	return false
}

func offered(rs []rune, ts []token, i int) bool {
	for _, step := range []int{-1, 1} {
		for j := i + step; j >= 0 && j < len(ts) && ts[j].sentence == ts[i].sentence && (j-i)*step <= nearTokens; j += step {
			if offerWords[ts[j].low] || ts[j].end < len(rs) && ts[j].number && rs[ts[j].end] == '%' {
				return true
			}
		}
	}
	return false
}

func counted(rs []rune, ts []token, i int) bool {
	if i > 0 && ts[i-1].line == ts[i].line && currencies[ts[i-1].low] {
		return true
	}
	if i+1 < len(ts) && ts[i+1].clause == ts[i].clause {
		w := ts[i+1].low
		if currencies[w] || units[w] {
			return true
		}
		for _, p := range moneyParts {
			if ts[i+1].start == ts[i].end && strings.HasPrefix(w, p) {
				return true
			}
		}
	}
	for j := ts[i].end; j < len(rs) && j <= ts[i].end+1; j++ {
		if unicode.Is(unicode.Sc, rs[j]) || rs[j] == '%' {
			return true
		}
	}
	for j := ts[i].start - 1; j >= 0 && j >= ts[i].start-2; j-- {
		if unicode.Is(unicode.Sc, rs[j]) {
			return true
		}
		if !isSpace(rs[j]) {
			break
		}
	}
	return false
}

func colon(rs []rune, ts []token, i int) bool {
	if i == 0 {
		return false
	}
	for _, r := range rs[ts[i-1].end:ts[i].start] {
		if r == ':' || r == '：' {
			return true
		}
	}
	return false
}

func follows(rs []rune, ts []token, i int) bool {
	if i > 0 && ts[i-1].noun && ts[i-1].sentence == ts[i].sentence {
		return true
	}
	return i > 1 && linkWords[ts[i-1].low] && ts[i-2].noun && ts[i-1].sentence == ts[i-2].sentence
}

func tokens(rs []rune) []token {
	var out []token
	sentence, clause, line := 0, 0, 0
	add := func(t token) {
		t.sentence, t.clause, t.line = sentence, clause, line
		out = append(out, t)
	}
	for i := 0; i < len(rs); {
		if i == 0 || isSpace(rs[i-1]) {
			if end := addressEnd(rs, i); end > i {
				add(token{start: i, end: end, number: true})
				i = end
				continue
			}
		}
		r := rs[i]
		switch {
		case r == '+' && i+1 < len(rs) && (isDigit(rs[i+1]) || rs[i+1] == '('):
			end := i + 1
			for end < len(rs) && (isDigit(rs[end]) || strings.ContainsRune(" -()\u00a0", rs[end])) {
				end++
			}
			add(token{start: i, end: end, number: true})
			i = end
		case isWord(r):
			end := wordEnd(rs, i)
			t := token{text: string(rs[i:end]), start: i, end: end}
			t.low = strings.ToLower(t.text)
			switch {
			case isDigit(r) && digitsOnly(t.text):
				t.number = true
				t.code, t.end = numberAt(rs, i)
			case len(t.text) >= 6 && len(t.text) <= 8 && capsAndDigits(t.text) && !glued(rs, i, end):
				t.code, t.alnum = t.text, true
			case strings.ContainsAny(t.low, "0123456789") && t.low != "2fa":
				t.number = true
			}
			add(t)
			i = t.end
		default:
			switch {
			case r == '\n':
				line++
				sentence++
				clause++
			case strings.ContainsRune("。！？|", r):
				sentence++
				clause++
			case strings.ContainsRune(".!?", r) && (i+1 == len(rs) || isSpace(rs[i+1])):
				if i > 0 && rs[i-1] == '.' {
					break
				}
				if r != '.' || len(out) == 0 || out[len(out)-1].end != i || !shortenings[out[len(out)-1].low] {
					sentence++
					clause++
				}
			case strings.ContainsRune(",;，、；()[]【】\u2013\u2014", r):
				clause++
			}
			i++
		}
	}
	for i := range out {
		prev, next := "", ""
		if i > 0 && out[i-1].line == out[i].line {
			prev = out[i-1].low
		}
		for j := i + 1; j < len(out) && j <= i+2 && out[j].line == out[i].line; j++ {
			if next = out[j].low; next != "de" && next != "di" && next != "du" && next != "à" {
				break
			}
		}
		out[i].noun = !out[i].number && !out[i].alnum && isCode(out[i].low, prev, next)
		out[i].act = actWords[out[i].low] || (out[i].low == "in" || out[i].low == "on") && (prev == "sign" || prev == "log")
	}
	return out
}

func numberAt(rs []rune, i int) (string, int) {
	var groups []string
	j, digits, dashed := i, 0, false
	for {
		k := j
		for k < len(rs) && isDigit(rs[k]) {
			k++
		}
		groups = append(groups, string(rs[j:k]))
		digits += k - j
		j = k
		if j+1 >= len(rs) || !isDigit(rs[j+1]) || rs[j] != ' ' && rs[j] != '-' && rs[j] != '\u00a0' {
			break
		}
		dashed = dashed || rs[j] == '-'
		j++
	}
	even := len(groups) <= 3 && len(groups[0]) >= 2
	for _, g := range groups {
		even = even && len(g) == len(groups[0])
	}
	code := strings.Join(groups, " ")
	if !even {
		first := len(groups[0])
		if dashed || digits > 8 {
			return "", j
		}
		if len(groups) != 2 || len(groups[1]) < 2 || first < 2 || !free(rs, i, j) || unitAt(rs, j) {
			if first < 4 {
				return "", j
			}
			code, digits, j = groups[0], first, i+first
		}
	}
	if digits < 4 || digits > 8 || !free(rs, i, j) {
		return "", j
	}
	return code, j
}

func unitAt(rs []rune, i int) bool {
	if i+1 >= len(rs) || rs[i] != ' ' || !isWord(rs[i+1]) {
		return false
	}
	w := strings.ToLower(string(rs[i+1 : wordEnd(rs, i+1)]))
	return units[w] || currencies[w]
}

func free(rs []rune, start, end int) bool {
	if end < len(rs) {
		r := rs[end]
		next := rune(0)
		if end+1 < len(rs) {
			next = rs[end+1]
		}
		if r == '%' || r == '/' || r == '_' || r == '@' || isWord(r) && !dense(r) || strings.ContainsRune(".,:", r) && isDigit(next) || r == '-' && isWord(next) {
			return false
		}
	}
	if start == 0 {
		return true
	}
	r := rs[start-1]
	switch {
	case isWord(r):
		return dense(r)
	case strings.ContainsRune("_+#.,/№@", r):
		return false
	case r == '-':
		return start == 1 || !isWord(rs[start-2]) || prefix(rs, start-1)
	}
	return end-start > 4 || !masked(rs, start, end)
}

func prefix(rs []rune, dash int) bool {
	i := dash
	for i > 0 && isWord(rs[i-1]) {
		i--
	}
	return dash-i <= 2 || isCode(strings.ToLower(string(rs[i:dash])), "", "")
}

func masked(rs []rune, start, end int) bool {
	i := start - 1
	for i >= 0 && isSpace(rs[i]) && rs[i] != '\n' {
		i--
	}
	if i < 0 || !strings.ContainsRune("*•·●∙…", rs[i]) {
		return false
	}
	for end < len(rs) && rs[end] == ' ' {
		end++
	}
	if end < len(rs) && rs[end] == rs[i] {
		return false
	}
	near := i == start-1
	return near || i > 0 && rs[i-1] == rs[i]
}

func glued(rs []rune, start, end int) bool {
	return start > 0 && strings.ContainsRune("-_/.@#", rs[start-1]) ||
		end < len(rs) && (rs[end] == '@' || rs[end] == '-' || rs[end] == '_' || rs[end] == '.' && end+1 < len(rs) && isWord(rs[end+1]))
}

func addressEnd(rs []rune, i int) int {
	j, dot := i, false
	address := false
	for ; j < len(rs) && !isSpace(rs[j]); j++ {
		if dense(rs[j]) {
			return i
		}
		switch rs[j] {
		case '.':
			dot = true
		case '@':
			address = address || j > i
		case '/':
			address = address || dot || j > i && rs[j-1] == '/' && j > i+1 && rs[j-2] == ':'
		}
	}
	if address {
		return j
	}
	return i
}

func wordEnd(rs []rune, i int) int {
	j := i + 1
	for j < len(rs) && dense(rs[j]) == dense(rs[i]) {
		if isWord(rs[j]) || unicode.IsMark(rs[j]) {
			j++
			continue
		}
		if rs[j] == '-' && j+1 < len(rs) && unicode.IsLetter(rs[j+1]) && !dense(rs[j+1]) && joined(rs, i, j) {
			j++
			continue
		}
		break
	}
	return j
}

func joined(rs []rune, i, dash int) bool {
	low := strings.ToLower(string(rs[i:dash]))
	return low == "one" || low == "sign" || low == "log"
}

func dense(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Thai) || r == 'ー'
}

func isSpace(r rune) bool { return unicode.IsSpace(r) }
func isWord(r rune) bool  { return unicode.IsLetter(r) || isDigit(r) }

func digitsOnly(s string) bool {
	return strings.Trim(s, "0123456789") == ""
}

func capsAndDigits(tok string) bool {
	digits, letters := 0, 0
	for i := 0; i < len(tok); i++ {
		switch b := tok[i]; {
		case b >= '0' && b <= '9':
			digits++
		case b >= 'A' && b <= 'Z':
			letters++
		default:
			return false
		}
	}
	return digits > 0 && letters > 0
}

func year(code string) bool {
	return len(code) == 4 && (strings.HasPrefix(code, "19") || strings.HasPrefix(code, "20"))
}
