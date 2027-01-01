package digest

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/textcap"
)

// maxLabels is how many texts a button takes as its own: with more it is a whole screen that can be tapped.
const (
	maxLabels = 8
	maxApart  = 3
)

// Places lists what an agent can read or act on, each with the middle of its place: a button together with the texts
// in it, no groups that have neither, and a resource id only where no other node has it.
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
		for _, ch := range n.Children {
			p.walk(ch, depth+1)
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
	labels []string
	apart  []agenttools.UINode
}

// look answers false when there is more than belongs to one button.
func (in *inside) look(n agenttools.UINode, depth int) bool {
	if depth > 60 {
		return false
	}
	for _, ch := range n.Children {
		if ch.Clickable || ch.Sensitive || ch.Focused {
			if in.apart = append(in.apart, ch); len(in.apart) > maxApart {
				return false
			}
			continue
		}
		own := ""
		if l := label(ch); l != "" {
			own = strconv.Quote(l)
		}
		if r := role(ch); stateful[r] {
			own = strings.TrimSpace(r + " " + own)
			if ch.Checked {
				own += " checked"
			}
		}
		if own != "" && !slices.Contains(in.labels, own) {
			in.labels = append(in.labels, own)
		}
		if len(in.labels) > maxLabels || !in.look(ch, depth+1) {
			return false
		}
	}
	return true
}

var stateful = map[string]bool{"switch": true, "checkbox": true, "radio": true, "progress": true, "slider": true, "field": true}

func label(n agenttools.UINode) string {
	if n.Text != "" {
		return textcap.Line(n.Text, 60)
	}
	return textcap.Line(n.Desc, 60)
}

func (p *places) line(n agenttools.UINode, labels []string) string {
	id := n.Resource
	if p.ids[id] > 1 {
		id = ""
	}
	if _, after, ok := strings.Cut(id, ":id/"); ok {
		id = after
	}
	own := ""
	if p.text {
		own = label(n)
	}
	r := role(n)
	if own == "" && !n.Clickable && !n.Sensitive && !n.Focused && !stateful[r] && r != "web" && (p.text || id == "") {
		return ""
	}
	var b strings.Builder
	b.WriteString(r)
	if own != "" {
		fmt.Fprintf(&b, " %q", own)
	}
	for _, l := range labels {
		if in, err := strconv.Unquote(l); err == nil && own != "" && strings.Contains(own, in) {
			continue
		}
		b.WriteString(" " + l)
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
	fmt.Fprintf(&b, " @%d,%d", (n.Bounds[0]+n.Bounds[2])/2, (n.Bounds[1]+n.Bounds[3])/2)
	return b.String()
}
