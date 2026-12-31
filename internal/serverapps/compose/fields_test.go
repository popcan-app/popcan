package compose

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const fieldsBase = `name: notes
services:
  web: {image: example.org/notes:1.4, volumes: ["./data:/data"]}
  db: {image: example.org/db:1.4}
  more: {image: example.org/more:1.4, profiles: [extra], volumes: ["/DATA/Media:/media"]}
  most: {image: example.org/most:1.4, profiles: [other]}
configs: {settings: {content: a}}
secrets: {db_password: {file: ./files/db_password.txt}}
x-popcan: {version: 1, secrets: {DB_PASSWORD: {make: password}}}
`

// names are what the test calls a thing whose name the owner chooses, around is what a field needs beside it.
var (
	names = map[string]string{
		"services": "web", "services.*.depends_on": "db", "services.*.networks": "default", "volumes": "data", "networks": "default",
		"configs": "settings", "secrets": "db_password", "x-popcan.secrets": "DB_PASSWORD", "x-popcan.copies.folders": "data",
		"x-popcan.storage": "files", "x-popcan.parts": "extra", "x-popcan.pages": "db", "x-popcan.storage.*.set": "web",
	}
	around = map[string]string{
		"services.*.volumes[]":        "{type: bind, source: ./more, target: /more}",
		"services.*.volumes[]/tmpfs":  "{type: tmpfs, target: /more}",
		"services.*.ports[]":          "{target: 8080}",
		"services.*.configs[]":        "{source: settings, target: /etc/app.conf}",
		"services.*.secrets[]":        "{source: db_password}",
		"services.*.env_file[]":       "{path: ./files/app.env}",
		"services.*.networks.*":       "{}",
		"x-popcan.secrets.*":          "{}",
		"x-popcan.pages.*":            "{port: 8081, title: Tables}",
		"x-popcan.storage.*":          "{ask: Pictures}",
		"x-popcan.copies.databases[]": "{service: web, kind: postgres}",
		"x-popcan.connect[]":          "{from: web, app: wiki, service: db}",
		"x-popcan.start[]":            "{from: ./files/app.conf, to: ./data/app.conf}",
		"services.*.ulimits.nofile":   "{soft: 1024, hard: 4096}",
		"services.*.depends_on.*":     "{condition: service_started}",
		"services.*":                  "{image: example.org/notes:1.4, volumes: ['./data:/data']}",
	}
	itemAt = regexp.MustCompile(`\[\d+\]`)
)

func yamlOf(t *testing.T, s string) *yaml.Node {
	t.Helper()
	var n yaml.Node
	if err := yaml.Unmarshal([]byte(s), &n); err != nil || len(n.Content) != 1 {
		t.Fatalf("%q is no YAML: %v", s, err)
	}
	return n.Content[0]
}

func putAt(m *yaml.Node, key string, v *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = v
			return
		}
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, v)
}

