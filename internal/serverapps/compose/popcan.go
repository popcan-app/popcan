package compose

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	secretName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	label      = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	hostForm   = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]{0,252}[a-zA-Z0-9])?(:[0-9]{1,5})?$`)
	openForm   = regexp.MustCompile(`^/[A-Za-z0-9._~/@+-]{1,199}$`)
	placeName  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	cronForm   = regexp.MustCompile(`^[0-9*,/-]{1,60}( [0-9*,/-]{1,60}){4}$`)
	databases  = []string{"postgres", "mysql", "mariadb", "mongo", "sqlite"}
	reserved   = []string{"AppID", "TZ", "PUID", "PGID"}
)

// isReserved keeps the names of Popcan's own values, those of today and those to come.
func isReserved(name string) bool {
	return slices.Contains(reserved, name) || strings.HasPrefix(name, "Popcan")
}

func stash(app, name string) string { return "stash:" + app + "/" + name }

func noCopies() spec.Copies {
	return spec.Copies{BeforeUpdate: true, Places: []string{}, Databases: []spec.Database{}, Folders: []spec.FolderCopy{}, Stop: []string{}}
}

// know collects what a file may use as a variable before anything is looked up.
func (r *reader) know(base, over *node) {
	or := func(v, otherwise string) spec.Text {
		if v == "" {
			v = otherwise
		}
		return spec.Plain(v)
	}
	for name, value := range r.vars.Answers {
		if !isReserved(name) {
			r.known[name] = spec.Plain(value)
		}
	}
	r.known["AppID"] = spec.Plain(r.plan.App)
	r.known["TZ"] = or(r.vars.TZ, "UTC")
	r.known["PUID"], r.known["PGID"] = or(r.vars.PUID, "1000"), or(r.vars.PGID, "1000")
	r.known["PopcanAddress"], r.known["PopcanHost"] = spec.Text{{Address: spec.AddressWhole}}, spec.Text{{Address: spec.AddressHost}}
	r.known[spec.GivenScheme] = spec.Text{{Given: spec.GivenScheme}}
	for _, root := range []*node{base, over} {
		if n := root.get("x-popcan").get("secrets"); n != nil {
			for _, f := range n.keys {
				if secretName.MatchString(f.name) && !isReserved(f.name) && f.node.op != "!reset" {
					r.known[f.name] = spec.Text{{Secret: stash(r.plan.App, f.name)}}
				}
			}
		}
	}
	r.knowStorage(base, over)
}

// strict is each without the freedom of x- lines.
func (r *reader) strict(n *node, readers map[string]func(*node)) {
	for _, f := range n.keys {
		if _, ok := readers[f.name]; !ok {
			readers[f.name] = func(n *node) { r.refuse(n, spec.UnknownLine, f.name) }
		}
	}
	r.each(n, readers)
}

func (r *reader) popcan(n *node) {
	if n == nil {
		return
	}
	version := false
	later := func(name string) func(*node) { return r.never(spec.Later, name) }
	r.strict(n, map[string]func(*node){
		"version": func(n *node) {
			version = true
			if v, ok := r.word(n); ok && v != "1" {
				r.refuse(n, spec.BadValue, v)
			}
		},
		"web":     r.web,
		"secrets": r.secrets,
		"admin":   r.admin,
		"first": func(n *node) {
			v, ok := r.word(n)
			if ok && v != string(spec.FirstSignup) && v != string(spec.FirstNone) {
				r.refuse(n, spec.BadValue, v)
			}
			r.plan.First = spec.First(v)
		},
		"copies": r.copies,
		"start":  r.start,
		"fill":   r.fillFiles,
		"network": func(n *node) {
			r.strict(n, map[string]func(*node){
				"exit": func(n *node) {
					switch v, ok := r.word(n); {
					case !ok:
					case v == string(spec.Direct) || v == string(spec.NoExit):
						r.plan.Network.Exit = spec.Exit(v)
					default:
						r.refuse(n, spec.Later, v)
					}
				},
				"home": func(n *node) {
					if v, ok := r.flag(n); ok && v {
						r.refuse(n, spec.Later, "home")
					}
				},
			})
		},
		"parts":   func(*node) {},
		"pages":   func(*node) {},
		"folders": r.folders,
		"api":     later("api"),
		"connect": r.connect,
		"storage": r.storage,
		"embed":   later("embed"),
		"takes":   func(n *node) { r.taking = n },
	})
	r.pages(n)
	if r.plan.First != "" && r.plan.First != spec.FirstNone && r.plan.Admin != nil {
		r.refuse(n.get("first"), spec.BadValue, string(r.plan.First))
	}
	if !version {
		r.refuse(n, spec.Missing, "version")
	}
}

// takes reads the folder new files are put into, once the folders of the app are known.
func (r *reader) takes() {
	n := r.taking
	if n == nil {
		return
	}
	v, ok := r.word(n)
	if !ok {
		return
	}
	name, fine := folderName(strings.TrimPrefix(v, "./"))
	switch {
	case !fine || strings.HasPrefix(v, "/") || climbs(v):
		r.refuse(n, spec.BadValue, v)
	case !slices.ContainsFunc(r.plan.Folders, func(f spec.Folder) bool { return f.Kind == spec.Own && f.Name == name }):
		if all := r.complete(); !all.CanTake(name) && !r.unsure() {
			r.refuse(n, spec.UnknownFolder, v)
		}
	case !r.plan.CanTake(name):
		r.refuse(n, spec.BadValue, v)
	default:
		r.plan.Takes = name
	}
}

// connect reads the other apps a service may reach. Whether they are there is for the service to say.
func (r *reader) connect(n *node) {
	for _, item := range r.items(n) {
		c, good := spec.Connection{}, true
		read := func(to *string, ok func(v string) spec.Code) func(*node) {
			return func(n *node) {
				v, fine := r.word(n)
				if fine {
					if code := ok(v); code != "" {
						r.refuse(n, code, v)
						fine = false
					}
				}
				*to, good = v, good && fine
			}
		}
		name := func(v string) spec.Code {
			switch {
			case v == r.plan.App:
				return spec.OwnApp
			case !appName.MatchString(v):
				return spec.BadName
			}
			return ""
		}
		r.strict(item, map[string]func(*node){
			"from": read(&c.From, func(v string) spec.Code {
				if _, ok := r.plan.Service(v); !ok {
					return spec.UnknownService
				}
				return ""
			}),
			"app": read(&c.App, name),
			"service": read(&c.Service, func(v string) spec.Code {
				if !serviceName.MatchString(v) {
					return spec.BadName
				}
				return ""
			}),
		})
		if item.kind != mapping || !good {
			continue
		}
		missing := ""
		for _, f := range [][2]string{{"from", c.From}, {"app", c.App}, {"service", c.Service}} {
			if f[1] == "" && missing == "" {
				missing = f[0]
			}
		}
		switch {
		case missing != "":
			r.refuse(item, spec.Missing, missing)
		case slices.Contains(r.plan.Connect, c):
		case len(r.plan.Connect) == spec.MaxConnections:
			r.refuse(item, spec.TooMuch, strconv.Itoa(spec.MaxConnections))
		default:
			r.say(spec.Asks, item, spec.OtherApp, c.String())
			r.plan.Connect = append(r.plan.Connect, c)
		}
	}
	sortBy(r.plan.Connect, func(c spec.Connection) string { return c.From + "\x00" + c.String() })
}

func (r *reader) web(n *node) {
	w := &spec.Web{Path: "/", SignIn: spec.SignInPopcan, Open: []string{}}
	var ports *node
	r.strict(n, map[string]func(*node){
		"service": func(n *node) {
			v, ok := r.word(n)
			if _, found := r.plan.Service(v); ok && !found {
				r.refuse(n, spec.UnknownService, v)
			}
			w.Service = v
		},
		"port": func(n *node) {
			ports = n
			if v, ok := r.number(n, 1, 65535); ok {
				w.Port = int(v)
			}
		},
		"title": r.said(&w.Title, spec.MaxPageTitle),
		"name":  func(n *node) { w.Name, _ = r.match(n, label) },
		"host":  func(n *node) { w.Host, _ = r.match(n, hostForm) },
		"outside": func(n *node) {
			if w.Outside, _ = r.flag(n); w.Outside {
				r.say(spec.Asks, n, spec.OutsideOpen, "")
			}
		},
		"signin": func(n *node) {
			if n.kind == mapping {
				r.refuse(n, spec.Later, "signin")
				return
			}
			switch v, ok := r.word(n); {
			case !ok:
			case v == string(spec.SignInPopcan):
			case v == string(spec.SignInApp):
				w.SignIn = spec.SignInApp
				r.say(spec.Asks, n, spec.AppSignIn, "")
			default:
				r.refuse(n, spec.BadValue, v)
			}
		},
		"open": func(n *node) {
			for _, item := range r.items(n) {
				v, ok := r.match(item, openForm)
				if !ok || slices.Contains(w.Open, v) {
					continue
				}
				if climbs(v) || strings.Contains(v, "//") || slices.Contains(strings.Split(v, "/"), ".") {
					r.refuse(item, spec.BadValue, v)
					continue
				}
				r.say(spec.Asks, item, spec.OpenPath, v)
				w.Open = append(w.Open, v)
			}
			slices.Sort(w.Open)
		},
		"secure": r.set(&w.Secure),
		"forwarded": func(n *node) {
			if v, ok := r.flag(n); ok {
				w.Unforwarded = !v
			}
		},
		"embed": r.never(spec.Later, "embed"),
	})
	if w.Service == "" {
		r.refuse(n, spec.Missing, "service")
	}
	if ports == nil {
		r.refuse(n, spec.Missing, "port")
	}
	if old := r.plan.Web; old != nil && old.Service == w.Service && old.Port == w.Port {
		w.TLS, w.Path = old.TLS, old.Path
	}
	r.plan.Web = w
}

func (r *reader) secrets(n *node) {
	r.each(n, r.eachName(n, func(key string, at, n *node) {
		s := spec.Secret{Name: key, Ref: stash(r.plan.App, key)}
		if !secretName.MatchString(key) || isReserved(key) {
			r.refuse(at, spec.BadName, key)
			return
		}
		r.strict(n, map[string]func(*node){
			"make": func(n *node) {
				if s.Make, _ = r.word(n); s.Make != spec.MakePassword && s.Make != spec.MakeKey {
					r.refuse(n, spec.BadValue, s.Make)
				}
			},
			"ask": func(n *node) {
				v, _ := r.word(n)
				if s.Ask = textcap.Line(v, 200); s.Ask == "" {
					r.refuse(n, spec.BadValue, "ask")
				}
			},
		})
		if n.kind == mapping && (s.Make == "") == (s.Ask == "") || n.kind == none {
			r.refuse(at, spec.Missing, "make")
		}
		r.plan.Secrets = append(r.plan.Secrets, s)
	}))
	sortBy(r.plan.Secrets, func(s spec.Secret) string { return s.Name })
}

// declared refuses a secret that is used but that an override took away, and the address of an app without a page.
func (r *reader) declared(services *node) {
	known := map[string]bool{}
	for _, s := range r.plan.Secrets {
		known[s.Ref] = true
	}
	check := func(at *node, texts ...spec.Text) {
		for _, t := range texts {
			for _, p := range t {
				switch {
				case p.Secret != "" && !known[p.Secret]:
					r.refuse(at, spec.UnknownVariable, strings.TrimPrefix(p.Secret, stash(r.plan.App, "")))
				case p.Address != "" && r.plan.Web == nil:
					r.refuse(at, spec.NoPage, "")
				}
			}
		}
	}
	for _, s := range r.plan.Services {
		at := services.get(s.Name)
		check(at, s.Command...)
		check(at, s.Entrypoint...)
		for _, v := range s.Env {
			check(at, v.Value)
		}
		if s.Health != nil {
			check(at, s.Health.Test...)
		}
	}
	for _, slot := range r.plan.Storage {
		for name, vars := range slot.Set {
			for _, v := range vars {
				check(services.get(name), v.Value)
			}
		}
	}
	sets := []map[string][]spec.Var{}
	if s := r.plan.OneSignIn; s != nil {
		sets = append(sets, s.Set)
	}
	for _, s := range slices.Concat(r.plan.Messages, r.plan.Mail) {
		sets = append(sets, s.Set)
	}
	for _, set := range sets {
		for name, vars := range set {
			for _, v := range vars {
				check(services.get(name), v.Value)
			}
		}
	}
	for _, c := range r.plan.Configs {
		check(services, c.Content)
	}
	for _, f := range r.plan.Files {
		check(&node{file: ownName(f.Path), line: 1, column: 1}, f.Fill)
	}
	if a := r.plan.Admin; a != nil && !known[a.Password] {
		r.refuse(r.password, spec.OtherStash, a.Password)
	}
}

func (r *reader) admin(n *node) {
	a := &spec.Admin{}
	r.strict(n, map[string]func(*node){
		"login": func(n *node) {
			v, _ := r.word(n)
			a.Login = textcap.Line(v, 200)
		},
		"password": func(n *node) { a.Password, _ = r.word(n); r.password = n },
	})
	if a.Login == "" {
		r.refuse(n, spec.Missing, "login")
	}
	if a.Password == "" {
		r.refuse(n, spec.Missing, "password")
		return
	}
	r.plan.Admin = a
}

func (r *reader) copies(n *node) {
	c := noCopies()
	many := func(to *int) func(*node) {
		return func(n *node) {
			if v, ok := r.number(n, 0, 366); ok {
				*to = int(v)
			}
		}
	}
	known := func(n *node, name string) bool {
		if _, ok := r.plan.Service(name); !ok {
			r.refuse(n, spec.UnknownService, name)
			return false
		}
		return true
	}
	r.strict(n, map[string]func(*node){
		"when": func(n *node) {
			v, ok := r.word(n)
			if ok && !slices.Contains([]string{"daily", "weekly", "off"}, v) && !cronForm.MatchString(v) {
				r.refuse(n, spec.BadValue, v)
			}
			c.When = v
		},
		"keep": func(n *node) {
			r.strict(n, map[string]func(*node){"daily": many(&c.Daily), "weekly": many(&c.Weekly), "monthly": many(&c.Monthly)})
		},
		"before_update": r.set(&c.BeforeUpdate),
		"places":        func(n *node) { c.Places = r.matches(n, placeName) },
		"databases": func(n *node) {
			for _, item := range r.items(n) {
				d := spec.Database{}
				r.strict(item, map[string]func(*node){
					"service": func(n *node) {
						if v, ok := r.word(n); ok && known(n, v) {
							d.Service = v
						}
					},
					"kind": func(n *node) {
						if d.Kind, _ = r.word(n); !slices.Contains(databases, d.Kind) {
							r.refuse(n, spec.BadValue, d.Kind)
						}
					},
				})
				if d.Service == "" || d.Kind == "" {
					r.refuse(item, spec.Missing, "service")
				}
				c.Databases = append(c.Databases, d)
			}
		},
		"folders": func(n *node) {
			r.each(n, r.eachName(n, func(key string, at, n *node) {
				name, ok := folderName(key)
				if !ok || !r.folder(name) {
					r.refuse(at, spec.UnknownFolder, key)
					return
				}
				v, ok := r.word(n)
				if ok && !slices.Contains([]string{"include", "ask", "skip"}, v) {
					r.refuse(n, spec.BadValue, v)
				}
				c.Folders = append(c.Folders, spec.FolderCopy{Folder: name, Take: v})
			}))
			sortBy(c.Folders, func(f spec.FolderCopy) string { return f.Folder })
		},
		"stop": func(n *node) {
			for _, item := range r.items(n) {
				if v, ok := r.word(item); ok && known(item, v) && !slices.Contains(c.Stop, v) {
					c.Stop = append(c.Stop, v)
				}
			}
			slices.Sort(c.Stop)
		},
	})
	if len(c.Databases) > MaxServices {
		r.refuse(n.get("databases"), spec.TooMuch, strconv.Itoa(MaxServices))
	}
	r.plan.Copies = c
}

func (r *reader) folder(name string) bool {
	if r.unsure() {
		return true
	}
	for _, s := range r.complete().Services {
		for _, m := range s.Mounts {
			if (m.Kind == spec.FromOwn || m.Kind == spec.FromShared) && inside(m.Name, name) {
				return true
			}
		}
	}
	return false
}
