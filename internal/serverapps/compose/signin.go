package compose

import (
	"maps"
	"regexp"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	popcanBlock = "x-popcan"
	packBlock   = "x-popcan-pack"
)

var sharedHead = regexp.MustCompile(`^(.*\.(?:settings|messages|mail)(?:\[\d+\])?)\.(?:there|check|try|do\[\d+\](?:\.unless)?)\.heads\.`)

// pack reads the block that a pack adds to its file: its name, and what Popcan does in the app after the start.
func (r *reader) pack(n *node) {
	if n == nil {
		return
	}
	title := ""
	r.strict(n, map[string]func(*node){
		"title": r.said(&title, maxTitle),
		"setup": func(n *node) {
			if n.empty() {
				r.wrong(n, "")
				return
			}
			r.strict(n, map[string]func(*node){"signin": r.signIn, "settings": r.settings, "messages": r.sendings(&r.plan.Messages), "mail": r.sendings(&r.plan.Mail)})
		},
	})
	if title != "" {
		r.plan.Title = title
	}
}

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
			"fixed":   func(n *node) { s.Fixed, _ = r.flag(n) },
			"set":     func(n *node) { s.Set = r.setWith(n, spec.GivenIssuer, spec.GivenClient, spec.GivenSecret) },
			"own":     r.stepInto(&s.Own),
			"filled":  r.stepInto(&s.Filled),
			"enable":  r.stepsInto(&s.Enable),
			"still":   r.stepInto(&s.Still),
			"renew":   r.stepsInto(&s.Renew),
			"link":    r.stepsInto(&s.Link),
			"person":  r.stepsInto(&s.Person),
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
			s, heads := spec.Setting{}, map[string]string{}
			r.strict(item, map[string]func(*node){
				"name": func(n *node) { s.Name, _ = r.word(n) },
				"says": func(n *node) {
					v, _ := r.word(n)
					if s.Says = textcap.Line(v, len(v)); s.Says == "" {
						r.refuse(n, spec.BadValue, "says")
					}
				},
				"at":    func(n *node) { s.At, _ = r.word(n) },
				"with":  func(n *node) { s.With = r.plainList(n) },
				"heads": func(n *node) { heads = r.plainMap(n) },
				"there": r.stepInto(&s.There),
				"do":    r.stepsInto(&s.Do),
				"check": r.stepInto(&s.Check),
			})
			withHeads(heads, s.There, s.Check)
			for i := range s.Do {
				withHeads(heads, &s.Do[i])
			}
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

// setWith reads variables that may also name these values of Popcan.
func (r *reader) setWith(n *node, given ...string) map[string][]spec.Var {
	was := maps.Clone(r.known)
	for _, name := range given {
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
		"merge":  func(n *node) { s.Merge = r.merge(n) },
		"run":    func(n *node) { s.Run = r.runs(n) },
		"unless": r.stepInto(&s.Unless),
	})
	return s.WithDefaults()
}

func (r *reader) merge(n *node) *spec.Merge {
	m := &spec.Merge{}
	text := func(to *string) func(*node) {
		return func(n *node) { *to, _ = r.word(n) }
	}
	r.strict(n, map[string]func(*node){
		"path": text(&m.Path), "put": text(&m.Put), "with": text(&m.With), "when": func(n *node) { m.When = r.plainList(n) },
	})
	return m
}

func (r *reader) runs(n *node) *spec.Run {
	x := &spec.Run{}
	text := func(to *string) func(*node) {
		return func(n *node) { *to, _ = r.word(n) }
	}
	r.strict(n, map[string]func(*node){
		"service": text(&x.Service), "user": text(&x.User), "args": func(n *node) { x.Args = r.plainList(n) }, "input": text(&x.Input),
		"exit": func(n *node) {
			for _, item := range r.items(n) {
				if v, ok := r.number(item, 0, 255); ok {
					x.Exit = append(x.Exit, int(v))
				}
			}
		},
	})
	return x
}

// withHeads gives every request the heads all of them share. One a step sets itself stays.
func withHeads(heads map[string]string, steps ...*spec.Step) {
	for _, q := range steps {
		if q == nil {
			continue
		}
		withHeads(heads, q.Unless)
		if q.Path == "" && q.Merge == nil {
			continue
		}
		own := map[string]bool{}
		for name := range q.Heads {
			own[strings.ToLower(name)] = true
		}
		for name, value := range heads {
			if own[strings.ToLower(name)] {
				continue
			}
			if q.Heads == nil {
				q.Heads = map[string]string{}
			}
			q.Heads[name] = value
		}
	}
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
func (r *reader) signInRules(popcan, pack *node) {
	if r.unruly || pack == nil {
		return
	}
	for _, f := range r.plan.SignInFaults() {
		root, path := pack, packBlock+".setup."+f.Path
		if strings.HasPrefix(f.Path, "secrets.") {
			root, path = popcan, popcanBlock+"."+f.Path
		}
		path = alone(pack, path)
		at := nearest(root, path)
		if at.path != path && sharedHead.MatchString(path) {
			// A head all steps of a setting share stands there and not in the step.
			if all := nearest(root, sharedHead.ReplaceAllString(path, "$1.heads.")); strings.Contains(all.path, ".heads") {
				at = all
			}
		}
		r.refuse(at, f.Code, f.Detail)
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
