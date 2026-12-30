package compose

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
)

var (
	envName   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
	envExport = regexp.MustCompile(`^export[ \t]+`)
	envNote   = regexp.MustCompile(`[ \t]#`)
)

// envLine is one variable of an env_file. A plain one is taken as it stands, without looking for values in it.
type envLine struct {
	name, value  string
	given, plain bool
	line, column int
}

// envRead is a file as it was read. Its faults are said once, however many services name it.
type envRead struct {
	lines []envLine
	ok    bool
}

// envFiles puts the variables of env_file below environment, where those of the compose file come first.
func (r *reader) envFiles(root *node) {
	services := root.get("services")
	if services == nil {
		return
	}
	for _, f := range services.keys {
		if n := f.node.get("env_file"); n != nil && n.kind != none {
			r.envInto(f.node, n)
		}
	}
}

func (r *reader) envInto(service, n *node) {
	found, order, seen := map[string]*node{}, []string{}, map[string]bool{}
	for _, item := range r.items(n) {
		name, raw, ok := r.envItem(item)
		if !ok {
			continue
		}
		if seen[name] {
			r.say(spec.Dropped, item, spec.Repeated, "./"+ownName(name))
			continue
		}
		seen[name] = true
		for _, l := range r.envLines(name, raw) {
			at := &node{kind: scalar, raw: l.value, tag: "!!str", file: ownName(name), line: l.line, column: l.column}
			if l.plain {
				at.text = spec.Plain(l.value)
			}
			if !l.given {
				at.kind = none
			}
			before, had := found[l.name]
			if !had {
				order = append(order, l.name)
			} else if !l.given && before.kind != none {
				continue
			}
			found[l.name] = at
		}
		if len(order) > maxList {
			r.refuse(item, spec.TooMuch, strconv.Itoa(maxList))
			return
		}
	}
	if len(order) == 0 {
		return
	}
	env := &node{kind: mapping, file: n.file, line: n.line, column: n.column, path: n.path, owner: n.owner}
	at := slices.IndexFunc(service.keys, func(f field) bool { return f.name == "environment" })
	if at >= 0 && service.keys[at].node.kind != none {
		if service.keys[at].node.kind != mapping {
			return
		}
		here := *service.keys[at].node
		env = &here
		env.keys = slices.Clone(env.keys)
	}
	own := map[string]int{}
	for i, f := range env.keys {
		own[f.name] = i
	}
	for _, name := range order {
		v := found[name]
		i, there := own[name]
		if there {
			_, known := r.known[name]
			if env.keys[i].node.kind != none || known {
				continue
			}
		}
		if v.kind == scalar && v.text == nil {
			v.text = r.expand(v)
		}
		if f := (field{name, v, v}); there {
			env.keys[i] = f
		} else {
			env.keys = append(env.keys, f)
		}
	}
	if at >= 0 {
		service.keys[at].node = env
		return
	}
	service.keys = append(service.keys, field{"environment", env, env})
}

func (r *reader) envItem(item *node) (name string, raw, ok bool) {
	from, needed := item, true
	if item.kind == mapping {
		from = nil
		r.each(item, map[string]func(*node){
			"path": func(n *node) { from = n },
			"required": func(n *node) {
				if v, ok := r.flag(n); ok {
					needed = v
				}
			},
			"format": func(n *node) {
				if v, ok := r.word(n); ok && v != "raw" {
					r.refuse(n, spec.BadValue, v)
				}
				raw = true
			},
		})
		if from == nil {
			r.refuse(item, spec.Missing, "path")
			return "", false, false
		}
	}
	v, ok := r.word(from)
	if !ok {
		return "", false, false
	}
	if clean := path.Clean(v); !needed && !climbs(v) && strings.HasPrefix(clean, filesDir+"/") && len(r.ownAt(clean[len(filesDir)+1:])) == 0 {
		r.say(spec.Dropped, from, spec.NoFile, v)
		return "", false, false
	}
	if name, ok = r.ownFile(from, v); !ok {
		return "", false, false
	}
	if f := r.mine[name]; f.Binary || f.Size > spec.MaxFill {
		r.refuse(from, spec.BadValue, v)
		return "", false, false
	}
	r.used = append(r.used, name)
	return name, raw, true
}

