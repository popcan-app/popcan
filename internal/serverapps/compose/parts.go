package compose

import (
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/textcap"
)

const partValue = "PopcanPart_"

// parts reads what can be switched on and off, and takes out what belongs to a part that is off, and whatever names it,
// before anything else is read. A service under a profile that is no part is left out too, as docker compose does unless
// somebody asks for it, and nothing it says is looked at.
func (r *reader) parts(base, over *node) {
	defined, needs := r.define(base, over)
	uses := r.chosen(over, defined)
	root := whole(base, over)
	services := root.get("services")
	member, left, off := map[string]string{}, map[string]bool{}, map[string]bool{}
	fixed := false
	if services != nil {
		for _, s := range services.keys {
			at, names := profilesOf(s.node)
			i := slices.IndexFunc(defined, func(p spec.AppPart) bool { return slices.Contains(names, p.ID) })
			switch {
			case len(names) == 0:
				fixed = true
			case i < 0:
				r.say(spec.Dropped, at, spec.OnlyOnRequest, strings.Join(names, ", "))
				left[s.name] = true
			default:
				if len(names) > 1 {
					r.refuse(at, spec.TwoParts, s.name)
				}
				p := &defined[i]
				p.Use = r.everything || uses[p.ID]
				p.Services = append(p.Services, s.name)
				member[s.name] = p.ID
				if !p.Use {
					off[s.name] = true
				}
			}
		}
	}
	r.away = map[string]bool{}
	for _, p := range defined {
		slices.Sort(p.Services)
		on := r.everything || uses[p.ID]
		r.known[partValue+p.ID] = spec.Plain(strconv.FormatBool(on))
		if !on {
			r.away[p.ID] = true
		}
	}
	r.plan.Parts = defined
	if len(defined) > 0 {
		r.partRules(root, base.get(popcanBlock).get("parts"), needs, member, left, fixed)
	}
	if services != nil && len(services.keys)-len(left) > MaxServices {
		r.refuse(services, spec.TooMuch, "services")
		off = map[string]bool{}
	}
	slots := awaySlots(root, off)
	if len(off) > 0 {
		r.all = newReader(r.input, r.vars)
		r.all.everything = true
		r.all.read(r.input)
	}
	for _, at := range []*node{base, over} {
		at.get("services").leave(left)
		at.get("services").leave(off)
		r.cut(at, off)
		at.get(popcanBlock).get("storage").leave(slots)
		if n := at.get("services"); n != nil {
			for _, s := range n.keys {
				if member[s.name] != "" {
					s.node.leave(map[string]bool{"profiles": true})
				}
			}
		}
	}
}

// define reads the parts of the file, and where each names what it needs.
func (r *reader) define(base, over *node) ([]spec.AppPart, map[string]*node) {
	needs := map[string]*node{}
	n := base.get(popcanBlock).get("parts")
	if n == nil || over.get(popcanBlock) != nil && over.get(popcanBlock).op != "" {
		return nil, needs
	}
	raw(n)
	var out []spec.AppPart
	if len(n.keys) > spec.MaxParts {
		r.refuse(n, spec.TooMuch, strconv.Itoa(spec.MaxParts))
		return nil, needs
	}
	r.each(n, r.eachName(n, func(key string, at, n *node) {
		if !spec.ValidPart(key) {
			r.refuse(at, spec.BadName, key)
			return
		}
		p := spec.AppPart{ID: key, Services: []string{}}
		r.strict(n, map[string]func(*node){
			"name":    r.said(&p.Name, spec.MaxPartName),
			"text":    r.said(&p.Text, spec.MaxPartText),
			"default": func(n *node) { _, _ = r.flag(n) },
			"needs":   func(n *node) { p.Needs, needs[key] = once(r.plainList(n)), n },
			"use":     func(n *node) { r.refuse(n, spec.WrongPlace, "use") },
		})
		for _, name := range []string{"name", "text"} {
			if n.get(name) == nil {
				r.refuse(at, spec.Missing, name)
			}
		}
		if len(p.Needs) == 0 {
			p.Needs = nil
		}
		out = append(out, p)
	}))
	return out, needs
}

// said reads words for the owner.
func (r *reader) said(to *string, most int) func(*node) {
	return func(n *node) {
		v, ok := r.word(n)
		if !ok {
			return
		}
		switch *to = textcap.Line(v, len(v)); {
		case *to == "":
			r.refuse(n, spec.BadValue, v)
		case utf8.RuneCountInString(*to) > most:
			r.refuse(n, spec.AboveLimit, strconv.Itoa(most))
		}
	}
}

