package spec

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
)

type Weight string

const (
	Same Weight = "same"
	Less Weight = "less"
	More Weight = "more"
	// Risk is no new right, but what the app has may be of no use to it afterwards.
	Risk Weight = "risk"
)

type What string

const (
	ServiceAdded   What = "service-added"
	ServiceRemoved What = "service-removed"
	ImageSource    What = "image-source"
	ImageVersion   What = "image-version"
	DatabaseMain   What = "database-version"
	RunsOther      What = "command"
	Variables      What = "variables"
	RunsAs         What = "user"
	Protection     What = "protection"
	Behaviour      What = "behaviour"
	OwnFolder      What = "own-folder"
	SharedAccess   What = "shared-folder"
	AllAccess      What = "all-shared"
	Configs        What = "config"
	MemoryChanged  What = "memory"
	Processor      What = "processor"
	Processes      What = "processes"
	OpenFiles      What = "open-files"
	Internet       What = "internet"
	PageChanged    What = "page"
	OtherAppAccess What = "other-app"
	OutsideAccess  What = "outside"
	SignInChanged  What = "sign-in"
	OpenPaths      What = "open-path"
	SecretChanged  What = "secret"
	CopiesChanged  What = "copies"
	TakesChanged   What = "takes"
	Appearance     What = "appearance"
	AdminChanged   What = "admin"
	OwnFile        What = "own-file"
	MoreFiles      What = "more-files"
	StartFile      What = "start-file"
	StorageChanged What = "storage"
	// OneSignInChanged is the block signin, SettingsChanged the blocks settings, messages and mail.
	OneSignInChanged What = "one-sign-in"
	SettingsChanged  What = "settings"
	PartChanged      What = "part"
	// FolderWanted is a folder Popcan makes inside a shared one.
	FolderWanted What = "wanted-folder"
)

// Change carries names and numbers, never the value of a variable or the content of a file.
type Change struct {
	What    What   `json:"what"`
	Weight  Weight `json:"weight"`
	Service string `json:"service"`
	Subject string `json:"subject"`
	Old     string `json:"old"`
	New     string `json:"new"`
}

func NeedsOwner(changes []Change) bool {
	return slices.ContainsFunc(changes, func(c Change) bool { return c.Weight == More || c.Weight == Risk })
}

// entrusted says whether an app has a password, a shared folder, data of its own or a way to another app or to Popcan, or signs people in with Popcan. It got them for what it runs now.
func entrusted(p Plan) bool {
	return len(p.Secrets) > 0 || len(p.Connect) > 0 || len(p.Ways()) > 0 || p.OneSignIn != nil || slices.ContainsFunc(p.Services, func(s Service) bool {
		return slices.ContainsFunc(s.Mounts, func(m Mount) bool { return m.Kind == FromShared || m.Kind == FromOwn })
	})
}

