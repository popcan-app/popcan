package compose

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var variable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*`)

// skipped are lines that are dropped whole: what stands in them is not looked up.
var skipped = []string{"labels", "logging", "profiles"}

func (r *reader) fill(n *node, depth int) {
	if n.kind == scalar {
		n.text = r.expand(n)
		return
	}
	for _, f := range n.keys {
		if strings.HasPrefix(f.name, "x-") || depth == 2 && slices.Contains(skipped, f.name) {
			raw(f.node)
			continue
		}
		r.fill(f.node, depth+1)
	}
	for _, item := range n.items {
		r.fill(item, depth+1)
	}
}

func raw(n *node) {
	if n.kind == scalar {
		n.text = spec.Plain(n.raw)
	}
	for _, f := range n.keys {
		raw(f.node)
	}
	for _, item := range n.items {
		raw(item)
	}
}

func (r *reader) expand(n *node) spec.Text {
	out, rest := spec.Text{}, n.raw
	var plain strings.Builder
	flush := func() {
		if plain.Len() > 0 {
			out = append(out, spec.Part{Text: plain.String()})
			plain.Reset()
		}
	}
	fail := func(code spec.Code, detail string) spec.Text {
		r.say(spec.Refused, n, code, detail)
		n.failed = true
		return spec.Text{}
	}
	if strings.ContainsRune(n.raw, 0) {
		return fail(spec.BadValue, "")
	}
	for {
		before, after, found := strings.Cut(rest, "$")
		plain.WriteString(before)
		if !found {
			flush()
			return out
		}
		if strings.HasPrefix(after, "$") {
			plain.WriteByte('$')
			rest = after[1:]
			continue
		}
		body, braced := strings.CutPrefix(after, "{")
		name := variable.FindString(body)
		if name == "" || len(name) > maxDetail {
			return fail(spec.BadVariable, "")
		}
		rest = body[len(name):]
		value, known := r.known[name]
		if braced {
			inside, end, closed := strings.Cut(rest, "}")
			if !closed || strings.Contains(inside, "$") {
				return fail(spec.BadVariable, name)
			}
			rest = end
			word, unset := strings.CutPrefix(inside, "-")
			orEmpty := false
			if !unset {
				word, orEmpty = strings.CutPrefix(inside, ":-")
			}
			switch {
			case inside == "":
			case !unset && !orEmpty:
				return fail(spec.BadVariable, name)
			case !known, orEmpty && len(value) == 0:
				value, known = spec.Plain(word), true
			}
		}
		if !known && isReserved(name) {
			return fail(spec.NotGiven, name)
		}
		if !known {
			r.say(spec.Asks, n, spec.UnknownVariable, name)
			n.asked = true
			continue
		}
		if r.answers(name) {
			n.answered = true
			if code := r.take(value); code != "" {
				return fail(code, name)
			}
		}
		for _, p := range value {
			if p.Text == "" {
				flush()
				out = append(out, p)
			} else {
				plain.WriteString(p.Text)
			}
		}
		if plain.Len() > MaxText {
			return fail(spec.TooMuch, "")
		}
	}
}

// take counts an answer each time it is used and says what is wrong with it.
func (r *reader) take(value spec.Text) spec.Code {
	v, _ := value.Plain()
	r.given += len(v)
	switch {
	case strings.ContainsRune(v, 0) || !utf8.ValidString(v):
		return spec.BadValue
	case r.given > MaxText:
		return spec.TooMuch
	}
	return ""
}

// answers says that the value of a variable is the owner's, not Popcan's and not a secret of the file.
func (r *reader) answers(name string) bool {
	_, given := r.vars.Answers[name]
	value := r.known[name]
	return given && !isReserved(name) && (len(value) == 0 || value[0].Secret == "")
}
