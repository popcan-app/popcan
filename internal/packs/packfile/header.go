package packfile

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/workspace"
)

// MaxHeader is the size of pack.yaml.
const MaxHeader = 32 << 10

var errWrite = errors.New("packfile: this header cannot be written so that it reads back the same")

// Parse reads pack.yaml of the pack with this id. An empty id is not held against the header. A field that breaks a rule
// is empty in the header.
func Parse(id string, text []byte) (Header, []Problem) {
	h, r := parse(id, text)
	return h, r.problems
}

// LineOf is the line of a field of pack.yaml, such as server.disk.
func LineOf(text []byte, field string) int {
	_, r := parse("", text)
	return r.line(field)
}

func parse(id string, text []byte) (Header, *reading) {
	r := &reading{file: File, rules: headerRules, lines: map[string]int{}}
	h := Header{ID: id}
	root := r.tree(text, MaxHeader)
	if root == nil {
		return h, r
	}
	if line, other := otherFormat(root); other {
		r.refuse(line, "newer-format", "This pack needs a newer Popcan: it has another format than %d.", Format)
		return h, r
	}
	r.take(root, reflect.ValueOf(&h).Elem(), "", "")
	r.together(h)
	slices.SortStableFunc(r.problems, func(a, b Problem) int { return a.Line - b.Line })
	return h, r
}

func otherFormat(root *yaml.Node) (int, bool) {
	if root.Kind != yaml.MappingNode {
		return 0, false
	}
	for i := 0; i < len(root.Content); i += 2 {
		if v := root.Content[i+1]; root.Content[i].Value == "format" && v.Kind == yaml.ScalarNode && digits.MatchString(v.Value) {
			return v.Line, v.Value != strconv.Itoa(Format)
		}
	}
	return 0, false
}

// together is what the fields have to be beside each other.
func (r *reading) together(h Header) {
	if h.Version > 1 && h.News == "" && r.lines["news"] == 0 {
		r.refuse(r.line("version"), "missing", "news is missing: from version 2 on, say in one sentence what is new.")
	}
	seen := map[string]bool{}
	for i, a := range h.Authors {
		path := "authors[" + strconv.Itoa(i) + "]"
		if a == (Author{}) && r.lines[path+".github"] == 0 && r.lines[path+".name"] == 0 {
			r.refuse(r.line(path), "missing", "%s needs github or name.", path)
		}
		who := strings.ToLower(a.GitHub)
		if who == "" {
			who = " " + a.Name
		}
		if a != (Author{}) && seen[who] {
			r.refuse(r.line(path), "twice", "%s is there already. Name everybody once.", path)
		}
		seen[who] = true
	}
	if h.App != nil && h.Server != nil {
		r.refuse(r.line("server"), "two-apps", "A pack is about one app: keep app or server and make a second pack of the other.")
	}
	r.name(h)
	if h.App != nil {
		r.phone(*h.App)
	}
	if h.Server != nil && len(h.Server.Processors) == 2 && h.Server.Processors[0] == h.Server.Processors[1] {
		r.refuse(r.line("server.processors"), "twice", "server.processors names one twice.")
	}
	if h.Setup != nil {
		for i, ref := range h.Setup.Home {
			if ref != "" && slices.Contains(h.Setup.Home[:i], ref) {
				r.refuse(r.line("setup.home["+strconv.Itoa(i)+"]"), "twice", "%s is there already.", ref)
			}
		}
	}
	if h.Broken != nil {
		r.day("broken.since", h.Broken.Since)
	}
}

func (r *reading) day(path, day string) {
	if _, err := time.Parse(time.DateOnly, day); day != "" && err != nil {
		r.refuse(r.line(path), "bad-value", "%s cannot be %s. The calendar has no such day.", path, shown(day))
	}
}

func (r *reading) name(h Header) {
	if h.ID == "" {
		return
	}
	switch {
	case h.App != nil:
		if want := workspace.AppSlug(h.App.Package); h.App.Package != "" && h.ID != want {
			r.refuse(r.line("app.package"), "wrong-folder", "The folder of a pack for %s must be called %s.", h.App.Package, want)
		}
	case h.Server != nil:
		if !compose.ValidName(h.ID) {
			r.refuse(r.line("server"), "wrong-folder", "The folder %s cannot be the name of an app on the server. Use at most 40 small letters, digits and dashes.", shown(h.ID))
		}
	case !workspace.ValidSlug(h.ID):
		r.refuse(r.line(""), "wrong-folder", "The folder %s cannot be the name of a pack. Use at most 64 small letters, digits and dashes, a letter first.", shown(h.ID))
	}
}

func (r *reading) phone(a PhoneApp) {
	for i, s := range a.Signers {
		if s != "" && slices.Contains(a.Signers[:i], s) {
			r.refuse(r.line("app.signers["+strconv.Itoa(i)+"]"), "twice", "This certificate is there already.")
		}
	}
	for i, t := range a.Tried {
		path := "app.tried[" + strconv.Itoa(i) + "]"
		r.day(path+".on", t.On)
		if t.Code > 0 && t.Code < a.From {
			r.refuse(r.line(path+".code"), "below-from", "%d is lower than app.from, %d. Lower app.from, or take this version away with its takes.", t.Code, a.From)
		}
		if i > 0 && t.Code > a.Tried[i-1].Code && a.Tried[i-1].Code > 0 {
			r.refuse(r.line(path), "wrong-order", "The newest version comes first.")
		}
		if slices.ContainsFunc(a.Tried[:i], func(o Tried) bool { return o.Code == t.Code && o.Language == t.Language && t.Code > 0 }) {
			r.refuse(r.line(path), "twice", "This version is there already.")
		}
	}
}

// Write makes pack.yaml. It writes an unfinished header too, whose Parse then says what is missing, and refuses one that
// would read back as another.
func Write(h Header) ([]byte, error) {
	var b bytes.Buffer
	e := yaml.NewEncoder(&b)
	e.SetIndent(2)
	if e.Encode(h) != nil || e.Close() != nil {
		return nil, errWrite
	}
	r := &reading{file: File, lines: map[string]int{}}
	root := r.tree(b.Bytes(), MaxHeader)
	if root == nil {
		return nil, errWrite
	}
	var back Header
	if root.Decode(&back) != nil {
		return nil, errWrite
	}
	again, err := yaml.Marshal(back)
	first, errFirst := yaml.Marshal(h)
	if err != nil || errFirst != nil || !bytes.Equal(again, first) {
		return nil, errWrite
	}
	return b.Bytes(), nil
}