func Diff(old, new Plan) []Change {
	out := []Change{}
	add := func(c Change) { out = append(out, c) }
	steers := Same
	if entrusted(old) {
		steers = More
	}

	was, now := services(old), services(new)
	sources := map[string]bool{}
	for _, s := range was {
		sources[s.Image.Source] = true
	}
	for _, name := range union(was, now) {
		o, had := was[name]
		n, has := now[name]
		switch {
		case !has:
			add(Change{What: ServiceRemoved, Weight: Less, Service: name, Old: o.Image.String()})
		case !had:
			w := More
			if sources[n.Image.Source] && !old.SwitchedOff(name) {
				w = steers
			}
			add(Change{What: ServiceAdded, Weight: w, Service: name, New: n.Image.String()})
			limits(Limits{}, n.Limits, name, add)
		default:
			service(o, n, steers, add)
		}
	}
	mounts(old, new, steers, add)
	secrets(old, new, add)
	if !equal(old.Configs, new.Configs) {
		add(Change{What: Configs, Weight: steers})
	}
	files(old, new, steers, add)
	if old.Network.Exit != new.Network.Exit {
		w := More
		if new.Network.Exit == NoExit {
			w = Less
		}
		add(Change{What: Internet, Weight: w, Old: string(old.Network.Exit), New: string(new.Network.Exit)})
	}
	storages(old, new, add)
	signIns(old, new, steers, add)
	links := func(p Plan) map[string]Connection {
		m := map[string]Connection{}
		for _, c := range p.Connect {
			m[c.From+"\x00"+c.String()] = c
		}
		return m
	}
	had, has := links(old), links(new)
	for _, key := range union(had, has) {
		o, was := had[key]
		n, is := has[key]
		switch {
		case !was:
			add(Change{What: OtherAppAccess, Weight: More, Service: n.From, Subject: n.String(), New: n.String()})
		case !is:
			add(Change{What: OtherAppAccess, Weight: Less, Service: o.From, Subject: o.String(), Old: o.String()})
		}
	}
	web(old.Web, new.Web, add)
	parts(old, new, add)
	if old.Takes != new.Takes {
		add(Change{What: TakesChanged, Weight: Same, Old: old.Takes, New: new.Takes})
	}
	if !equal(old.Copies, new.Copies) {
		add(Change{What: CopiesChanged, Weight: Same})
	}
	if !equal(old.Admin, new.Admin) || old.First != new.First {
		add(Change{What: AdminChanged, Weight: Same})
	}
	if old.Title != new.Title || old.Icon != new.Icon {
		add(Change{What: Appearance, Weight: Same, Old: old.Title, New: new.Title})
	}
	if entrusted(old) && !entrusted(new) {
		letGo(out)
	}
	return out
}

// letGo keeps an app from losing its last trusted thing without the owner: the next change could then run anything
// beside the data that is still there.
func letGo(changes []Change) {
	for i, c := range changes {
		if slices.Contains([]What{ServiceRemoved, SecretChanged, SharedAccess, AllAccess, OwnFolder}, c.What) {
			changes[i].Weight = More
		}
	}
}

func service(o, n Service, steers Weight, add func(Change)) {
	name := n.Name
	switch {
	case o.Image.Source != n.Image.Source:
		add(Change{What: ImageSource, Weight: More, Service: name, Old: o.Image.String(), New: n.Image.String()})
		if otherData(o, n) {
			add(Change{What: DatabaseMain, Weight: Risk, Service: name, Old: o.Image.String(), New: n.Image.String()})
		}
	case o.Image != n.Image && otherData(o, n):
		add(Change{What: DatabaseMain, Weight: Risk, Service: name, Old: o.Image.String(), New: n.Image.String()})
	case o.Image != n.Image:
		add(Change{What: ImageVersion, Weight: Same, Service: name, Old: o.Image.String(), New: n.Image.String()})
	}
	if !equal([][]Text{o.Entrypoint, o.Command}, [][]Text{n.Entrypoint, n.Command}) || o.WorkingDir != n.WorkingDir {
		add(Change{What: RunsOther, Weight: steers, Service: name})
	}
	if o.User != n.User || !slices.Equal(o.Groups, n.Groups) {
		add(Change{What: RunsAs, Weight: Same, Service: name, Old: o.User, New: n.User})
	}
	before, after := vars(o), vars(n)
	for _, v := range union(before, after) {
		a, had := before[v]
		b, has := after[v]
		if had != has || !equal(a, b) {
			add(Change{What: Variables, Weight: steers, Service: name, Subject: v})
		}
	}
	protection(o, n, add)
	limits(o.Limits, n.Limits, name, add)
	rest := func(s Service) Service {
		return Service{
			Names: s.Names, Ports: s.Ports, Hosts: s.Hosts, Needs: s.Needs, Health: s.Health, Restart: s.Restart,
			Stop: s.Stop, Init: s.Init, TTY: s.TTY, Stdin: s.Stdin, Limits: Limits{SharedMemory: s.Limits.SharedMemory, OpenFilesFirst: s.Limits.OpenFilesFirst, Reserved: s.Limits.Reserved, Soft: s.Limits.Soft},
		}
	}
	if !equal(rest(o), rest(n)) {
		w := Same
		if !equal(o.Names, n.Names) || !equal(o.Hosts, n.Hosts) || !equal(checkOf(o), checkOf(n)) {
			w = steers
		}
		add(Change{What: Behaviour, Weight: w, Service: name})
	}
}

