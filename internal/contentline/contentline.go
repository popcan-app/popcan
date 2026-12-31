package contentline

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var ErrTooLarge = errors.New("contentline: input over its limits")

type Line struct {
	Group  string
	Name   string
	Params map[string][]string
	Value  string
}

func (l Line) Param(name string) string {
	if v := l.Params[name]; len(v) > 0 {
		return v[0]
	}
	return ""
}

type Limits struct {
	Bytes     int
	Lines     int
	LineBytes int
}

func Parse(data []byte, lim Limits) ([]Line, error) {
	props, err := Read(data, lim)
	if err != nil {
		return nil, err
	}
	out := make([]Line, 0, len(props))
	for _, p := range props {
		if p.Known {
			out = append(out, p.Line)
		}
	}
	return out, nil
}

func parseLine(s string) (l Line, head string, ok bool) {
	i := strings.IndexAny(s, ";:")
	if i <= 0 {
		return Line{}, "", false
	}
	l = Line{Name: strings.ToUpper(s[:i])}
	if g, n, ok := strings.Cut(l.Name, "."); ok {
		l.Group, l.Name = g, n
	}
	if !validName(l.Name) {
		return Line{}, "", false
	}
	rest := s[i:]
	for len(rest) > 0 && rest[0] == ';' {
		rest = rest[1:]
		end := paramEnd(rest)
		if end == len(rest) {
			return Line{}, "", false
		}
		addParam(&l, rest[:end])
		rest = rest[end:]
	}
	if len(rest) == 0 || rest[0] != ':' {
		return Line{}, "", false
	}
	l.Value = rest[1:]
	return l, s[:len(s)-len(rest)], true
}

// paramEnd is where the first parameter of s ends, at a semicolon or colon outside quotes.
func paramEnd(s string) int {
	quoted := false
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"':
			quoted = !quoted
		case !quoted && (c == ';' || c == ':'):
			return i
		}
	}
	return len(s)
}

func validName(n string) bool {
	if n == "" || len(n) > 64 {
		return false
	}
	for _, c := range n {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

func addParam(l *Line, p string) {
	if len(l.Params) >= 32 {
		return
	}
	name, val, ok := strings.Cut(p, "=")
	name = strings.ToUpper(strings.TrimSpace(name))
	if !validName(name) {
		return
	}
	if l.Params == nil {
		l.Params = map[string][]string{}
	}
	if !ok {
		l.Params["TYPE"] = append(l.Params["TYPE"], strings.ToLower(name))
		return
	}
	for _, v := range splitQuoted(val) {
		if name == "TYPE" {
			v = strings.ToLower(v)
		}
		if len(l.Params[name]) < 16 {
			l.Params[name] = append(l.Params[name], v)
		}
	}
}

func splitQuoted(s string) []string {
	var out []string
	var b strings.Builder
	quoted := false
	for _, c := range s {
		switch {
		case c == '"':
			quoted = !quoted
		case c == ',' && !quoted:
			out = append(out, b.String())
			b.Reset()
		default:
			b.WriteRune(c)
		}
	}
	return append(out, b.String())
}

func Unescape(v string) string {
	if !strings.Contains(v, `\`) {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c != '\\' || i+1 == len(v) {
			b.WriteByte(c)
			continue
		}
		i++
		switch v[i] {
		case 'n', 'N':
			b.WriteByte('\n')
		default:
			b.WriteByte(v[i])
		}
	}
	return b.String()
}

func Split(v string, sep byte) []string {
	var out []string
	start := 0
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '\\':
			i++
		case sep:
			out = append(out, v[start:i])
			start = i + 1
		}
	}
	return append(out, v[start:])
}

func Escape(v string) string {
	r := strings.NewReplacer(`\`, `\\`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`, ",", `\,`, ";", `\;`)
	return r.Replace(v)
}

func Fold(line string) string {
	if len(line) <= 75 {
		return line + "\r\n"
	}
	var b strings.Builder
	width := 75
	for len(line) > width {
		cut := width
		for cut > 0 && !utf8.RuneStart(line[cut]) {
			cut--
		}
		if cut == 0 {
			cut = width
		}
		b.WriteString(line[:cut])
		b.WriteString("\r\n ")
		line = line[cut:]
		width = 74
	}
	b.WriteString(line)
	b.WriteString("\r\n")
	return b.String()
}