// chosen reads which parts the owner has on. No line means off.
func (r *reader) chosen(over *node, defined []spec.AppPart) map[string]bool {
	uses := map[string]bool{}
	n := over.get(popcanBlock).get("parts")
	if n == nil {
		return uses
	}
	raw(n)
	switch {
	case n.op != "":
		r.refuse(n, spec.WrongPlace, "parts")
		return uses
	case n.kind != mapping && n.kind != none:
		r.wrong(n, "")
		return uses
	}
	for _, f := range n.keys {
		if !slices.ContainsFunc(defined, func(p spec.AppPart) bool { return p.ID == f.name }) {
			r.say(spec.Dropped, f.at, spec.UnknownPart, f.name)
			continue
		}
		if f.node.op != "" || f.node.kind != mapping && f.node.kind != none {
			r.refuse(f.at, spec.WrongPlace, f.name)
			continue
		}
		for _, line := range f.node.keys {
			if line.name != "use" {
				r.refuse(line.at, spec.WrongPlace, line.name)
				continue
			}
			uses[f.name], _ = r.flag(line.node)
		}
	}
	return uses
}

// profilesOf are the profiles of a service, none when they are not a list of names.
func profilesOf(service *node) (*node, []string) {
	for _, f := range service.keys {
		if f.name != "profiles" || f.node.kind != list {
			continue
		}
		var names []string
		for _, item := range f.node.items {
			if item.kind != scalar || item.tag != "!!str" {
				return f.at, nil
			}
			names = append(names, item.raw)
		}
		return f.at, names
	}
	return nil, nil
}

// partRules holds the whole file against the rules of parts, whichever are on.
func (r *reader) partRules(root, defined *node, needs map[string]*node, member map[string]string, left map[string]bool, fixed bool) {
	services := root.get("services")
	for _, p := range r.plan.Parts {
		if len(p.Services) == 0 {
			r.refuse(defined.key(p.ID), spec.EmptyPart, p.ID)
		}
		if len(p.Needs) > spec.MaxPartNeeds {
			r.refuse(needs[p.ID], spec.TooMuch, strconv.Itoa(spec.MaxPartNeeds))
		}
		for _, id := range p.Needs {
			_, known := r.plan.Part(id)
			switch {
			case id == p.ID:
				r.refuse(needs[p.ID], spec.NeedsItself, id)
			case !known:
				r.refuse(needs[p.ID], spec.UnknownPart, id)
			}
		}
	}
	if services == nil {
		return
	}
	if !fixed {
		r.refuse(defined, spec.NothingFixed, "")
	}
	if main := root.get(popcanBlock).get("web").get("service"); member[main.plain()] != "" {
		r.refuse(main, spec.PageInPart, main.plain())
	}
	for _, s := range services.keys {
		if left[s.name] {
			continue
		}
		at := s.node.key("depends_on")
		for _, name := range hardNeeds(s.node.get("depends_on")) {
			if member[name] != "" && member[name] != member[s.name] {
				r.refuse(at, spec.HardNeed, name)
				if r.hard == nil {
					r.hard = map[[2]string]bool{}
				}
				r.hard[[2]string{s.name, name}] = true
			}
		}
	}
}

func hardNeeds(n *node) (out []string) {
	if n == nil {
		return nil
	}
	for _, item := range n.items {
		out = append(out, item.plain())
	}
	for _, f := range n.keys {
		if !strings.EqualFold(f.node.get("required").plain(), "false") {
			out = append(out, f.name)
		}
	}
	return out
}

// key is where a name stands.
func (n *node) key(name string) *node {
	for _, f := range n.keys {
		if f.name == name {
			return f.at
		}
	}
	return n
}

func (n *node) leave(names map[string]bool) {
	if n != nil {
		n.keys = slices.DeleteFunc(n.keys, func(f field) bool { return names[f.name] })
	}
}

func (n *node) leaveItems(gone func(*node) bool) {
	if n != nil {
		n.items = slices.DeleteFunc(n.items, gone)
	}
}

// cut takes out every line that names a service or a part that is off. What stays in copies.folders are the folders of
// those services, since their data stays too.
func (r *reader) cut(root *node, off map[string]bool) {
	popcan, setup := root.get(popcanBlock), root.get(packBlock).get("setup")
	settings := setup.get("settings")
	if settings != nil {
		for _, s := range settings.items {
			r.withKnown(s.get("with"))
		}
	}
	for _, name := range sendingBlocks {
		if n := setup.get(name); n != nil {
			r.withKnown(n.get("with"))
			for _, s := range n.items {
				r.withKnown(s.get("with"))
			}
		}
	}
	if len(off) == 0 {
		return
	}
	of := func(name string) func(*node) bool {
		return func(n *node) bool { return off[n.get(name).plain()] }
	}
	popcan.get("pages").leave(off)
	popcan.get("copies").get("databases").leaveItems(of("service"))
	popcan.get("copies").get("stop").leaveItems(func(n *node) bool { return off[n.plain()] })
	popcan.get("connect").leaveItems(of("from"))
	if slots := popcan.get("storage"); slots != nil {
		for _, f := range slots.keys {
			f.node.get("set").leave(off)
		}
	}
	popcan.get("start").leaveItems(func(n *node) bool { return r.awayStart(n.get("to").plain(), off) })
	setup.get("signin").get("set").leave(off)
	root.get("configs").leave(r.awayConfigs(off))
	if setup.empty() {
		return
	}
	r.cutSendings(setup, off)
	if settings.leaveItems(func(n *node) bool { return r.awaySteps(n, off) }); settings.empty() {
		setup.leave(map[string]bool{"settings": true})
	}
	if setup.empty() {
		root.get(packBlock).leave(map[string]bool{"setup": true})
	}
}