func checkOf(s Service) []Text {
	if s.Health == nil {
		return nil
	}
	return s.Health.Test
}

func protection(o, n Service, add func(Change)) {
	flag := func(subject string, was, is bool) {
		if was != is {
			w := More
			if is {
				w = Less
			}
			add(Change{What: Protection, Weight: w, Service: n.Name, Subject: subject, Old: strconv.FormatBool(was), New: strconv.FormatBool(is)})
		}
	}
	flag("read-only", o.ReadOnly, n.ReadOnly)
	flag("no-new-privileges", o.Locked, n.Locked)
	all := func(s Service) bool { return slices.Contains(s.DropCaps, "ALL") }
	for _, c := range union(set(o.DropCaps), set(n.DropCaps)) {
		flag(c, slices.Contains(o.DropCaps, c) || all(o), slices.Contains(n.DropCaps, c) || all(n))
	}
}

func limits(o, n Limits, name string, add func(Change)) {
	number := func(what What, a, b int64, zeroIsMost bool) {
		if a == b {
			return
		}
		w := Less
		if b > a {
			w = More
		}
		if zeroIsMost && (a == 0 || b == 0) {
			w = More
			if a == 0 {
				w = Less
			}
		}
		add(Change{What: what, Weight: w, Service: name, Old: strconv.FormatInt(a, 10), New: strconv.FormatInt(b, 10)})
	}
	number(MemoryChanged, o.Memory, n.Memory, false)
	if o == (Limits{}) {
		return
	}
	number(Processor, o.MilliCPU, n.MilliCPU, true)
	number(Processes, o.Processes, n.Processes, false)
	number(OpenFiles, o.OpenFiles, n.OpenFiles, false)
}

type access struct {
	service, name string
	kind          MountKind
}

func mounts(old, new Plan, steers Weight, add func(Change)) {
	read := func(p Plan) (map[string]access, map[string]bool, map[string]string) {
		all, write, targets := map[string]access{}, map[string]bool{}, map[string]string{}
		for _, s := range p.Services {
			for _, m := range s.Mounts {
				key := string(m.Kind) + "\x00" + s.Name + "\x00" + m.Name
				all[key] = access{s.Name, m.Name, m.Kind}
				write[key] = write[key] || !m.ReadOnly
				targets[key+"\x00"+m.Target+"\x00"+strconv.FormatBool(m.ReadOnly)+strconv.FormatInt(m.Size, 10)] = key
			}
		}
		return all, write, targets
	}
	was, wrote, before := read(old)
	now, writes, after := read(new)
	word := func(has, write bool) string {
		switch {
		case !has:
			return ""
		case write:
			return "write"
		}
		return "read"
	}
	moved := map[string]bool{}
	for t, key := range before {
		if after[t] == "" {
			moved[key] = true
		}
	}
	for t, key := range after {
		if before[t] == "" {
			moved[key] = true
		}
	}
	for _, key := range union(was, now) {
		o, had := was[key]
		n, has := now[key]
		if !has {
			n = o
		}
		a, b := word(had, wrote[key]), word(has, writes[key])
		c := Change{Weight: Same, Service: n.service, Subject: n.name, Old: a, New: b}
		if _, stays := new.Service(n.service); stays {
			c.Weight = steers
		}
		switch n.kind {
		case FromShared:
			c.What = SharedAccess
			if SharedCode(n.name) == AllShared {
				c.What = AllAccess
			}
			switch {
			case !had, a == "read" && b == "write":
				c.Weight = More
			case !has, a == "write" && b == "read":
				c.Weight = Less
			}
		case FromOwn:
			c.What = OwnFolder
		case FromConfig:
			c.What = Configs
		case FromFiles:
			c.What = OwnFile
		default:
			c.What = Behaviour
		}
		if a != b || moved[key] {
			add(c)
		}
	}
	owners := func(p Plan) map[string]Folder {
		m := map[string]Folder{}
		for _, f := range p.Folders {
			if f.Kind == Own {
				m[f.Name] = f
			}
		}
		return m
	}
	fo, fn := owners(old), owners(new)
	for _, name := range union(fo, fn) {
		if a, b := fo[name], fn[name]; a.Name != "" && b.Name != "" && a.User != b.User {
			add(Change{What: OwnFolder, Weight: Same, Subject: name, Old: a.User, New: b.User})
		}
	}
}

