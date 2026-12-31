package packfile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxDepth    = 12
	maxProblems = 50
	maxShown    = 80
	maxUnseen   = 5
)

var (
	yamlLine = regexp.MustCompile(`line (\d+)`)
	digits   = regexp.MustCompile(`^(0|[1-9][0-9]{0,15})$`)
)

// reading is one strict reading of a YAML file. lines has the line of every field by its path, such as authors[0].github.
type reading struct {
	file     string
	rules    map[string]rule
	lines    map[string]int
	problems []Problem
}

func (r *reading) refuse(line int, code, format string, args ...any) {
	if len(r.problems) < maxProblems {
		r.problems = append(r.problems, Problem{File: r.file, Line: line, Code: code, Text: fmt.Sprintf(format, args...)})
	}
}

// line is where a field stands, or the nearest part around it.
func (r *reading) line(path string) int {
	for path != "" {
		if n, ok := r.lines[path]; ok {
			return n
		}
		path = path[:max(strings.LastIndexAny(path, ".["), 0)]
	}
	return max(r.lines[""], 1)
}

// tree is the one document of a text without anything a person would not expect in it: no anchors, tags or repeated keys.
func (r *reading) tree(text []byte, limit int) (root *yaml.Node) {
	defer func() {
		if recover() != nil {
			r.refuse(1, "not-yaml", "This is not YAML that Popcan can read. Compare it with the example in the guide.")
			root = nil
		}
	}()
	if len(text) > limit {
		r.refuse(0, "file-too-big", "The file has %d bytes. At most %d are read, so make the texts shorter.", len(text), limit)
		return nil
	}
	if ps := plainText(r.file, text); len(ps) > 0 {
		r.problems = append(r.problems, ps...)
		return nil
	}
	var doc, more yaml.Node
	d := yaml.NewDecoder(bytes.NewReader(text))
	if err := d.Decode(&doc); errors.Is(err, io.EOF) || err == nil && len(doc.Content) != 1 {
		r.refuse(1, "empty-file", "The file is empty.")
		return nil
	} else if err != nil {
		r.refuse(lineOf(err), "not-yaml", "This is not YAML. Look for a missing quote, a tab or a wrong indent near this line.")
		return nil
	}
	if err := d.Decode(&more); err == nil {
		r.refuse(more.Line, "second-document", "The file holds a second document. Remove everything from the line --- on.")
		return nil
	} else if !errors.Is(err, io.EOF) {
		r.refuse(lineOf(err), "not-yaml", "This is not YAML. Look for a missing quote, a tab or a wrong indent near this line.")
		return nil
	}
	if !r.plain(doc.Content[0], 0) {
		return nil
	}
	return doc.Content[0]
}

func lineOf(err error) int {
	if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 1
}

func (r *reading) plain(n *yaml.Node, depth int) bool {
	switch {
	case depth > maxDepth:
		r.refuse(n.Line, "too-deep", "This is nested too deep.")
		return false
	case n.Kind == yaml.AliasNode || n.Anchor != "":
		r.refuse(n.Line, "anchor", "Anchors (&) and aliases (*) are not read. Write the value out, or put it in quotes when it is a text.")
		return false
	case n.Style&yaml.TaggedStyle != 0:
		r.refuse(n.Line, "tag", "Tags such as !!str are not read. Write the value alone.")
		return false
	}
	ok := true
	names := map[string]bool{}
	for i, c := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 {
			if c.Kind != yaml.ScalarNode || c.Tag == "!!merge" {
				r.refuse(c.Line, "bad-key", "The name of a field must be one word.")
				return false
			}
			if names[c.Value] {
				r.refuse(c.Line, "key-twice", "%s stands here twice. Keep one.", shown(c.Value))
				ok = false
			}
			names[c.Value] = true
		}
		ok = r.plain(c, depth+1) && ok
	}
	return ok
}