// runsIn says that a setting runs a program in a service that is off.
func runsIn(setting *node, off map[string]bool) bool {
	steps := []*node{setting.get("there"), setting.get("check"), setting.get("try")}
	if do := setting.get("do"); do != nil {
		steps = append(steps, do.items...)
	}
	return slices.ContainsFunc(steps, func(n *node) bool {
		return off[n.get("run").get("service").plain()] || off[n.get("unless").get("run").get("service").plain()]
	})
}

// withKnown refuses an unknown part here, where also the settings of parts that are off still stand.
func (r *reader) withKnown(n *node) {
	if n == nil {
		return
	}
	for _, id := range n.items {
		if _, ok := r.plan.Part(id.plain()); !ok && id.kind == scalar {
			r.refuse(id, spec.UnknownPart, id.plain())
			r.unruly = true
		}
	}
}

// awayStart says that only services that are off see the place a file would be copied to.
func (r *reader) awayStart(to string, off map[string]bool) bool {
	name, ok := folderName(path.Clean(to))
	if !ok || climbs(to) {
		return false
	}
	seen, here := false, false
	for _, s := range r.all.plan.Services {
		for _, m := range s.Mounts {
			if m.Kind == spec.FromOwn && (m.Name == "." || inside(name, m.Name)) {
				seen, here = true, here || !off[s.Name]
			}
		}
	}
	return !here && (seen || r.all.blind)
}

func (r *reader) awayConfigs(off map[string]bool) map[string]bool {
	away, here := map[string]bool{}, map[string]bool{}
	for _, s := range r.all.plan.Services {
		for _, m := range s.Mounts {
			if m.Kind == spec.FromConfig {
				away[m.Name] = away[m.Name] || off[s.Name]
				here[m.Name] = here[m.Name] || !off[s.Name]
			}
		}
	}
	for name := range here {
		away[name] = away[name] && !here[name]
	}
	return away
}

// awaySlots are the slots of storage only services that are off have variables for. One in a bucket stays, since its files do.
func awaySlots(root *node, off map[string]bool) map[string]bool {
	out := map[string]bool{}
	slots := root.get(popcanBlock).get("storage")
	if slots == nil {
		return out
	}
	for _, f := range slots.keys {
		set := f.node.get("set")
		out[f.name] = set != nil && len(set.keys) > 0 && !strings.EqualFold(f.node.get("use").plain(), "true") &&
			!slices.ContainsFunc(set.keys, func(s field) bool { return !off[s.name] })
	}
	return out
}

func (r *reader) uses(file string) bool {
	return slices.ContainsFunc(r.used, func(u string) bool { return u == "." || inside(file, u) })
}

// awayFile says that only parts use a file that are off.
func (r *reader) awayFile(file string) bool { return r.all != nil && !r.uses(file) && r.all.uses(file) }

func once(names []string) (out []string) {
	for _, name := range names {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// complete is the plan with every part on, by which a name of a part that is off is told from one that is misspelt.
func (r *reader) complete() spec.Plan {
	if r.all != nil {
		return r.all.plan
	}
	return r.plan
}

// unsure says that a folder nobody names may belong to a part that is off and waits for a value.
func (r *reader) unsure() bool { return r.waits || r.all != nil && r.all.blind }

// spare leaves out the secrets that only parts use that are off, so that nobody is asked for them.
func (r *reader) spare() {
	if r.all == nil {
		return
	}
	was, is := secretsOf(r.all.plan), secretsOf(r.plan)
	r.plan.Secrets = slices.DeleteFunc(r.plan.Secrets, func(s spec.Secret) bool { return was[s.Ref] && !is[s.Ref] })
}

func secretsOf(p spec.Plan) map[string]bool {
	out := map[string]bool{}
	take := func(texts ...spec.Text) {
		for _, t := range texts {
			for _, x := range t {
				out[x.Secret] = true
			}
		}
	}
	take(p.Texts()...)
	sets := []map[string][]spec.Var{}
	for _, s := range p.Storage {
		sets = append(sets, s.Set)
	}
	if p.OneSignIn != nil {
		sets = append(sets, p.OneSignIn.Set)
	}
	for _, s := range slices.Concat(p.Messages, p.Mail) {
		sets = append(sets, s.Set)
	}
	for _, set := range sets {
		for _, vars := range set {
			for _, v := range vars {
				take(v.Value)
			}
		}
	}
	if p.Admin != nil {
		out[p.Admin.Password] = true
	}
	for _, name := range p.SecretWords() {
		out[stash(p.App, name)] = true
	}
	return out
}
