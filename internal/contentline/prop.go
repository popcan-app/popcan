package contentline

import (
	"bytes"
	"strings"
)

// Prop is a line as somebody wrote it. Its bytes stay as they are until it is changed.
type Prop struct {
	Line
	// Known is false for a line that is no property. It only has its bytes.
	Known bool
	head  string
	raw   string
}

const lineEnd = "\r\n"

// Read keeps every line with its folds, also those it cannot read. Only line ends become CRLF, and blank lines go.
func Read(data []byte, lim Limits) ([]Prop, error) {
	if len(data) > lim.Bytes {
		return nil, ErrTooLarge
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var out []Prop
	var cur, folded []byte
	flush := func() error {
		if len(cur) == 0 {
			return nil
		}
		if len(cur) > lim.LineBytes || len(out) >= lim.Lines {
			return ErrTooLarge
		}
		out = append(out, propOf(string(cur), folded))
		cur, folded = cur[:0], folded[:0]
		return nil
	}
	for raw := range bytes.SplitSeq(data, []byte("\n")) {
		raw = bytes.TrimRight(raw, "\r")
		soft := bytes.HasSuffix(cur, []byte("=")) && encoded(cur, "QUOTED-PRINTABLE")
		if soft || len(raw) > 0 && (raw[0] == ' ' || raw[0] == '\t') {
			if len(cur)+len(raw) > lim.LineBytes+1 {
				return nil, ErrTooLarge
			}
			if len(cur) > 0 {
				if len(folded) == 0 {
					folded = append(append(folded, cur...), lineEnd...)
				}
				folded = append(append(folded, raw...), lineEnd...)
			}
			if soft {
				cur = append(cur[:len(cur)-1], raw...)
			} else {
				cur = append(cur, raw[1:]...)
			}
			continue
		}
		if err := flush(); err != nil {
			return nil, err
		}
		if len(raw) > lim.LineBytes {
			return nil, ErrTooLarge
		}
		if len(raw) == 0 && len(out) > 0 && encoded([]byte(out[len(out)-1].head+":"), "BASE64") {
			// vCard 2.1 ends a picture with a blank line.
			out[len(out)-1].raw = strings.TrimRight(out[len(out)-1].raw, lineEnd) + lineEnd + lineEnd
		}
		cur = append(cur, raw...)
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return out, nil
}

func propOf(text string, folded []byte) Prop {
	raw := string(folded)
	if raw == "" {
		raw = text + lineEnd
		text = raw[:len(text)]
	}
	l, head, ok := parseLine(text)
	return Prop{Line: l, Known: ok, head: head, raw: raw}
}

// encoded says that the parameters of a line name an encoding of vCard 2.1.
func encoded(line []byte, name string) bool {
	const longest = 400
	head := line[:min(len(line), longest)]
	i := bytes.IndexByte(head, ':')
	return i > 0 && bytes.Contains(bytes.ToUpper(head[:i]), []byte(name))
}

// NewProp makes a line of a name with its parameters and a value that is escaped already.
func NewProp(head, value string) Prop {
	text := head + ":" + value
	l, h, ok := parseLine(text)
	p := Prop{Line: l, Known: ok, head: h}
	if encoded([]byte(text), "QUOTED-PRINTABLE") {
		p.raw = foldQuoted(text, len(head)+1)
	} else {
		p.raw = Fold(text)
	}
	return p
}

// foldQuoted breaks a line as quoted-printable does, with "=" at the end and nothing before what follows. The first bytes stay together.
func foldQuoted(line string, first int) string {
	const width = 74
	var b strings.Builder
	for cut := max(width, first); len(line) > cut+1; cut = width {
		if i := strings.LastIndexByte(line[max(cut-2, first):cut], '='); i >= 0 {
			cut = max(cut-2, first) + i
		}
		b.WriteString(line[:cut] + "=" + lineEnd)
		line, first = line[cut:], 0
	}
	return b.String() + line + lineEnd
}

func (p Prop) Raw() string { return p.raw }

// Written are the parameters as they were written, such as TYPE="a,b".
func (p Prop) Written() []string {
	var out []string
	_, rest, ok := strings.Cut(p.head, ";")
	for ok {
		end := paramEnd(rest)
		out = append(out, rest[:end])
		if ok = end < len(rest); ok {
			rest = rest[end+1:]
		}
	}
	return out
}

// With gives the property another value. Parameters named in drop go, those in add come behind the others.
func (p Prop) With(value string, drop []string, add ...string) Prop {
	name, _, _ := strings.Cut(p.head, ";")
	var b strings.Builder
	b.WriteString(name)
	for _, w := range p.Written() {
		n, _, _ := strings.Cut(w, "=")
		gone := false
		for _, d := range drop {
			gone = gone || strings.EqualFold(strings.TrimSpace(n), d)
		}
		if !gone {
			b.WriteString(";" + w)
		}
	}
	for _, a := range add {
		b.WriteString(";" + a)
	}
	return NewProp(b.String(), value)
}

// Grouped is the property in another group, or in none.
func (p Prop) Grouped(group string) Prop {
	name, rest, more := strings.Cut(p.head, ";")
	if _, n, ok := strings.Cut(name, "."); ok {
		name = n
	}
	if group != "" {
		name = group + "." + name
	}
	if more {
		name += ";" + rest
	}
	return NewProp(name, p.Value)
}

// Quote makes a parameter value of any text.
func Quote(v string) string {
	v = strings.NewReplacer("^", "^^", "\r", "", "\n", "^n", `"`, "^'").Replace(v)
	if strings.ContainsAny(v, ";:, ") {
		return `"` + v + `"`
	}
	return v
}

// Unquote reads the escapes RFC 6868 has for parameter values.
func Unquote(v string) string {
	if !strings.Contains(v, "^") {
		return v
	}
	return strings.NewReplacer("^^", "^", "^n", "\n", "^'", `"`).Replace(v)
}