func at(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// take puts a node into a value of ours. What breaks a rule is refused and stays empty.
func (r *reading) take(n *yaml.Node, to reflect.Value, path, form string) {
	r.lines[path] = n.Line
	is := r.rules[form]
	name := path
	if name == "" {
		name = "The file"
	}
	wrong := func(want string) { r.refuse(n.Line, "wrong-form", "%s must be %s.", name, want) }
	switch to.Kind() {
	case reflect.Pointer:
		v := reflect.New(to.Type().Elem())
		r.take(n, v.Elem(), path, form)
		to.Set(v)
	case reflect.Struct:
		if n.Kind != yaml.MappingNode {
			wrong("a group of fields, each on a line of its own as name: value")
			return
		}
		r.fields(n, to, path, form)
	case reflect.Slice:
		if n.Kind != yaml.SequenceNode {
			wrong("a list, each entry on a line of its own with a dash before it, or [one, two]")
			return
		}
		if len(n.Content) > is.max {
			r.refuse(n.Line, "too-many", "%s has %d entries, at most %d are read.", name, len(n.Content), is.max)
			return
		}
		if len(n.Content) == 0 && is.need {
			r.refuse(n.Line, "missing", "%s needs at least one entry: %s", name, is.about)
			return
		}
		if len(n.Content) == 0 {
			return
		}
		list := reflect.MakeSlice(to.Type(), len(n.Content), len(n.Content))
		for i, c := range n.Content {
			r.take(c, list.Index(i), path+"["+strconv.Itoa(i)+"]", form+"[]")
		}
		to.Set(list)
	case reflect.Map:
		if n.Kind != yaml.MappingNode {
			wrong("a group of fields, each on a line of its own as name: value")
			return
		}
		if len(n.Content)/2 > is.max {
			r.refuse(n.Line, "too-many", "%s has %d entries, at most %d are read.", name, len(n.Content)/2, is.max)
			return
		}
		if len(n.Content) == 0 && is.need {
			r.refuse(n.Line, "missing", "%s needs at least one entry: %s", name, is.about)
			return
		}
		if len(n.Content) == 0 {
			return
		}
		group := reflect.MakeMap(to.Type())
		for i := 0; i < len(n.Content); i += 2 {
			key, text := n.Content[i], reflect.New(to.Type().Elem()).Elem()
			if !is.keys.MatchString(key.Value) || utf8.RuneCountInString(key.Value) > maxKey || unseen(key.Value) {
				r.refuse(key.Line, "unknown-field", "%s does not belong in %s. %s", shown(key.Value), name, is.say)
				continue
			}
			r.take(n.Content[i+1], text, at(path, key.Value), form+".*")
			group.SetMapIndex(reflect.ValueOf(key.Value), text)
		}
		to.Set(group)
	case reflect.String:
		if n.Kind != yaml.ScalarNode || n.Tag == "!!null" {
			wrong("a text")
			return
		}
		if n.Tag != "!!str" && n.Tag != "!!timestamp" {
			r.refuse(n.Line, "wrong-form", "%s is a text, so put it in quotes: %q.", name, clip(n.Value))
			return
		}
		if r.text(n, name, is) {
			to.SetString(n.Value)
		}
	case reflect.Int, reflect.Int64:
		if n.Kind != yaml.ScalarNode || n.Tag != "!!int" || !digits.MatchString(n.Value) {
			wrong("a whole number, written with digits alone")
			return
		}
		v, _ := strconv.ParseInt(n.Value, 10, 64)
		if v < 1 && !is.zero {
			r.refuse(n.Line, "too-small", "%s must be 1 or more.", name)
			return
		}
		if is.most > 0 && v > is.most {
			r.refuse(n.Line, "too-large", "%s must be %d or less.", name, is.most)
			return
		}
		to.SetInt(v)
	case reflect.Bool:
		if n.Kind != yaml.ScalarNode || n.Value != "true" && n.Value != "false" || n.Tag != "!!bool" {
			wrong("true or false")
			return
		}
		to.SetBool(n.Value == "true")
	}
}

func (r *reading) fields(n *yaml.Node, to reflect.Value, path, form string) {
	known := map[string]int{}
	var names []string
	for i := range to.NumField() {
		if name, _, _ := strings.Cut(to.Type().Field(i).Tag.Get("yaml"), ","); name != "-" {
			known[name] = i
			names = append(names, name)
		}
	}
	there := map[string]bool{}
	for i := 0; i < len(n.Content); i += 2 {
		key := n.Content[i]
		field, ok := known[key.Value]
		if !ok {
			where := "pack.yaml"
			if path != "" {
				where = path
			}
			r.refuse(key.Line, "unknown-field", "%s is not a field of %s. It has %s.", shown(key.Value), where, strings.Join(names, ", "))
			continue
		}
		there[key.Value] = true
		r.take(n.Content[i+1], to.Field(field), at(path, key.Value), at(form, key.Value))
	}
	for _, name := range names {
		if is := r.rules[at(form, name)]; is.need && !there[name] {
			r.refuse(n.Line, "missing", "%s is missing: %s", at(path, name), is.about)
		}
	}
}

func (r *reading) text(n *yaml.Node, name string, is rule) bool {
	switch size := utf8.RuneCountInString(n.Value); {
	case n.Value == "" && !is.need && is.form == nil:
		return true
	case strings.TrimSpace(n.Value) == "":
		r.refuse(n.Line, "missing", "%s is empty: %s", name, is.about)
	case is.max > 0 && size > is.max:
		r.refuse(n.Line, "too-long", "%s has %d characters, at most %d fit. Make it shorter.", name, size, is.max)
	case n.Value != strings.TrimSpace(n.Value):
		r.refuse(n.Line, "spaces", "%s begins or ends with a space. Remove it.", name)
	case unseen(n.Value):
		r.refuse(n.Line, "one-line", "%s must be one line of plain text that everybody can see.", name)
	case is.form != nil && !is.form.MatchString(n.Value), is.link && !link(n.Value), len(is.oneOf) > 0 && !slices.Contains(is.oneOf, n.Value):
		r.refuse(n.Line, "bad-value", "%s cannot be %s. %s", name, shown(n.Value), is.say)
	default:
		return true
	}
	return false
}

// empty are letters by their class that show nothing.
const empty = "\u115f\u1160\u2800\u3164\uffa0"

// unseen says whether a text has a sign nobody can see. An escape brings it past plainText, which reads the file as it is.
func unseen(s string) bool {
	var prev rune
	for i, c := range s {
		next, _ := utf8.DecodeRuneInString(s[i+len(string(c)):])
		joins := c == '\u200c' || c == '\u200d' || unicode.Is(unicode.Variation_Selector, c)
		if !unicode.IsPrint(c) && !joins || strings.ContainsRune(empty, c) || textcap.Hidden(prev, c, next) {
			return true
		}
		prev = c
	}
	return false
}

func clip(s string) string {
	if utf8.RuneCountInString(s) <= maxShown {
		return s
	}
	return string([]rune(s)[:maxShown]) + "..."
}

// shown is a word of a stranger inside a sentence of ours.
func shown(s string) string { return strconv.QuoteToASCII(clip(strings.ToValidUTF8(s, "?"))) }

// plainText refuses what somebody who reads the file would not see.
func plainText(file string, text []byte) []Problem {
	if !utf8.Valid(text) || bytes.IndexByte(text, 0) >= 0 {
		return []Problem{{File: file, Code: "not-text", Text: "This is not a text file in UTF-8. Remove it, or save it as UTF-8."}}
	}
	var out []Problem
	line := 1
	var prev rune
	for i, c := range string(text) {
		next, _ := utf8.DecodeRune(text[i+utf8.RuneLen(c):])
		switch {
		case textcap.Hidden(prev, c, next):
			out = append(out, Problem{File: file, Line: line, Code: "hidden-character", Text: fmt.Sprintf("U+%04X stands in this line and nobody can see it. Delete it, or write it as an escape in code.", c)})
		case unicode.IsControl(c) && c != '\n' && c != '\t' && (c != '\r' || next != '\n'):
			out = append(out, Problem{File: file, Line: line, Code: "hidden-character", Text: fmt.Sprintf("The control character U+%04X stands in this line. Delete it, or write it as an escape in code.", c)})
		}
		if c == '\n' {
			line++
		}
		if len(out) == maxUnseen {
			break
		}
		prev = c
	}
	return out
}