func at(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// fileWith writes the example of a field where it belongs, inside the examples of what it is in.
func fileWith(t *testing.T, all map[string]Field, f Field) []byte {
	t.Helper()
	base := fieldsBase
	page := "{version: 1, web: {service: web, port: 8080, title: Notes},"
	switch {
	case strings.HasPrefix(f.Path, "x-popcan-pack.setup"):
		base = strings.Replace(base, "{version: 1,", page, 1)
	case strings.HasPrefix(f.Path, "x-popcan.pages"):
		base = strings.Replace(base, "{version: 1,", page+" first: none,", 1)
	case f.Path == "x-popcan.folders":
		base = strings.Replace(base, ", profiles: [extra]", "", 1)
	}
	root := yamlOf(t, base)
	here, path := root, ""
	steps := strings.Split(f.Path, ".")
	for i, step := range steps {
		name, inList := strings.CutSuffix(step, "[]")
		if name == "*" {
			name = names[path]
			if name == "" {
				t.Fatalf("%s: what is a name in %s?", f.Path, path)
			}
		}
		if path != "" {
			path += "."
		}
		path += step
		if i == len(steps)-1 {
			putAt(here, name, yamlOf(t, f.Example))
			break
		}
		next := at(here, name)
		special, ok := around[strings.TrimSuffix(path, "[]")]
		if inList {
			special, ok = around[path]
			if deeper, found := around[path+"/"+steps[i+1]]; found {
				special = deeper
			}
		}
		switch {
		case inList:
			next = yamlOf(t, special)
			putAt(here, name, &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{next}})
		case next == nil || next.Kind != yaml.MappingNode || step == "*" && ok && path != "services.*":
			next = yamlOf(t, "{}")
			if ok {
				next = yamlOf(t, special)
			} else if x := all[path]; x.Example != "" && x.Form == AMap && step != "volumes" && step != "configs" && step != "networks" && step != "secrets" {
				next = yamlOf(t, x.Example)
			}
			putAt(here, name, next)
		}
		here = next
	}
	b, err := yaml.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTheListOfFieldsIsWhatTheReaderTakes(t *testing.T) {
	t.Parallel()
	all, named, listed := map[string]Field{}, map[string]bool{}, map[string]bool{}
	for _, f := range Fields() {
		if _, twice := all[f.Path]; twice {
			t.Errorf("%s is there twice", f.Path)
		}
		if i := strings.LastIndex(f.Path, "."); i > 0 && all[strings.TrimSuffix(f.Path[:i], "[]")].Path == "" {
			t.Errorf("%s comes before what it is in", f.Path)
		}
		all[f.Path] = f
		if parent, ok := strings.CutSuffix(f.Path, ".*"); ok {
			named[parent] = true
		} else {
			listed[f.Path] = true
		}
	}
	taken := map[string]bool{}
	trace := func(path string, readers map[string]func(*node)) {
		steps := strings.Split(itemAt.ReplaceAllString(path, "[]"), ".")
		at := ""
		for _, step := range steps {
			if named[at] {
				step = "*"
			}
			if at != "" {
				at += "."
			}
			at += step
		}
		if named[at] {
			return
		}
		for key := range readers {
			taken[strings.TrimPrefix(at+"."+key, ".")] = true
		}
	}
	own := map[string]Own{}
	for name, text := range map[string]string{"app.conf": "$DB_PASSWORD", "app.env": "LEVEL=3\n", "db_password.txt": "$DB_PASSWORD"} {
		own[name] = Own{Sum: strings.Repeat("a", 64), Size: int64(len(text)), Text: text}
	}
	for _, f := range Fields() {
		file := bytes.Replace(fileWith(t, all, f), []byte("{content: a, file:"), []byte("{file:"), 1)
		over := []byte{}
		switch f.Path {
		case "x-popcan.parts.*.use":
			file, over = fileWith(t, all, all["x-popcan.parts.*"]), []byte("x-popcan: {parts: {extra: {use: true}}}\n")
		case "x-popcan.parts.*.needs":
			file = bytes.Replace(file, []byte("parts: {"), []byte("parts: {other: {name: Other, text: More.}, "), 1)
		}
		r := newReader(Files{Compose: file, Override: over, Own: own}, berlin)
		r.trace = trace
		_, lines := r.answer()
		is := func(a spec.Answer) bool {
			return slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Answer == a && (f.Code == "" || l.Code == f.Code) })
		}
		switch {
		case f.Use == Used && spec.Blocked(lines), f.Use == Dropped && (!is(spec.Dropped) || spec.Blocked(lines)), f.Use == Refused && !is(spec.Refused):
			t.Errorf("%s is said to be %s:\n%s%+v", f.Path, f.Use, file, lines)
		}
	}
	for p := range taken {
		if !listed[p] {
			t.Errorf("the reader takes %s and the list does not have it", p)
		}
	}
	for p := range listed {
		if !taken[p] {
			t.Errorf("the list has %s and the reader does not take it", p)
		}
	}
}

func TestEveryFieldSaysWhatItIs(t *testing.T) {
	t.Parallel()
	keys := map[string]string{}
	for _, f := range Fields() {
		if (f.Use == Used) == (f.Says == "") || (f.Use == Used) != (f.Code == "") {
			t.Errorf("%s: %+v", f.Path, f)
		}
		if f.Says != "" && !strings.HasSuffix(f.Says, ".") || len(f.Says) > 160 {
			t.Errorf("%s: %q", f.Path, f.Says)
		}
		if other, twice := keys[f.Key()]; twice {
			t.Errorf("%s and %s have one key", f.Path, other)
		}
		keys[f.Key()] = f.Path
	}
}
