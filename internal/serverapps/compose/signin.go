package compose

import (
	"maps"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/textcap"
)

const popcanBlock = "x-popcan"

func (r *reader) signIn(n *node) {
	s := &spec.OneSignIn{}
	r.packed(n, func() {
		text := func(to *string) func(*node) {
			return func(n *node) { *to, _ = r.word(n) }
		}
		r.strict(n, map[string]func(*node){
			"way":     func(n *node) { v, _ := r.word(n); s.Way = spec.SignInWay(v) },
			"back":    func(n *node) { s.Back = r.plainList(n) },
			"form":    text(&s.Form),
			"set":     func(n *node) { s.Set = r.signInSet(n) },
			"own":     r.stepInto(&s.Own),
			"filled":  r.stepInto(&s.Filled),
			"enable":  r.stepsInto(&s.Enable),
			"still":   r.stepInto(&s.Still),
			"renew":   r.stepsInto(&s.Renew),
			"round":   r.stepsInto(&s.Round),
			"who":     r.stepInto(&s.Who),
			"after":   r.stepsInto(&s.After),
			"store":   func(n *node) { s.Store = r.plainMap(n) },
			"cookies": func(n *node) { s.Cookies = r.plainMap(n) },
		})
	})
	r.plan.OneSignIn = s
}

func (r *reader) settings(n *node) {
	r.packed(n, func() {
		for _, item := range r.items(n) {
			s := spec.Setting{}
			r.strict(item, map[string]func(*node){
				"name": func(n *node) { s.Name, _ = r.word(n) },
				"says": func(n *node) {
					v, _ := r.word(n)
					if s.Says = textcap.Line(v, len(v)); s.Says == "" {
						r.refuse(n, spec.BadValue, "says")
					}
				},
				"there": r.stepInto(&s.There),
				"do":    r.stepsInto(&s.Do),
				"check": r.stepInto(&s.Check),
			})
			r.plan.Settings = append(r.plan.Settings, s)
		}
	})
}

// packed reads a block whose lines stand in no guide yet.
func (r *reader) packed(n *node, read func()) {
	was, before := r.trace, r.refusals()
	r.trace = nil
	if n.empty() {
		r.wrong(n, "")
	} else {
		read()
	}
	r.trace, r.unruly = was, r.unruly || r.refusals() > before
}

func (r *reader) refusals() (out int) {
	for _, l := range r.lines {
		if l.Answer == spec.Refused {
			out++
		}
	}
	return out
}

func (r *reader) signInSet(n *node) map[string][]spec.Var {
	was := maps.Clone(r.known)
	for _, name := range []string{spec.GivenIssuer, spec.GivenClient, spec.GivenSecret} {
		r.known[name] = spec.Text{{Given: name}}
	}
	defer func() { r.known = was }()
	out := map[string][]spec.Var{}
	r.setInto(out, n)
	return out
}

func (r *reader) stepInto(to **spec.Step) func(*node) {
	return func(n *node) {
		s := r.signInStep(n)
		*to = &s
	}
}

func (r *reader) stepsInto(to *[]spec.Step) func(*node) {
	return func(n *node) {
		for _, item := range r.items(n) {
			*to = append(*to, r.signInStep(item))
		}
	}
}

func (r *reader) signInStep(n *node) spec.Step {
	s := spec.Step{}
	if n.empty() {
		r.wrong(n, "")
		return s
	}
	text := func(to *string) func(*node) {
		return func(n *node) { *to, _ = r.word(n) }
	}
	r.strict(n, map[string]func(*node){
		"method": text(&s.Method),
		"path":   text(&s.Path),
		"heads":  func(n *node) { s.Heads = r.plainMap(n) },
		"body":   text(&s.Body),
		"form":   func(n *node) { s.Form = r.plainMap(n) },
		"status": func(n *node) {
			if v, ok := r.number(n, 200, 599); ok {
				s.Status = int(v)
			}
		},
		"has":    func(n *node) { s.Has = r.plainList(n) },
		"lacks":  func(n *node) { s.Lacks = r.plainList(n) },
		"keep":   func(n *node) { s.Keep = r.plainMap(n) },
		"from":   text(&s.From),
		"leads":  text(&s.Leads),
		"popcan": text(&s.Popcan),
	})
	return s
}

func (r *reader) plainList(n *node) []string {
	out := []string{}
	for _, item := range r.items(n) {
		if v, ok := r.word(item); ok {
			out = append(out, v)
		}
	}
	return out
}

func (r *reader) plainMap(n *node) map[string]string {
	out := map[string]string{}
	r.each(n, r.eachName(n, func(key string, _, n *node) {
		if v, ok := r.word(n); ok {
			out[key] = v
		}
	}))
	return out
}

// signInRules says at the line that breaks a rule which one it is.
func (r *reader) signInRules(popcan *node) {
	if r.unruly || popcan == nil {
		return
	}
	for _, f := range r.plan.SignInFaults() {
		r.refuse(nearest(popcan, popcanBlock+"."+f.Path), f.Code, f.Detail)
	}
}

// nearest is the node of a path, else the last one on the way to it.
func nearest(n *node, path string) *node {
	at := n
	for _, f := range n.keys {
		if f.node.path == path || strings.HasPrefix(path, f.node.path+".") || strings.HasPrefix(path, f.node.path+"[") {
			at = nearest(f.node, path)
			if at == f.node {
				key := *f.node
				key.line, key.column = f.at.line, f.at.column
				return &key
			}
			return at
		}
	}
	for _, item := range n.items {
		if item.path == path || strings.HasPrefix(path, item.path+".") {
			return nearest(item, path)
		}
	}
	return at
}
