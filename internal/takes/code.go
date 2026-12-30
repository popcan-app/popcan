package takes

import (
	"path"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxLiteral    = 2000
	maxPattern    = 1000
	maxPatterns   = 500
	maxFixedClass = 6
)

// spoken is what stands in the code of a pack and may therefore stay in its takes.
type spoken struct {
	literals []string // folded, longest first
	patterns []*regexp.Regexp
	names    map[string]bool
	idents   map[string]bool // names that are no text of the code
	numbers  map[string]bool
}

// IsCode says whether a file of a pack is code. Tests and recorded data are not: what they name would protect itself.
func IsCode(file string) bool {
	base := path.Base(file)
	switch path.Ext(base) {
	case ".ts", ".tsx", ".js", ".jsx", ".json":
	default:
		return false
	}
	return !IsTest(file) && !IsData(file)
}

func IsTest(file string) bool {
	base := path.Base(file)
	return strings.HasSuffix(base, ".test.ts") || strings.HasSuffix(base, ".test.tsx") || base == "test.ts" || base == "test.tsx"
}

func IsData(file string) bool {
	return path.Base(file) == "fixture.json" || slices.Contains(strings.Split(path.Dir(file), "/"), "fixtures") || slices.Contains(strings.Split(path.Dir(file), "/"), "takes")
}

