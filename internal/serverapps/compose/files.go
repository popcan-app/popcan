package compose

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// filesDir is the folder beside the compose file that holds the owner's own files.
const filesDir = "files"

const maxSaid = 20

var (
	filled  = regexp.MustCompile(`\$?\$(?:\{[A-Za-z_][A-Za-z0-9_]*\}|[A-Za-z_][A-Za-z0-9_]*)`)
	envLike = regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z0-9]+)+$`)
)

// beside is a mount of ./name, which may be meant for a file that lies in ./files.
type beside struct {
	at           *node
	name, target string
}

func ownName(name string) string { return filesDir + "/" + name }

func (r *reader) ownAt(name string) []string {
	var out []string
	for p := range r.mine {
		if name == "." || inside(p, name) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// ownPath reads ./files/x as x and says what is wrong with it.
func (r *reader) ownPath(n *node, v string) (string, bool) {
	clean := path.Clean(v)
	if climbs(v) || path.IsAbs(v) || !inside(clean, filesDir) {
		r.refuse(n, spec.OutsideFiles, v)
		return "", false
	}
	name, ok := folderName(strings.TrimPrefix(clean, filesDir))
	if !ok {
		r.refuse(n, spec.BadValue, v)
		return "", false
	}
	if len(r.ownAt(name)) == 0 {
		r.refuse(n, spec.NoFile, "./"+clean)
		return "", false
	}
	return name, true
}

func (r *reader) ownMount(n *node, m *spec.Mount, clean string) bool {
	name, ok := r.ownPath(n, "./"+clean)
	if !ok {
		return false
	}
	if !m.ReadOnly {
		r.say(spec.Said, n, spec.FileReadOnly, "./"+clean)
	}
	m.Kind, m.Name, m.ReadOnly = spec.FromFiles, name, true
	r.used = append(r.used, name)
	return true
}

func (r *reader) start(n *node) {
	at := map[string]*node{}
	for _, item := range r.items(n) {
		var from, to *node
		r.strict(item, map[string]func(*node){"from": func(n *node) { from = n }, "to": func(n *node) { to = n }})
		if item.kind != mapping {
			continue
		}
		if from == nil || to == nil {
			missing := "from"
			if from != nil {
				missing = "to"
			}
			r.refuse(item, spec.Missing, missing)
			continue
		}
		s := spec.StartCopy{}
		v, ok := r.word(from)
		if ok {
			s.From, ok = r.ownPath(from, v)
		}
		if w, fine := r.word(to); !fine || !ok {
			continue
		} else if s.To, ok = r.startTo(to, w, r.isOwn(s.From)); !ok {
			continue
		}
		if slices.ContainsFunc(r.plan.Start, func(o spec.StartCopy) bool { return spec.Overlap(o.To, s.To) }) {
			r.refuse(to, spec.TargetTwice, "./"+s.To)
			continue
		}
		if len(r.plan.Start) == spec.MaxStarts {
			r.refuse(item, spec.TooMuch, strconv.Itoa(spec.MaxStarts))
			return
		}
		r.plan.Start, at[s.To] = append(r.plan.Start, s), from
		r.used = append(r.used, s.From)
	}
	r.starts = at
	sortBy(r.plan.Start, func(s spec.StartCopy) string { return s.To })
}

func (r *reader) isOwn(name string) bool {
	_, ok := r.mine[name]
	return ok
}

// startTo reads the place in the app's own folder. A folder a service mounts is always there, so only what is in a folder
// can be copied over it.
func (r *reader) startTo(n *node, v string, file bool) (string, bool) {
	clean := path.Clean(v)
	switch {
	case climbs(v):
		r.refuse(n, spec.PathUp, v)
		return "", false
	case !strings.HasPrefix(v, "./") || inside(clean, filesDir) || inside(clean, spec.KeptDir):
		r.refuse(n, spec.StartTarget, v)
		return "", false
	}
	name, ok := folderName(clean)
	if !ok {
		r.refuse(n, spec.BadValue, v)
		return "", false
	}
	seen := false
	for _, s := range r.plan.Services {
		for _, m := range s.Mounts {
			if m.Kind != spec.FromOwn {
				continue
			}
			if file && inside(m.Name, name) || file && name == "." {
				r.refuse(n, spec.StartTarget, v)
				return "", false
			}
			seen = seen || m.Name == "." || inside(name, m.Name)
		}
	}
	if !seen && !r.waits {
		r.refuse(n, spec.StartFolder, v)
		return "", false
	}
	return name, true
}

func (r *reader) fillFiles(n *node) {
	for _, item := range r.items(n) {
		v, ok := r.word(item)
		if !ok {
			continue
		}
		name, ok := r.ownPath(item, v)
		if !ok {
			continue
		}
		f, file := r.mine[name]
		_, twice := r.fills[name]
		switch {
		case twice:
			r.say(spec.Dropped, item, spec.Repeated, v)
		case !file:
			r.refuse(item, spec.FillFolder, v)
		case f.Binary:
			r.refuse(item, spec.FillBinary, v)
		case f.Size > spec.MaxFill:
			r.refuse(item, spec.FillLarge, v)
		default:
			t, found := r.fillText(name, f.Text)
			if !found {
				r.say(spec.Said, item, spec.FillNothing, v)
				t = nil
			}
			r.fills[name] = t
		}
	}
}

// fillText puts values where a name of them stands and leaves every other $ alone, since most files have a use of their
// own for it. $$NAME is the way to write the name of a value itself.
func (r *reader) fillText(name, text string) (spec.Text, bool) {
	out, found, last, said := spec.Text{}, false, 0, map[string]bool{}
	var plain strings.Builder
	flush := func() {
		if plain.Len() > 0 {
			out = append(out, spec.Part{Text: plain.String()})
			plain.Reset()
		}
	}
	for _, at := range filled.FindAllStringIndex(text, -1) {
		word := text[at[0]:at[1]]
		key := strings.Trim(strings.TrimLeft(word, "$"), "{}")
		value, known := r.known[key]
		if !known {
			if envLike.MatchString(key) && !said[key] && len(said) < maxSaid {
				said[key] = true
				line := strings.Count(text[:at[0]], "\n") + 1
				column := at[0] - strings.LastIndex(text[:at[0]], "\n")
				r.put(spec.Said, &node{file: ownName(name), line: line, column: column}, spec.FillLeft, key)
			}
			continue
		}
		plain.WriteString(text[last:at[0]])
		last, found = at[1], true
		if strings.HasPrefix(word, "$$") {
			plain.WriteString(word[1:])
			continue
		}
		for _, p := range value {
			if p.Text == "" {
				flush()
				out = append(out, p)
			} else {
				plain.WriteString(p.Text)
			}
		}
		if plain.Len() > MaxText {
			r.put(spec.Refused, &node{file: ownName(name), line: 1, column: 1}, spec.TooMuch, strconv.Itoa(MaxText))
			return nil, false
		}
	}
	plain.WriteString(text[last:])
	flush()
	return out, found
}

// ownFiles puts the files something uses into the plan and names the others.
func (r *reader) ownFiles(root *node) {
	unused := 0
	for _, name := range slices.Sorted(maps.Keys(r.mine)) {
		if !slices.ContainsFunc(r.used, func(u string) bool { return u == "." || inside(name, u) }) {
			if r.all != nil && slices.ContainsFunc(r.all.used, func(u string) bool { return u == "." || inside(name, u) }) {
				continue
			}
			if unused++; unused <= maxSaid {
				r.put(spec.Said, root, spec.FileUnused, "./"+ownName(name))
			}
			continue
		}
		f := r.mine[name]
		r.plan.Files = append(r.plan.Files, spec.File{Path: name, Sum: f.Sum, Size: f.Size, Run: f.Run, Fill: r.fills[name]})
	}
	for _, s := range r.plan.Start {
		for _, f := range spec.FilesAt(r.plan.Files, s.From) {
			if slices.ContainsFunc(f.Fill, func(p spec.Part) bool { return p.Secret != "" }) {
				r.say(spec.Said, r.starts[s.To], spec.StartSecret, "./"+ownName(f.Path))
			}
		}
	}
}

// missed says where a file that came along from another server does not reach the app, as compose elsewhere mounts it.
func (r *reader) missed() {
	for _, b := range r.besides {
		if b.name == "." || slices.ContainsFunc(r.plan.Start, func(s spec.StartCopy) bool { return spec.Overlap(s.To, b.name) }) {
			continue
		}
		ext := path.Ext(b.name)
		switch {
		case len(r.ownAt(b.name)) > 0:
			r.say(spec.Said, b.at, spec.OwnBeside, b.name)
		case ext != "" && ext != ".d" && ext != path.Base(b.name) && ext == path.Ext(b.target):
			r.say(spec.Said, b.at, spec.OwnFileMissing, b.name)
		}
	}
}