func web(o, n *Web, add func(Change)) {
	if o == nil {
		o = &Web{SignIn: SignInPopcan}
	}
	if n == nil {
		n = &Web{SignIn: SignInPopcan}
	}
	page := func(w Web) Web {
		return Web{Service: w.Service, Port: w.Port, TLS: w.TLS, Path: w.Path, Name: w.Name, Host: w.Host, Secure: w.Secure, Unforwarded: w.Unforwarded, Title: w.Title}
	}
	if !equal(page(*o), page(*n)) {
		add(Change{What: PageChanged, Weight: Same, Service: n.Service, Old: address(*o), New: address(*n)})
	}
	if o.Outside != n.Outside {
		w := Less
		if n.Outside {
			w = More
		}
		add(Change{What: OutsideAccess, Weight: w, Service: n.Service, Old: strconv.FormatBool(o.Outside), New: strconv.FormatBool(n.Outside)})
	}
	if o.SignIn != n.SignIn {
		w := More
		if n.SignIn == SignInPopcan {
			w = Less
		}
		add(Change{What: SignInChanged, Weight: w, Service: n.Service, Old: string(o.SignIn), New: string(n.SignIn)})
	}
	moved := o.Service != "" && (o.Service != n.Service || o.Port != n.Port)
	if moved && o.SignIn == SignInApp && n.SignIn == SignInApp {
		add(Change{What: SignInChanged, Weight: More, Service: n.Service, Old: string(o.SignIn), New: string(n.SignIn)})
	}
	was, now := set(o.Open), set(n.Open)
	for _, path := range union(was, now) {
		switch {
		case !was[path]:
			add(Change{What: OpenPaths, Weight: More, Service: n.Service, Subject: path, New: path})
		case !now[path]:
			add(Change{What: OpenPaths, Weight: Less, Service: n.Service, Subject: path, Old: path})
		}
	}
	if moved {
		for _, path := range n.Open {
			if was[path] {
				add(Change{What: OpenPaths, Weight: More, Service: n.Service, Subject: path, Old: path, New: path})
			}
		}
	}
}

func address(w Web) string {
	if w.Service == "" {
		return ""
	}
	return w.Service + ":" + strconv.Itoa(w.Port)
}

func secrets(old, new Plan, add func(Change)) {
	read := func(p Plan) map[string]Secret {
		m := map[string]Secret{}
		for _, s := range p.Secrets {
			m[s.Name] = s
		}
		return m
	}
	was, now := read(old), read(new)
	for _, name := range union(was, now) {
		if was[name] != now[name] {
			add(Change{What: SecretChanged, Weight: Same, Subject: name})
		}
	}
}

// storages says where files of the app go. What it has stays where it was, so the app begins without it.
func storages(old, new Plan, add func(Change)) {
	read := func(p Plan) map[string]Storage {
		m := map[string]Storage{}
		for _, s := range p.Storage {
			m[s.Name] = s
		}
		return m
	}
	place := func(s Storage) string {
		if s.Use {
			return "bucket"
		}
		return "folder"
	}
	was, now := read(old), read(new)
	for _, name := range union(was, now) {
		o, n := was[name], now[name]
		if equal(o, n) {
			continue
		}
		c := Change{What: StorageChanged, Weight: Same, Subject: name, Old: place(o), New: place(n)}
		if o.Use != n.Use {
			c.Weight = Risk
		}
		add(c)
	}
}

