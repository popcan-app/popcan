package digest

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/textcap"
)

// maxLabels is how many texts a button takes as its own: with more it is a whole screen that can be tapped.
const (
	maxLabels = 8
	maxApart  = 3
	maxText   = 200
	offScreen = " off screen"
)

// controls can be used or hold a state, also where the app does not call them clickable.
var controls = map[string]bool{
	"button": true, "switch": true, "checkbox": true, "radio": true, "option": true, "progress": true, "progressbar": true,
	"slider": true, "field": true, "textbox": true, "dropdown": true, "combobox": true,
}

// placed need their own place also inside a button.
var placed = map[string]bool{"slider": true, "field": true, "textbox": true, "dropdown": true, "combobox": true}

// Control says whether n is something to use, such as a button or a field.
func Control(n agenttools.UINode) bool { return controls[role(n)] }

// Places lists what an agent can read or act on, each with the middle of its place: a button together with the texts
// in it, no groups that have neither, and a resource id only where no other node has it. Every window after the first
// has a line of its own before what is in it.
func Places(root agenttools.UINode, text bool) []string {
	p := places{text: text, ids: map[string]int{}}
	p.count(root, 0)
	p.walk(root, 0)
	return p.out
}

type places struct {
	text bool
	ids  map[string]int
	out  []string
}

func (p *places) count(n agenttools.UINode, depth int) {
	if depth > 60 {
		return
	}
	p.ids[n.Resource]++
	for _, ch := range n.Children {
		p.count(ch, depth+1)
	}
}

func (p *places) walk(n agenttools.UINode, depth int) {
	if len(p.out) >= maxScreen || depth > 60 {
		return
	}
	if n.Class == "window" || n.Class == "display" {
		at := len(p.out)
		for _, ch := range n.Children {
			p.walk(ch, depth+1)
		}
		if n.Class == "window" && at > 0 && len(p.out) > at {
			l := "other window " + textcap.Line(cmpOr(n.Package, "?"), 100)
			if p.text && n.Text != "" {
				l += fmt.Sprintf(" %q", short(n.Text, maxText))
			}
			p.out = slices.Insert(p.out, at, l+place(n))
		}
		return
	}
	var in inside
	rest := n.Children
	if n.Clickable && p.text {
		if in.look(n, depth) {
			rest = in.apart
		} else {
			in.labels = nil
		}
	}
	if l := p.line(n, in.labels); l != "" {
		p.out = append(p.out, l)
	}
	for _, ch := range rest {
		p.walk(ch, depth+1)
	}
}

// inside is what stands in a button: its labels, and what keeps a line of its own.
type inside struct {
	labels []inner
	apart  []agenttools.UINode
}

type inner struct{ text, shown string }

// look answers false when there is more than belongs to one button.
func (in *inside) look(n agenttools.UINode, depth int) bool {
	if depth > 60 {
		return false
	}
	for _, ch := range n.Children {
		r := role(ch)
		if ch.Clickable || ch.Sensitive || ch.Focused || placed[r] {
			if in.apart = append(in.apart, ch); len(in.apart) > maxApart {
				return false
			}
			continue
		}
		own := inner{text: strings.Join(labels(ch), " ")}
		own.shown = quoted(labels(ch))
		if st := state(ch); controls[r] || st != "" {
			own = inner{shown: strings.TrimSpace(r+own.shown) + st}
		}
		if own.shown = strings.TrimSpace(own.shown); own.shown != "" && !slices.Contains(in.labels, own) {
			in.labels = append(in.labels, own)
		}
		if len(in.labels) > maxLabels || !in.look(ch, depth+1) {
			return false
		}
	}
	return true
}

// labels are the text of n and what else names it, such as the hint of a field that is filled in.
func labels(n agenttools.UINode) []string {
	var out []string
	for _, s := range []string{n.Text, cmpOr(n.Desc, n.Name)} {
		if s = short(s, maxText); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func quoted(ls []string) string {
	var b strings.Builder
	for _, l := range ls {
		fmt.Fprintf(&b, " %q", l)
	}
	return b.String()
}

func short(s string, max int) string {
	all := textcap.Line(s, max+1)
	if cut := textcap.Line(all, max); cut != all {
		return cut + "…"
	}
	return all
}

func place(n agenttools.UINode) string {
	b := n.Bounds
	if n.Hidden || b != [4]int{} && (b[2] <= b[0] || b[3] <= b[1]) {
		return offScreen
	}
	return fmt.Sprintf(" @%d,%d", (b[0]+b[2])/2, (b[1]+b[3])/2)
}

// says tells whether text has part in it as whole words, so that "15.00" does not stand for "5.00".
func says(text, part string) bool {
	if part == "" {
		return false
	}
	for at := 0; ; {
		i := strings.Index(text[at:], part)
		if i < 0 {
			return false
		}
		i += at
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(part):])
		if (i == 0 || apart(before)) && (i+len(part) == len(text) || apart(after)) {
			return true
		}
		at = i + len(part)
	}
}

func apart(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune(";:()[]|/\"'", r)
}

func (p *places) line(n agenttools.UINode, in []inner) string {
	id := n.Resource
	if p.ids[id] > 1 {
		id = ""
	}
	if _, after, ok := strings.Cut(id, ":id/"); ok {
		id = after
	}
	var own []string
	if p.text {
		own = labels(n)
	}
	r := role(n)
	if len(own) == 0 && !n.Clickable && !n.Sensitive && !n.Focused && !controls[r] && r != "web" && r != "document" && (p.text || id == "") {
		return ""
	}
	var b strings.Builder
	b.WriteString(r + quoted(own))
	for _, l := range in {
		if slices.ContainsFunc(own, func(s string) bool { return says(s, l.text) }) {
			continue
		}
		b.WriteString(" " + l.shown)
	}
	if id != "" {
		b.WriteString(" id=" + textcap.Line(id, 60))
	}
	b.WriteString(state(n))
	if n.Sensitive {
		b.WriteString(" sensitive")
	}
	if n.Focused {
		b.WriteString(" focused")
	}
	return b.String() + place(n)
}
