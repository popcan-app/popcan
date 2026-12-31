package compose

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	dataRoot = "/DATA"
	appData  = dataRoot + "/AppData"
)

type volume struct {
	shared string
	at     *node
}

var (
	volumeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,99}$`)
	fileMode   = regexp.MustCompile(`^0?[0-7]{3,4}$`)
	sockets    = []string{"docker.sock", "podman.sock", "containerd.sock", "crio.sock"}
	timeFiles  = []string{"/etc/localtime", "/etc/timezone", "/usr/share/zoneinfo"}
)

func trimmed(s string) string {
	if s == "" {
		return ""
	}
	return path.Clean(s)
}

func climbs(s string) bool { return slices.Contains(strings.Split(s, "/"), "..") }

func inside(s, dir string) bool { return s == dir || strings.HasPrefix(s, dir+"/") }

func printable(s string) bool {
	return !strings.ContainsFunc(s, func(c rune) bool { return unicode.IsControl(c) || !unicode.IsPrint(c) })
}

func target(s string) (string, bool) {
	if !strings.HasPrefix(s, "/") || climbs(s) || len(s) > 512 || !printable(s) || strings.Contains(s, ":") {
		return "", false
	}
	return path.Clean(s), true
}

func mountable(s string) bool {
	if s == "/" || inside(s, "/proc") || inside(s, "/sys") {
		return false
	}
	return !inside(s, "/dev") || inside(s, "/dev/shm")
}

func folderName(s string) (string, bool) {
	s = path.Clean(strings.Trim(s, "/"))
	if s == "" || s == "." {
		return ".", true
	}
	if len(s) > 200 || !printable(s) || strings.ContainsAny(s, `:\`) {
		return "", false
	}
	return s, true
}

func (r *reader) topVolumes(n *node) {
	r.each(n, r.eachName(n, func(key string, at, n *node) {
		v := volume{at: at}
		if !volumeName.MatchString(key) {
			r.refuse(at, spec.BadName, key)
			return
		}
		r.each(n, map[string]func(*node){
			"driver": func(n *node) {
				if d, ok := r.word(n); ok && d != "local" && d != "" {
					r.refuse(n, spec.VolumeDriver, d)
				}
			},
			"driver_opts": r.never(spec.VolumeDriver, "driver_opts"),
			"external": func(n *node) {
				if on, ok := r.flag(n); ok && on {
					r.refuse(n, spec.VolumeDriver, "external")
				}
			},
			"name":   func(n *node) { r.say(spec.Dropped, n, spec.OwnRules, "name") },
			"labels": r.drop(spec.OwnRules, "labels"),
			"x-popcan": func(n *node) {
				r.strict(n, map[string]func(*node){"folder": func(n *node) {
					s, ok := r.word(n)
					if !ok {
						return
					}
					if climbs(s) {
						r.refuse(n, spec.PathUp, s)
						return
					}
					if v.shared, ok = folderName(s); !ok || s == "" || strings.Contains(s, "$") {
						r.refuse(n, spec.BadValue, s)
					}
				}})
			},
		})
		r.volumes[key] = v
	}))
}

func (r *reader) eachName(n *node, read func(key string, at, n *node)) map[string]func(*node) {
	out := map[string]func(*node){}
	for _, f := range n.keys {
		out[f.name] = func(*node) { read(f.name, f.at, f.node) }
	}
	return out
}

func (r *reader) mounts(s *spec.Service, n *node) (timeFile bool) {
	for _, item := range r.items(n) {
		source, to, kind := "", "", ""
		m := spec.Mount{}
		at := item
		if item.kind == mapping {
			good := r.long(item, &m, &source, &to, &kind)
			if !good {
				continue
			}
		} else {
			v, ok := r.word(item)
			if !ok {
				continue
			}
			if source, to, ok = r.short(item, v, &m); !ok {
				continue
			}
		}
		clean, ok := target(to)
		if !ok || !mountable(clean) {
			r.refuse(at, spec.BadTarget, to)
			continue
		}
		m.Target = clean
		if kind == "tmpfs" {
			m.Kind = spec.FromMemory
		} else {
			dropped, ok := r.source(s, at, source, kind, &m)
			timeFile = timeFile || dropped
			if dropped || !ok {
				continue
			}
		}
		r.mount(s, at, m)
	}
	return timeFile
}

func (r *reader) mount(s *spec.Service, at *node, m spec.Mount) {
	if slices.ContainsFunc(s.Mounts, func(o spec.Mount) bool { return o.Target == m.Target }) {
		r.refuse(at, spec.TargetTwice, m.Target)
		return
	}
	if m.Kind == spec.FromShared {
		r.say(spec.Asks, at, spec.SharedCode(m.Name), m.Name)
	}
	s.Mounts = append(s.Mounts, m)
}

func (r *reader) short(n *node, v string, m *spec.Mount) (source, to string, ok bool) {
	parts := strings.Split(v, ":")
	switch len(parts) {
	case 1:
		return "", parts[0], true
	case 2:
		return parts[0], parts[1], true
	case 3:
	default:
		r.refuse(n, spec.BadValue, v)
		return "", "", false
	}
	for option := range strings.SplitSeq(parts[2], ",") {
		switch option {
		case "ro":
			m.ReadOnly = true
		case "rw":
		case "z", "Z", "nocopy", "cached", "delegated", "consistent":
			r.say(spec.Dropped, n, spec.MountOption, option)
		case "shared", "rshared", "slave", "rslave", "private", "rprivate":
			r.refuse(n, spec.Propagation, option)
			return "", "", false
		default:
			r.refuse(n, spec.BadValue, option)
			return "", "", false
		}
	}
	return parts[0], parts[1], true
}

func (r *reader) long(n *node, m *spec.Mount, source, to, kind *string) bool {
	before := len(r.lines)
	text := func(s *string) func(*node) { return func(n *node) { *s, _ = r.word(n) } }
	option := func(name string) func(*node) { return r.drop(spec.MountOption, name) }
	r.each(n, map[string]func(*node){
		"type":        text(kind),
		"source":      text(source),
		"target":      text(to),
		"read_only":   r.set(&m.ReadOnly),
		"consistency": option("consistency"),
		"bind": func(n *node) {
			r.each(n, map[string]func(*node){
				"create_host_path": func(n *node) { _, _ = r.flag(n) },
				"propagation":      r.never(spec.Propagation, "propagation"),
				"selinux":          option("selinux"),
			})
		},
		"volume": func(n *node) { r.each(n, map[string]func(*node){"nocopy": option("nocopy")}) },
		"tmpfs": func(n *node) {
			r.each(n, map[string]func(*node){
				"size": func(n *node) { m.Size, _ = r.size(n, 0, maxShared) },
				"mode": option("mode"),
			})
		},
	})
	for _, l := range r.lines[before:] {
		if l.Answer == spec.Refused {
			return false
		}
	}
	switch *kind {
	case "bind", "volume", "tmpfs":
	case "":
		r.refuse(n, spec.Missing, "type")
		return false
	default:
		r.refuse(n, spec.NotSupported, *kind)
		return false
	}
	switch {
	case *kind == "tmpfs" && *source != "":
		r.refuse(n.get("source"), spec.WrongForm, "source")
		return false
	case *kind != "tmpfs" && !n.get("tmpfs").empty():
		r.refuse(n.get("tmpfs"), spec.WrongForm, "tmpfs")
		return false
	case *to == "":
		r.refuse(n, spec.Missing, "target")
		return false
	case *kind == "bind" && *source == "":
		r.refuse(n, spec.Missing, "source")
		return false
	}
	return true
}

func (r *reader) source(s *spec.Service, n *node, source, kind string, m *spec.Mount) (dropped, ok bool) {
	named := kind == "volume" || kind == "" && !strings.HasPrefix(source, ".") && !strings.Contains(source, "/") && !strings.HasPrefix(source, "~")
	clean := path.Clean(source)
	switch {
	case named && source == "":
		folder := s.Name + "-" + strings.ReplaceAll(strings.Trim(m.Target, "/"), "/", "-")
		return false, r.own(n, m, folder, "unnamed:"+s.Name+":"+m.Target)
	case named:
		v, declared := r.volumes[source]
		if !declared {
			r.refuse(n, spec.UnknownFolder, source)
			return false, false
		}
		if v.shared != "" {
			m.Kind, m.Name = spec.FromShared, v.shared
			return false, true
		}
		return false, r.own(n, m, source, "volume:"+source)
	case slices.Contains(sockets, path.Base(clean)):
		r.refuse(n, spec.EngineSocket, source)
		return false, false
	case climbs(source):
		r.refuse(n, spec.PathUp, source)
		return false, false
	case strings.HasPrefix(source, ".") && inside(clean, filesDir):
		return false, r.ownMount(n, m, clean)
	case strings.HasPrefix(source, "."):
		if !r.own(n, m, clean, "own") {
			return false, false
		}
		r.besides = append(r.besides, beside{n, m.Name, m.Target})
		return false, true
	case slices.ContainsFunc(timeFiles, func(f string) bool { return inside(clean, f) }):
		r.say(spec.Dropped, n, spec.TimeFile, source)
		return true, true
	case inside(clean, appData):
		return false, r.appFolder(n, m, strings.TrimPrefix(strings.TrimPrefix(clean, appData), "/"))
	case inside(clean, dataRoot):
		folder, ok := folderName(strings.TrimPrefix(clean, dataRoot))
		if !ok {
			r.refuse(n, spec.BadValue, source)
			return false, false
		}
		m.Kind, m.Name = spec.FromShared, folder
		return false, true
	}
	r.refuse(n, spec.MachinePath, source)
	return false, false
}

func (r *reader) appFolder(n *node, m *spec.Mount, rest string) bool {
	if rest == "" {
		r.refuse(n, spec.AllApps, appData)
		return false
	}
	app, folder, _ := strings.Cut(rest, "/")
	if strings.EqualFold(app, r.plan.App) {
		return r.own(n, m, folder, "own")
	}
	r.say(spec.Said, n, spec.OtherFolder, app)
	return r.own(n, m, rest, "of:"+app)
}

func (r *reader) own(n *node, m *spec.Mount, folder, origin string) bool {
	name, ok := folderName(folder)
	if !ok || inside(name, spec.KeptDir) {
		r.refuse(n, spec.BadValue, folder)
		return false
	}
	if had, twice := r.origins[name]; twice && had != origin {
		r.refuse(n, spec.FolderTwice, name)
		return false
	}
	r.origins[name] = origin
	m.Kind, m.Name = spec.FromOwn, name
	return true
}

func (r *reader) tmpfs(s *spec.Service, n *node) {
	items := []*node{n}
	if n.kind != scalar {
		items = r.items(n)
	}
	for _, item := range items {
		v, ok := r.word(item)
		if !ok {
			continue
		}
		to, options, _ := strings.Cut(v, ":")
		clean, ok := target(to)
		if !ok || !mountable(clean) {
			r.refuse(item, spec.BadTarget, to)
			continue
		}
		m := spec.Mount{Kind: spec.FromMemory, Target: clean}
		for option := range strings.SplitSeq(options, ",") {
			size, sized := strings.CutPrefix(option, "size=")
			switch {
			case option == "" || option == "rw":
			case option == "ro":
				m.ReadOnly = true
			case sized:
				b, ok := bytesOf(size)
				switch {
				case !ok:
					r.refuse(item, spec.BadValue, option)
				case b > maxShared:
					r.refuse(item, spec.AboveLimit, option)
				}
				m.Size = b
			default:
				r.say(spec.Dropped, item, spec.MountOption, option)
			}
		}
		r.mount(s, item, m)
	}
}

// configKey and secretKey stand before a name in reader.texts.
const (
	configKey = "configs."
	secretKey = "secrets."
	secretDir = "/run/secrets/"
)

func (r *reader) topConfigs(n *node) {
	r.each(n, r.eachName(n, func(key string, at, n *node) {
		c := spec.Config{Name: key, Content: spec.Text{}}
		filled, file := false, false
		if !volumeName.MatchString(key) {
			r.refuse(at, spec.BadName, key)
			return
		}
		r.each(n, map[string]func(*node){
			"content": func(n *node) {
				if v, ok := r.words(n); ok {
					c.Content = v
				}
				filled = true
			},
			"name":        func(n *node) { r.say(spec.Dropped, n, spec.OwnRules, "name") },
			"file":        func(n *node) { file = true; r.fileOf(n, configKey+key) },
			"environment": func(n *node) { filled = true; r.refuse(n, spec.NotSupported, "environment") },
			"external":    func(n *node) { filled = true; r.refuse(n, spec.NotSupported, "external") },
		})
		switch {
		case file && filled:
			r.refuse(at, spec.WrongForm, "file")
			return
		case file:
			return
		case !filled:
			r.refuse(at, spec.Missing, "content")
		}
		r.plan.Configs = append(r.plan.Configs, c)
	}))
}

// topSecrets reads secrets of compose, which are files here. Those Popcan makes or asks for are in x-popcan.
func (r *reader) topSecrets(n *node) {
	r.each(n, r.eachName(n, func(key string, at, n *node) {
		file := false
		if !volumeName.MatchString(key) {
			r.refuse(at, spec.BadName, key)
			return
		}
		other := func(name string) func(*node) {
			return func(n *node) { file = true; r.refuse(n, spec.NotSupported, name) }
		}
		r.each(n, map[string]func(*node){
			"file":        func(n *node) { file = true; r.fileOf(n, secretKey+key) },
			"name":        func(n *node) { r.say(spec.Dropped, n, spec.OwnRules, "name") },
			"environment": other("environment"),
			"external":    other("external"),
		})
		if !file {
			r.refuse(at, spec.Missing, "file")
		}
	}))
}

// fileOf notes the name also when the file is refused, so that whoever uses it is not refused too.
func (r *reader) fileOf(n *node, key string) {
	r.texts[key] = ""
	if v, ok := r.word(n); ok {
		r.texts[key], _ = r.ownFile(n, v)
	}
}

// bareSecrets warns of a file that is a secret and has no value put in: then the password itself stands in it.
func (r *reader) bareSecrets() {
	for key, name := range r.texts {
		if strings.HasPrefix(key, secretKey) && name != "" && !r.awayFile(name) && r.mine[name].Size > 0 &&
			!slices.ContainsFunc(r.fills[name], func(p spec.Part) bool { return p.Secret != "" }) {
			r.looksSecret(name, 1)
		}
	}
}

func (r *reader) useTexts(s *spec.Service, n *node, kind string) {
	for _, item := range r.items(n) {
		source, to := "", ""
		if item.kind == mapping {
			r.each(item, map[string]func(*node){
				"source": func(n *node) { source, _ = r.word(n) },
				"target": func(n *node) { to, _ = r.word(n) },
				"uid":    r.drop(spec.MountOption, "uid"),
				"gid":    r.drop(spec.MountOption, "gid"),
				"mode": func(n *node) {
					if fileMode.MatchString(n.raw) {
						r.say(spec.Dropped, n, spec.MountOption, n.raw)
						return
					}
					r.refuse(n, spec.BadValue, n.raw)
				},
			})
		} else {
			source, _ = r.word(item)
		}
		switch {
		case kind == secretKey && !strings.HasPrefix(to, "/"):
			to = secretDir + cmp.Or(to, source)
		case to == "":
			to = "/" + source
		}
		clean, ok := target(to)
		name, file := r.texts[kind+source]
		switch {
		case file && ok && mountable(clean):
			if name != "" {
				r.used = append(r.used, name)
				r.mount(s, item, spec.Mount{Kind: spec.FromFiles, Name: name, Target: clean, ReadOnly: true})
			}
		case !file && (kind == secretKey || !slices.ContainsFunc(r.plan.Configs, func(c spec.Config) bool { return c.Name == source })):
			r.refuse(item, spec.UnknownFolder, source)
		case !ok || !mountable(clean):
			r.refuse(item, spec.BadTarget, to)
		default:
			r.mount(s, item, spec.Mount{Kind: spec.FromConfig, Name: source, Target: clean, ReadOnly: true})
		}
	}
}

// owners gives each folder to the user of a service that writes there, first to one the file names.
func (r *reader) owners() {
	type key struct {
		kind spec.FolderKind
		name string
	}
	found, rank := map[key]spec.Folder{}, map[key]int{}
	for _, s := range r.plan.Services {
		for _, m := range s.Mounts {
			k := key{spec.FolderKind(m.Kind), m.Name}
			if m.Kind != spec.FromOwn && m.Kind != spec.FromShared {
				continue
			}
			v := 1
			if !m.ReadOnly {
				v += 2
			}
			if r.users[s.Name] != "" {
				v++
			}
			if v > rank[k] {
				rank[k] = v
				found[k] = spec.Folder{Kind: k.kind, Name: k.name, User: r.users[s.Name], From: s.Name}
			}
		}
	}
	for _, f := range found {
		r.plan.Folders = append(r.plan.Folders, f)
	}
	sortBy(r.plan.Folders, func(f spec.Folder) string { return string(f.Kind) + "\x00" + f.Name })
}
