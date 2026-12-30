package compose

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func (r *reader) words(n *node) (spec.Text, bool) {
	if n.kind != scalar || n.failed || n.asked {
		r.wrong(n, "")
		return nil, false
	}
	return n.text, true
}

func (r *reader) word(n *node) (string, bool) {
	t, ok := r.words(n)
	if !ok {
		return "", false
	}
	s, plain := t.Plain()
	if !plain {
		r.refuse(n, notHere(t), "")
		return "", false
	}
	if n.tag == "!!int" && s == n.raw && !canonical(n) {
		r.refuse(n, spec.BadValue, s)
		return "", false
	}
	return s, true
}

// notHere is why a text of more than words cannot stand where only words can.
func notHere(t spec.Text) spec.Code {
	if slices.ContainsFunc(t, func(p spec.Part) bool { return p.Secret != "" || p.Given != "" }) {
		return spec.SecretHere
	}
	return spec.AddressElsewhere
}

func (r *reader) match(n *node, form *regexp.Regexp) (string, bool) {
	s, ok := r.word(n)
	if ok && !form.MatchString(s) {
		r.refuse(n, spec.BadValue, s)
		return "", false
	}
	return s, ok
}

func (r *reader) items(n *node) []*node {
	if n.kind == none {
		return nil
	}
	if n.kind != list {
		r.wrong(n, "")
		return nil
	}
	if len(n.items) > maxList {
		r.refuse(n, spec.TooMuch, strconv.Itoa(maxList))
		return nil
	}
	return n.items
}

func (r *reader) matches(n *node, form *regexp.Regexp) []string {
	out := []string{}
	for _, item := range r.items(n) {
		if s, ok := r.match(item, form); ok && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func (r *reader) flag(n *node) (value, ok bool) {
	s, ok := r.word(n)
	if !ok {
		return false, false
	}
	switch s {
	case "true", "True", "TRUE":
		return true, true
	case "false", "False", "FALSE":
		return false, true
	}
	r.refuse(n, spec.BadValue, s)
	return false, false
}

func (r *reader) set(to *bool) func(*node) {
	return func(n *node) {
		if v, ok := r.flag(n); ok {
			*to = v
		}
	}
}

func (r *reader) number(n *node, least, most int64) (int64, bool) {
	s, ok := r.word(n)
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v < least {
		r.refuse(n, spec.BadValue, s)
		return 0, false
	}
	if v > most {
		r.refuse(n, spec.AboveLimit, strconv.FormatInt(most, 10))
		return 0, false
	}
	return v, true
}

var size = regexp.MustCompile(`^([0-9]{1,15}(?:\.[0-9]{1,6})?) ?([kKmMgGtT]?)(?:i?[bB])?$`)

func bytesOf(s string) (int64, bool) {
	m := size.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	switch strings.ToLower(m[2]) {
	case "k":
		v *= 1 << 10
	case "m":
		v *= 1 << 20
	case "g":
		v *= 1 << 30
	case "t":
		v *= 1 << 40
	}
	if v > math.MaxInt64/2 {
		return 0, false
	}
	return int64(v), true
}

func (r *reader) size(n *node, least, most int64) (int64, bool) {
	s, ok := r.word(n)
	if !ok {
		return 0, false
	}
	v, good := bytesOf(s)
	if !good || v < least {
		r.refuse(n, spec.BadValue, s)
		return 0, false
	}
	if v > most {
		r.refuse(n, spec.AboveLimit, strconv.FormatInt(most, 10))
		return 0, false
	}
	return v, true
}

func (r *reader) span(n *node, most time.Duration) (time.Duration, bool) {
	s, ok := r.word(n)
	if !ok {
		return 0, false
	}
	if s == "0" {
		return 0, true
	}
	v, err := time.ParseDuration(s)
	if err != nil || v < 0 {
		r.refuse(n, spec.BadValue, s)
		return 0, false
	}
	if v > most {
		r.refuse(n, spec.AboveLimit, most.String())
		return 0, false
	}
	return v, true
}

func (r *reader) cpus(n *node) (int64, bool) {
	s, ok := r.word(n)
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || v < 0 {
		r.refuse(n, spec.BadValue, s)
		return 0, false
	}
	if v*1000 > float64(maxMilliCPU) {
		r.refuse(n, spec.AboveLimit, strconv.FormatInt(maxMilliCPU/1000, 10))
		return 0, false
	}
	return int64(math.Round(v * 1000)), true
}

// line reads a command: a list as it stands, a text cut the way a shell cuts words.
func (r *reader) line(n *node) []spec.Text {
	switch n.kind {
	case none:
		return nil
	case list:
		out := []spec.Text{}
		for _, item := range r.items(n) {
			if t, ok := r.words(item); ok {
				out = append(out, t)
			}
		}
		return out
	}
	t, ok := r.words(n)
	if !ok {
		return nil
	}
	out, closed := cut(t)
	if !closed {
		r.refuse(n, spec.BadValue, "")
		return nil
	}
	return out
}

func cut(t spec.Text) ([]spec.Text, bool) {
	out := []spec.Text{}
	var word spec.Text
	var b strings.Builder
	open, escaped, quote := false, false, rune(0)
	flush := func() {
		if b.Len() > 0 {
			word = append(word, spec.Part{Text: b.String()})
			b.Reset()
		}
	}
	for _, p := range t {
		if p.Text == "" {
			flush()
			word, open = append(word, p), true
			continue
		}
		for _, c := range p.Text {
			switch {
			case escaped:
				if quote == '"' && c != '"' && c != '\\' && c != '$' && c != '`' && c != '\n' {
					b.WriteByte('\\')
				}
				if c != '\n' {
					b.WriteRune(c)
				}
				escaped = false
			case c == '\\' && quote != '\'':
				escaped, open = true, true
			case quote != 0 && c == quote:
				quote = 0
			case quote != 0:
				b.WriteRune(c)
			case c == '\'' || c == '"':
				quote, open = c, true
			case c == ' ' || c == '\t' || c == '\n' || c == '\r':
				if open {
					flush()
					out = append(out, append(spec.Text{}, word...))
					word, open = nil, false
				}
			default:
				b.WriteRune(c)
				open = true
			}
		}
	}
	if open {
		flush()
		out = append(out, append(spec.Text{}, word...))
	}
	return out, !escaped && quote == 0
}
