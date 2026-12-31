package spec

import (
	"regexp"
	"slices"
	"strings"
)

const (
	MaxParts     = 8
	MaxPartNeeds = MaxParts - 1
	MaxPartName  = 40
	MaxPartText  = 140
	MaxPages     = 12
	MaxPageTitle = 40
	// MaxWanted is how many folders inside shared ones an app may ask for.
	MaxWanted = 12
)

// AppPart is something of an app the owner switches on and off. Services are all that belong to it, also while it is off and
// the plan has none of them.
type AppPart struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Text     string   `json:"text"`
	Use      bool     `json:"use"`
	Needs    []string `json:"needs,omitempty"`
	Services []string `json:"services"`
}

// Page is one more page of an app beside the main one.
type Page struct {
	Service string `json:"service"`
	Port    int    `json:"port"`
	Title   string `json:"title"`
	Host    string `json:"host,omitzero"`
}

var (
	partForm = regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}$`)
	pageForm = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

func ValidPart(id string) bool { return partForm.MatchString(id) }

// ValidPage says that the name of a service can be part of an address.
func ValidPage(service string) bool { return pageForm.MatchString(service) }

const pageMark = "/"

// PageKey names a page wherever one is kept or asked for. The main page has the name of the app and no service.
func PageKey(app, service string) string {
	if service == "" {
		return app
	}
	return app + pageMark + service
}

// PageOf is the way back from PageKey.
func PageOf(key string) (app, service string, ok bool) {
	app, service, further := strings.Cut(key, pageMark)
	if !ValidApp(app) || further && !ValidPage(service) {
		return "", "", false
	}
	return app, service, true
}

// Part is the one with that id.
func (p Plan) Part(id string) (AppPart, bool) {
	for _, x := range p.Parts {
		if x.ID == id {
			return x, true
		}
	}
	return AppPart{}, false
}

// PartsLacking are the parts that are on while none of what they need is, in the order of the file. Such a plan is shown and
// never applied.
func PartsLacking(p Plan) []string {
	out := []string{}
	for _, x := range p.Parts {
		if x.Use && len(x.Needs) > 0 && !slices.ContainsFunc(x.Needs, p.isOn) {
			out = append(out, x.ID)
		}
	}
	return out
}

func (p Plan) isOn(part string) bool {
	x, _ := p.Part(part)
	return x.Use
}

// SwitchedOff says that a service belongs to a part that is off.
func (p Plan) SwitchedOff(service string) bool {
	return slices.ContainsFunc(p.Parts, func(x AppPart) bool { return !x.Use && slices.Contains(x.Services, service) })
}

// Switches says that a plan turns something on or off that the owner can switch. A part that is new in it does so only when
// it starts a program that did not run.
func Switches(old, new Plan) bool {
	return slices.ContainsFunc(new.Parts, func(x AppPart) bool {
		if was, had := old.Part(x.ID); had {
			return was.Use != x.Use
		}
		return x.Use != slices.ContainsFunc(x.Services, func(name string) bool { _, ran := old.Service(name); return ran })
	})
}

// Switched are the parts that would be other than now when an app goes to then, as they are there.
func Switched(now, then Plan) []AppPart {
	out := []AppPart{}
	runs := func(p Plan, x AppPart) bool {
		return slices.ContainsFunc(x.Services, func(name string) bool { _, ok := p.Service(name); return ok })
	}
	for _, x := range then.Parts {
		was, had := now.Part(x.ID)
		if had && was.Use != x.Use || !had && x.Use != runs(now, x) {
			out = append(out, x)
		}
	}
	for _, x := range now.Parts {
		if _, has := then.Part(x.ID); !has && x.Use && !runs(then, x) {
			x.Use = false
			out = append(out, x)
		}
	}
	return out
}

// OwnData says that programs of a part keep something in folders of the app no other program uses.
func (p Plan) OwnData(services []string) bool {
	used := map[string]bool{}
	for _, own := range []bool{false, true} {
		for _, s := range p.Services {
			if slices.Contains(services, s.Name) != own {
				continue
			}
			for _, m := range s.Mounts {
				if m.Kind == FromOwn && own && !used[m.Name] {
					return true
				}
				used[m.Name] = used[m.Name] || m.Kind == FromOwn && !own
			}
		}
	}
	return false
}

func (p Plan) hasPage(service string) bool {
	return p.Web != nil && p.Web.Service == service || slices.ContainsFunc(p.Pages, func(x Page) bool { return x.Service == service })
}

func (p Plan) partsOK() bool {
	if len(p.Parts) > MaxParts {
		return false
	}
	taken := map[string]bool{}
	for i, x := range p.Parts {
		if !ValidPart(x.ID) || len(x.Services) == 0 || len(x.Needs) > MaxPartNeeds ||
			slices.ContainsFunc(p.Parts[:i], func(o AppPart) bool { return o.ID == x.ID }) {
			return false
		}
		for _, id := range x.Needs {
			if _, ok := p.Part(id); !ok || id == x.ID {
				return false
			}
		}
		for _, name := range x.Services {
			if _, runs := p.Service(name); taken[name] || runs != x.Use {
				return false
			}
			taken[name] = true
		}
	}
	return slices.ContainsFunc(p.Services, func(s Service) bool { return !taken[s.Name] }) && (p.Web == nil || !taken[p.Web.Service])
}

func (p Plan) pagesOK() bool {
	if len(p.Pages) == 0 {
		return true
	}
	if len(p.Pages) > MaxPages || p.First != FirstNone || p.Web == nil {
		return false
	}
	for i, x := range p.Pages {
		_, runs := p.Service(x.Service)
		if !runs || !ValidPage(x.Service) || x.Port < 1 || x.Port > 65535 || x.Service == p.Web.Service ||
			slices.ContainsFunc(p.Pages[:i], func(o Page) bool { return o.Service == x.Service }) {
			return false
		}
	}
	return true
}

func (p Plan) firstOK() bool {
	switch p.First {
	case "":
		return true
	case FirstSignup:
		return p.Admin == nil
	case FirstNone:
		return p.Admin == nil && p.OneSignIn == nil && (p.Web == nil || !p.Web.Outside && p.Web.SignIn != SignInApp && len(p.Web.Open) == 0)
	}
	return false
}

func (p Plan) wantedOK() bool {
	return len(p.Wanted) <= MaxWanted && !slices.ContainsFunc(p.Wanted, func(name string) bool {
		return name == "." || !below(name) || p.MountsShared(name) || !p.WritesInShared(name)
	})
}

// MountsShared says that a service has exactly this shared folder.
func (p Plan) MountsShared(folder string) bool {
	return p.shares(func(m Mount) bool { return m.Name == folder })
}

// WritesInShared says that a service may write to a shared folder that this one lies in.
func (p Plan) WritesInShared(folder string) bool {
	return p.shares(func(m Mount) bool {
		return !m.ReadOnly && (m.Name == "." || strings.HasPrefix(folder, m.Name+"/"))
	})
}

func (p Plan) shares(is func(Mount) bool) bool {
	return slices.ContainsFunc(p.Services, func(s Service) bool {
		return slices.ContainsFunc(s.Mounts, func(m Mount) bool { return m.Kind == FromShared && is(m) })
	})
}

func parts(old, new Plan, add func(Change)) {
	read := func(p Plan) map[string]AppPart {
		m := map[string]AppPart{}
		for _, x := range p.Parts {
			m[x.ID] = x
		}
		return m
	}
	word := func(x AppPart) string {
		switch {
		case x.ID == "":
			return ""
		case x.Use:
			return "on"
		}
		return "off"
	}
	was, now := read(old), read(new)
	for _, id := range union(was, now) {
		o, n := was[id], now[id]
		if !equal(o, n) {
			name := n.Name
			if name == "" {
				name = o.Name
			}
			add(Change{What: PartChanged, Weight: Same, Subject: name, Old: word(o), New: word(n)})
		}
	}
	pages := func(p Plan) map[string]Page {
		m := map[string]Page{}
		for _, x := range p.Pages {
			m[x.Service] = x
		}
		return m
	}
	at := func(x Page) string { return address(Web{Service: x.Service, Port: x.Port}) }
	before, after := pages(old), pages(new)
	for _, name := range union(before, after) {
		if o, n := before[name], after[name]; o != n {
			add(Change{What: PageChanged, Weight: Same, Service: name, Old: at(o), New: at(n)})
		}
	}
	had, has := set(old.Wanted), set(new.Wanted)
	for _, name := range union(had, has) {
		switch {
		case !had[name]:
			add(Change{What: FolderWanted, Weight: Same, Subject: name, New: name})
		case !has[name]:
			add(Change{What: FolderWanted, Weight: Same, Subject: name, Old: name})
		}
	}
}