// ownFile is ownPath for a place where a folder is no use.
func (r *reader) ownFile(n *node, v string) (string, bool) {
	name, ok := r.ownPath(n, v)
	if ok && !r.isOwn(name) {
		r.refuse(n, spec.BadValue, v)
		return "", false
	}
	return name, ok
}

func (r *reader) envLines(name string, raw bool) []envLine {
	key := name
	if raw {
		key += "\x00"
	}
	read, had := r.envs[key]
	if !had {
		read.lines, read.ok = r.parseEnv(name, r.mine[name].Text, raw)
		r.envs[key] = read
	}
	if !read.ok {
		return nil
	}
	return read.lines
}

// parseEnv reads NAME=value lines as docker compose does: # begins a note, quotes keep blanks and line ends, and between
// single quotes a $ is a $.
func (r *reader) parseEnv(name, text string, raw bool) ([]envLine, bool) {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	var out []envLine
	faults := 0
	for line := 1; text != "" && faults < maxSaid; {
		row, rest, _ := strings.Cut(text, "\n")
		l := envLine{line: line, plain: raw}
		body := strings.TrimLeft(row, " \t")
		body = body[len(envExport.FindString(body)):]
		l.column = len(row) - len(body) + 1
		text, line = rest, line+1
		if strings.TrimSpace(body) == "" || body[0] == '#' {
			continue
		}
		var value string
		l.name, value, l.given = strings.Cut(body, "=")
		l.name = strings.TrimSpace(l.name)
		ok := envName.MatchString(l.name)
		switch bare := strings.TrimLeft(value, " \t"); {
		case !ok:
		case raw:
			l.value = value
		case bare != "" && (bare[0] == '"' || bare[0] == '\''):
			if rest != "" {
				bare += "\n" + rest
			}
			var used int
			if l.value, used, ok = quoted(bare); !ok {
				break
			}
			l.plain = bare[0] == '\''
			after, next, _ := strings.Cut(bare[used:], "\n")
			after = strings.TrimSpace(after)
			ok = after == "" || after[0] == '#'
			text, line = next, line+strings.Count(bare[:used], "\n")
		default:
			if at := envNote.FindStringIndex(value); at != nil {
				value = value[:at[0]]
			}
			l.value = strings.TrimSpace(value)
		}
		if !ok {
			r.put(spec.Refused, &node{file: ownName(name), line: l.line, column: l.column}, spec.WrongForm, "")
			faults++
			continue
		}
		if len(out) == maxList {
			r.put(spec.Refused, &node{file: ownName(name), line: l.line, column: l.column}, spec.TooMuch, strconv.Itoa(maxList))
			return nil, false
		}
		if len(sketch.FindSecrets(l.name+`="`+l.value+`"`, "")) > 0 {
			r.looksSecret(name, l.line)
		}
		out = append(out, l)
	}
	return out, faults == 0
}

// quoted reads what stands between the first quote of s and the one that ends it, and how much of s that is.
func quoted(s string) (value string, used int, ok bool) {
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case c == s[0]:
			return b.String(), i + 1, true
		case c != '\\' || i+1 == len(s):
			b.WriteByte(c)
			continue
		}
		i++
		switch n := s[i]; {
		case n == s[0]:
			b.WriteByte(n)
		case s[0] == '\'':
			b.WriteByte('\\')
			i--
		case n == '\\':
			b.WriteByte('\\')
		case n == '$':
			b.WriteString("$$")
		case n == 'n':
			b.WriteByte('\n')
		case n == 'r':
			b.WriteByte('\r')
		case n == 't':
			b.WriteByte('\t')
		default:
			b.WriteByte('\\')
			b.WriteByte(n)
		}
	}
	return "", 0, false
}

// looksSecret warns once of a file, as serverapps does of any own file with a password in it.
func (r *reader) looksSecret(name string, line int) {
	if !r.warned[name] {
		r.warned[name] = true
		r.put(spec.Said, &node{file: ownName(name), line: line, column: 1}, spec.LooksSecret, ownName(name))
	}
}
