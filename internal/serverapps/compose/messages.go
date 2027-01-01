package compose

import (
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var sendingBlocks = []string{"messages", "mail"}

// sendings reads a block that is one page of the app or a list of them.
func (r *reader) sendings(to *[]spec.Sending) func(*node) {
	return func(n *node) {
		r.packed(n, func() {
			for _, item := range r.oneOrMore(n) {
				*to = append(*to, r.sending(item))
			}
		})
	}
}

func (r *reader) oneOrMore(n *node) []*node {
	if n.kind == list {
		return r.items(n)
	}
	return []*node{n}
}

func (r *reader) sending(n *node) spec.Sending {
	s, heads := spec.Sending{}, map[string]string{}
	if n.empty() {
		r.wrong(n, "")
		return s
	}
	r.strict(n, map[string]func(*node){
		"at":    func(n *node) { s.At, _ = r.word(n) },
		"with":  func(n *node) { s.With = r.plainList(n) },
		"set":   func(n *node) { s.Set = r.setWith(n, spec.GivenMailHost, spec.GivenMailPort, spec.GivenMailFrom) },
		"heads": func(n *node) { heads = r.plainMap(n) },
		"there": r.stepInto(&s.There),
		"do":    r.stepsInto(&s.Do),
		"check": r.stepInto(&s.Check),
		"try":   r.stepInto(&s.Try),
	})
	withHeads(heads, s.There, s.Check, s.Try)
	for i := range s.Do {
		withHeads(heads, &s.Do[i])
	}
	return s
}

// alone is the path as the file has it, where a block is no list.
func alone(pack *node, path string) string {
	for _, name := range sendingBlocks {
		block := packBlock + ".setup." + name
		if rest, ok := strings.CutPrefix(path, block+"[0]"); ok {
			if n := pack.get("setup").get(name); n != nil && n.kind != list {
				return block + rest
			}
		}
	}
	return path
}

// cutSendings takes out every page that is off, or needs something that is.
func (r *reader) cutSendings(setup *node, off map[string]bool) {
	for _, name := range sendingBlocks {
		n := setup.get(name)
		if n == nil {
			continue
		}
		gone := func(n *node) bool {
			set := n.get("set")
			had := set != nil && len(set.keys) > 0
			set.leave(off)
			return r.awaySteps(n, off) || had && len(set.keys) == 0
		}
		if n.kind != list {
			if gone(n) {
				setup.leave(map[string]bool{name: true})
			}
			continue
		}
		if n.leaveItems(gone); n.empty() {
			setup.leave(map[string]bool{name: true})
		}
	}
}

// awaySteps says that a setting or a page to write from asks, or needs, something that is off.
func (r *reader) awaySteps(n *node, off map[string]bool) bool {
	with := n.get("with")
	return off[n.get("at").plain()] || runsIn(n, off) || with != nil && slices.ContainsFunc(with.items, func(id *node) bool { return r.away[id.plain()] })
}