// signIns weighs how a family gets in: that never changes without the owner. What it sets in a container is a variable like any.
func signIns(old, new Plan, steers Weight, add func(Change)) {
	read := func(p Plan) OneSignIn {
		if p.OneSignIn == nil {
			return OneSignIn{}
		}
		s := *p.OneSignIn
		s.Use = false
		return s
	}
	o, n := read(old), read(new)
	sends := Same
	if len(new.SecretWords()) > 0 {
		sends = steers
	}
	weight := func(before, after []Step) Weight {
		if startsOther(before, after) {
			return steers
		}
		return sends
	}
	if !equal(o, n) {
		w := weight(o.steps(), n.steps())
		if n.Way != "" && o.Way != n.Way {
			w = More
		}
		add(Change{What: OneSignInChanged, Weight: w, Old: string(o.Way), New: string(n.Way)})
	}
	for _, name := range union(o.Set, n.Set) {
		changedVars(name, vars(Service{Env: o.Set[name]}), vars(Service{Env: n.Set[name]}), steers, add)
	}
	for _, way := range []string{WayMessages, WayMail} {
		sets := func(p Plan) map[string]Service {
			m := map[string]Service{}
			for _, s := range p.Sendings(way) {
				for name, vars := range s.Set {
					m[name] = Service{Env: append(m[name].Env, vars...)}
				}
			}
			return m
		}
		before, after := sets(old), sets(new)
		for _, name := range union(before, after) {
			changedVars(name, vars(before[name]), vars(after[name]), steers, add)
		}
	}
	if !equal([]any{old.Settings, old.Messages, old.Mail}, []any{new.Settings, new.Messages, new.Mail}) {
		add(Change{What: SettingsChanged, Weight: weight(settingSteps(old), settingSteps(new))})
	}
}

func changedVars(service string, before, after map[string]Text, steers Weight, add func(Change)) {
	for _, v := range union(before, after) {
		a, had := before[v]
		b, has := after[v]
		if had != has || !equal(a, b) {
			add(Change{What: Variables, Weight: steers, Service: service, Subject: v})
		}
	}
}

// startsOther says that a program runs that did not before, or with other words.
func startsOther(before, after []Step) bool {
	return slices.ContainsFunc(after, func(n Step) bool {
		return n.Run != nil && !slices.ContainsFunc(before, func(o Step) bool { return equal(o.Run, n.Run) })
	})
}

func (s OneSignIn) steps() []Step {
	out := slices.Concat(s.Enable, s.Renew, s.Link, s.Person, s.Round, s.After)
	return addSteps(out, s.Own, s.Filled, s.Still, s.Who)
}

func settingSteps(p Plan) (out []Step) {
	for _, s := range p.Settings {
		out = addSteps(append(out, s.Do...), s.There, s.Check)
	}
	for _, s := range slices.Concat(p.Messages, p.Mail) {
		out = append(out, s.Steps()...)
	}
	return out
}

func addSteps(to []Step, more ...*Step) []Step {
	for _, q := range more {
		if q != nil {
			to = append(to, *q)
		}
	}
	return to
}

func services(p Plan) map[string]Service {
	m := make(map[string]Service, len(p.Services))
	for _, s := range p.Services {
		m[s.Name] = s
	}
	return m
}

func vars(s Service) map[string]Text {
	m := make(map[string]Text, len(s.Env))
	for _, v := range s.Env {
		m[v.Name] = v.Value
	}
	return m
}

func set(in []string) map[string]bool {
	m := make(map[string]bool, len(in))
	for _, s := range in {
		m[s] = true
	}
	return m
}

func union[V any](a, b map[string]V) []string {
	keys := slices.Collect(maps.Keys(a))
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

func equal(a, b any) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && string(x) == string(y)
}
