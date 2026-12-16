package applive

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type tokKind int

const (
	tIdent tokKind = iota
	tString
	tNumber
	tParam
	tPunct
)

type token struct {
	kind       tokKind
	text       string
	start, end int
}

const (
	maxSQL    = 16 << 10
	maxTokens = 4096
	maxArgs   = 32
	maxArg    = 4096
)

func isIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func tokenize(q string) ([]token, error) {
	if q == "" || len(q) > maxSQL || !utf8.ValidString(q) || strings.ContainsRune(q, 0) {
		return nil, ErrInvalid
	}
	return scan(q)
}

func scan(q string) ([]token, error) {
	var out []token
	for i := 0; i < len(q); {
		if len(out) > maxTokens {
			return nil, ErrInvalid
		}
		c := q[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		case c == '-' && i+1 < len(q) && q[i+1] == '-':
			n := strings.IndexByte(q[i:], '\n')
			if n < 0 {
				i = len(q)
			} else {
				i += n + 1
			}
		case c == '/' && i+1 < len(q) && q[i+1] == '*':
			n := strings.Index(q[i+2:], "*/")
			if n < 0 {
				return nil, ErrInvalid
			}
			i += n + 4
		case c == '\'' || c == '"' || c == '`' || c == '[':
			closer := c
			if c == '[' {
				closer = ']'
			}
			var b strings.Builder
			j := i + 1
			for {
				if j >= len(q) {
					return nil, ErrInvalid
				}
				if q[j] == closer {
					if closer != ']' && j+1 < len(q) && q[j+1] == closer {
						b.WriteByte(closer)
						j += 2
						continue
					}
					break
				}
				b.WriteByte(q[j])
				j++
			}
			kind := tIdent
			if c == '\'' {
				kind = tString
			}
			out = append(out, token{kind: kind, text: b.String(), start: i, end: j + 1})
			i = j + 1
		case (c == 'x' || c == 'X') && i+1 < len(q) && q[i+1] == '\'':
			j := strings.IndexByte(q[i+2:], '\'')
			if j < 0 {
				return nil, ErrInvalid
			}
			out = append(out, token{kind: tString, start: i, end: i + j + 3})
			i += j + 3
		case c >= '0' && c <= '9' || c == '.' && i+1 < len(q) && q[i+1] >= '0' && q[i+1] <= '9':
			j := i + 1
			for j < len(q) && (isIdentByte(q[j]) || q[j] == '.' || (q[j] == '+' || q[j] == '-') && (q[j-1] == 'e' || q[j-1] == 'E')) {
				j++
			}
			out = append(out, token{kind: tNumber, text: q[i:j], start: i, end: j})
			i = j
		case c == '?' || c == ':' || c == '@' || c == '$':
			j := i + 1
			for j < len(q) && isIdentByte(q[j]) {
				j++
			}
			out = append(out, token{kind: tParam, text: q[i:j], start: i, end: j})
			i = j
		case isIdentByte(c):
			j := i + 1
			for j < len(q) && isIdentByte(q[j]) {
				j++
			}
			out = append(out, token{kind: tIdent, text: q[i:j], start: i, end: j})
			i = j
		default:
			out = append(out, token{kind: tPunct, text: q[i : i+1], start: i, end: i + 1})
			i++
		}
	}
	for len(out) > 0 && out[len(out)-1].kind == tPunct && out[len(out)-1].text == ";" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return nil, ErrInvalid
	}
	return out, nil
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func keyword(t token, words ...string) bool {
	return t.kind == tIdent && slices.Contains(words, lower(t.text))
}

// checkSQL accepts one read statement; with sensitive names it also refuses any mention
// of them and every column wildcard whose columns could come out under other names.
func checkSQL(toks []token, sensitive func(string) bool) error {
	if !keyword(toks[0], "select", "with", "values") {
		return ErrStatement
	}
	depth, selects := 0, 0
	for i, t := range toks {
		switch {
		case t.kind == tPunct && t.text == ";":
			return ErrStatement
		case t.kind == tPunct && t.text == "(":
			depth++
		case t.kind == tPunct && t.text == ")":
			depth--
			if depth < 0 {
				return ErrInvalid
			}
		}
		if sensitive == nil {
			continue
		}
		if (t.kind == tIdent || t.kind == tString) && sensitive(t.text) {
			return ErrCredential
		}
		if depth == 0 && keyword(t, "select") {
			selects++
		}
		if t.kind == tPunct && t.text == "*" && i > 0 {
			p := toks[i-1]
			wild := keyword(p, "select", "distinct", "all") || p.kind == tPunct && (p.text == "," || p.text == ".")
			if wild && (depth > 0 || selects != 1) {
				return ErrCredential
			}
		}
	}
	return nil
}

func literal(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "NULL", nil
	case bool:
		if x {
			return "1", nil
		}
		return "0", nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return "", ErrInvalid
		}
		if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
			return strconv.FormatInt(int64(x), 10), nil
		}
		return strconv.FormatFloat(x, 'g', -1, 64), nil
	case int:
		return strconv.Itoa(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case string:
		if len(x) > maxArg || !utf8.ValidString(x) || strings.ContainsRune(x, 0) {
			return "", ErrInvalid
		}
		return "'" + strings.ReplaceAll(x, "'", "''") + "'", nil
	}
	return "", ErrInvalid
}

func BindReadSQL(q string, args []any) (string, error) {
	toks, err := tokenize(q)
	if err != nil {
		return "", err
	}
	if err := checkSQL(toks, nil); err != nil {
		return "", err
	}
	return bind(q, toks, args)
}

func touches(c byte) bool { return !strings.ContainsRune(" \t\n\r\f\v(),", rune(c)) }

func bind(q string, toks []token, args []any) (string, error) {
	if len(args) > maxArgs {
		return "", ErrInvalid
	}
	var b strings.Builder
	last, n := 0, 0
	for _, t := range toks {
		if t.kind != tParam {
			continue
		}
		if t.text != "?" || n >= len(args) {
			return "", ErrInvalid
		}
		lit, err := literal(args[n])
		if err != nil {
			return "", err
		}
		b.WriteString(q[last:t.start])
		if t.start > 0 && touches(q[t.start-1]) {
			b.WriteByte(' ')
		}
		b.WriteString(lit)
		if t.end < len(q) && touches(q[t.end]) && q[t.end] != '?' {
			b.WriteByte(' ')
		}
		last, n = t.end, n+1
	}
	if n != len(args) {
		return "", ErrInvalid
	}
	b.WriteString(q[last:])
	return b.String(), nil
}