func readCode(code map[string]string) spoken {
	s := spoken{names: map[string]bool{}, numbers: map[string]bool{}, idents: map[string]bool{}}
	for file, text := range code {
		if IsCode(file) {
			Lex(text, func(t Token) {
				switch t.Kind {
				case TokString:
					s.literal(t.Text)
					if strings.Contains(t.Text, `\`) || strings.Contains(t.Text, "(.") {
						s.pattern(t.Text)
					}
				case TokPattern:
					s.pattern(t.Text)
				case TokName:
					s.idents[t.Text] = !s.names[t.Text] || s.idents[t.Text]
					s.names[t.Text] = true
				case TokNumber:
					s.numbers[digitsOf(t.Text)] = true
				}
			})
		}
	}
	slices.SortFunc(s.literals, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	s.literals = slices.Compact(s.literals)
	return s
}

func meaningful(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}

func (s *spoken) literal(text string) {
	if len(text) > maxLiteral || !meaningful(text) {
		return
	}
	s.names[text] = true
	delete(s.idents, text)
	s.literals = append(s.literals, fold(text))
	if t := strings.TrimSpace(text); t != text {
		s.literals = append(s.literals, fold(t))
	}
	if rest, ok := strings.CutPrefix(text, "*."); ok {
		s.literals = append(s.literals, fold(rest))
	}
}

var jsUnicode = regexp.MustCompile(`\\u\{?([0-9a-fA-F]{2,6})\}?`)

func (s *spoken) pattern(src string) {
	if len(src) > maxPattern || len(s.patterns) >= maxPatterns {
		return
	}
	tree, err := syntax.Parse(jsUnicode.ReplaceAllString(src, `\x{$1}`), syntax.Perl&^syntax.OneLine|syntax.FoldCase)
	if err != nil {
		for _, run := range fixedRuns(src) {
			s.literal(run)
		}
		return
	}
	if !markFixed(tree) {
		return
	}
	if re, err := regexp.Compile(tree.String()); err == nil {
		s.patterns = append(s.patterns, re)
	}
}

// markFixed turns every fixed part of a pattern into its only groups.
func markFixed(re *syntax.Regexp) bool {
	found := false
	for i, sub := range re.Sub {
		for sub.Op == syntax.OpCapture {
			sub = sub.Sub[0]
			re.Sub[i] = sub
		}
		switch sub.Op {
		case syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText:
			re.Sub[i] = &syntax.Regexp{Op: syntax.OpEmptyMatch} // the code may look at a part of what is recorded
			continue
		default:
		}
		found = markFixed(sub) || found
		if fixedPart(sub) {
			re.Sub[i] = &syntax.Regexp{Op: syntax.OpCapture, Sub: []*syntax.Regexp{sub}, Cap: 1}
			found = true
		}
	}
	if len(re.Sub) == 0 && fixedPart(re) {
		c := *re
		*re = syntax.Regexp{Op: syntax.OpCapture, Sub: []*syntax.Regexp{&c}, Cap: 1}
		return true
	}
	return found
}

func fixedPart(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpLiteral:
		return meaningful(string(re.Rune))
	case syntax.OpCharClass:
		n := 0
		for i := 0; i+1 < len(re.Rune); i += 2 {
			n += int(re.Rune[i+1]-re.Rune[i]) + 1
		}
		return n <= maxFixedClass && meaningful(string(re.Rune))
	}
	return false
}

// fixedRuns is the plain text of a pattern Go cannot read.
func fixedRuns(src string) []string {
	var out []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	class := false
	for i := 0; i < len(src); {
		r, n := utf8.DecodeRuneInString(src[i:])
		i += n
		switch {
		case r == '\\' && i < len(src):
			e, m := utf8.DecodeRuneInString(src[i:])
			i += m
			if !class && !unicode.IsLetter(e) && !unicode.IsDigit(e) {
				b.WriteRune(e)
			} else {
				flush()
			}
		case class:
			class = r != ']'
		case r == '[':
			flush()
			class = true
		case strings.ContainsRune("?*{", r):
			text := []rune(b.String())
			b.Reset()
			if len(text) > 1 {
				out = append(out, string(text[:len(text)-1]))
			}
			if r == '{' {
				for i < len(src) && src[i-1] != '}' {
					i++
				}
			}
		case strings.ContainsRune("()|^$.+", r):
			flush()
		default:
			b.WriteRune(r)
		}
	}
	flush()
	return out
}

type TokenKind int

const (
	TokString TokenKind = iota
	TokPattern
	TokName
	TokNumber
)

// Token is a text, a pattern, a name or a number of code.
type Token struct {
	Kind     TokenKind
	Text     string
	From, To int    // of the text between the quotes
	Before   string // the name or sign before it
	Field    string // the name before a colon before it
}

func isName(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// Lex finds the texts, patterns, names and numbers of TypeScript. It understands no more than that and never fails.
func Lex(src string, f func(Token)) {
	last, field, name := "", "", "" // the last token that is no space or comment, and the name before it
	emit := func(kind TokenKind, text string, from, to int) {
		t := Token{Kind: kind, Text: text, From: from, To: to, Before: last}
		if last == ":" {
			t.Field = field
		}
		f(t)
		if name = ""; kind == TokName {
			name = text
		}
	}
	var in []int // braces open inside each ${ }
	depth := 0
	i := 0
	template := func() {
		from := i
		for i < len(src) {
			switch {
			case src[i] == '\\':
				i += 2
			case src[i] == '`':
				emit(TokString, unescape(src[from:i]), from, i)
				i++
				last = "`"
				return
			case strings.HasPrefix(src[i:], "${"):
				emit(TokString, unescape(src[from:i]), from, i)
				i += 2
				in = append(in, depth)
				depth, last = 0, "{"
				return
			default:
				i++
			}
		}
		i = len(src)
		emit(TokString, unescape(src[min(from, i):]), min(from, i), i)
	}
	for i < len(src) {
		r, n := utf8.DecodeRuneInString(src[i:])
		switch {
		case unicode.IsSpace(r):
			i += n
		case strings.HasPrefix(src[i:], "//"):
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				return
			}
			i += end
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return
			}
			i += end + 4
		case r == '\'' || r == '"':
			from := i + 1
			for i++; i < len(src) && src[i] != byte(r) && src[i] != '\n'; i++ {
				if src[i] == '\\' {
					i++
				}
			}
			i = min(i, len(src))
			emit(TokString, unescape(src[from:i]), from, i)
			i++
			last = `"`
		case r == '`':
			i++
			template()
		case r == '/' && patternMayStart(last):
			from, class := i+1, false
			end := -1
			for j := from; end < 0 && j < len(src) && src[j] != '\n'; j++ {
				switch {
				case src[j] == '\\':
					j++
				case src[j] == '[':
					class = true
				case src[j] == ']':
					class = false
				case src[j] == '/' && !class:
					end = j
				}
			}
			if end < 0 {
				i++
				last = "/"
				continue
			}
			emit(TokPattern, src[from:end], from, end)
			for i = end + 1; i < len(src) && src[i] >= 'a' && src[i] <= 'z'; i++ {
			}
			last = `"`
		case r >= '0' && r <= '9':
			from := i
			for i < len(src) && (src[i] == '_' || src[i] == '.' || src[i] >= '0' && src[i] <= '9' || src[i] >= 'a' && src[i] <= 'z' || src[i] >= 'A' && src[i] <= 'Z') {
				i++
			}
			emit(TokNumber, src[from:i], from, i)
			last = "0"
		case isName(r):
			from := i
			for i < len(src) {
				r, n := utf8.DecodeRuneInString(src[i:])
				if !isName(r) {
					break
				}
				i += n
			}
			emit(TokName, src[from:i], from, i)
			last = src[from:i]
		default:
			i += n
			last = string(r)
			if field = ""; r == ':' {
				field = name
			}
			name = ""
			switch {
			case r == '{':
				depth++
			case r == '}' && depth == 0 && len(in) > 0:
				depth, in = in[len(in)-1], in[:len(in)-1]
				template()
			case r == '}':
				depth--
			}
		}
	}
}

func patternMayStart(last string) bool {
	switch last {
	case "", "return", "typeof", "case", "in", "of", "delete", "void", "await", "yield":
		return true
	case ")", "]", "}", `"`, "`", "0", "<":
		return false
	}
	r, _ := utf8.DecodeRuneInString(last)
	return !isName(r)
}

func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	s = jsUnicode.ReplaceAllStringFunc(s, func(m string) string {
		n := rune(0)
		for _, c := range strings.Trim(m[2:], "{}") {
			n = n*16 + rune(strings.IndexRune("0123456789abcdef", unicode.ToLower(c)))
		}
		if !utf8.ValidRune(n) {
			return ""
		}
		return string(n)
	})
	return strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\r`, "\r", `\'`, `'`, `\"`, `"`, "\\`", "`", `\/`, "/").Replace(s)
}

// fold is a text in small letters, byte for byte as long as the text itself.
func fold(s string) string {
	if l := strings.ToLower(s); len(l) == len(s) {
		return l
	}
	return s
}

func digitsOf(s string) string {
	return strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, s)
}

type interval struct{ from, to int }

// kept finds the parts of a text that stand in the code.
func (s *spoken) kept(text string) []interval {
	low := fold(text)
	var out []interval
	for _, l := range s.literals {
		for at := 0; at < len(low); {
			i := strings.Index(low[at:], l)
			if i < 0 {
				break
			}
			from, to := at+i, at+i+len(l)
			if utf8.RuneCountInString(l) > 2 || stands(low, from, to) {
				out = append(out, interval{from, to})
			}
			at = from + 1
		}
	}
	for _, re := range s.patterns {
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			for g := 2; g+1 < len(m); g += 2 {
				if m[g] >= 0 && m[g] < m[g+1] {
					out = append(out, interval{m[g], m[g+1]})
				}
			}
		}
	}
	return joined(out)
}

func joined(in []interval) []interval {
	slices.SortFunc(in, func(a, b interval) int { return a.from - b.from })
	var out []interval
	for _, v := range in {
		if n := len(out); n > 0 && v.from <= out[n-1].to {
			out[n-1].to = max(out[n-1].to, v.to)
			continue
		}
		out = append(out, v)
	}
	return out
}

// stands says whether text[from:to] is not the middle of a longer word or number.
func stands(text string, from, to int) bool {
	kind := func(r rune) int {
		switch {
		case unicode.IsLetter(r) || unicode.IsMark(r):
			return 1
		case unicode.IsDigit(r):
			return 2
		}
		return 0
	}
	first, _ := utf8.DecodeRuneInString(text[from:])
	last, _ := utf8.DecodeLastRuneInString(text[:to])
	before, n := utf8.DecodeLastRuneInString(text[:from])
	if k := kind(first); n > 0 && k > 0 && k == kind(before) {
		return false
	}
	after, n := utf8.DecodeRuneInString(text[to:])
	k := kind(last)
	return n == 0 || k == 0 || k != kind(after)
}
