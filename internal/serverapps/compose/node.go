package compose

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"strconv"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

type kind int

const (
	none kind = iota
	scalar
	mapping
	list
)

type node struct {
	kind   kind
	raw    string
	tag    string
	text   spec.Text
	keys   []field
	items  []*node
	op     string
	file   string
	path   string
	owner  string
	line   int
	column int
	failed bool
	// asked and answered say that a value the owner still has to give, or gave, stands here or below.
	asked    bool
	answered bool
}

type field struct {
	name string
	at   *node
	node *node
}

func (n *node) get(name string) *node {
	if n == nil {
		return nil
	}
	for _, f := range n.keys {
		if f.name == name {
			return f.node
		}
	}
	return nil
}

func (n *node) empty() bool {
	return n == nil || n.kind == none || n.kind != scalar && len(n.keys) == 0 && len(n.items) == 0
}

type tree struct {
	r      *reader
	file   string
	nodes  int
	bytes  int
	tooBig bool
}

var yamlLine = regexp.MustCompile(`line (\d+)`)

func (r *reader) parse(file string, data []byte) (root *node) {
	at := &node{file: file, line: 1, column: 1}
	defer func() {
		if recover() != nil {
			r.refuse(at, spec.NotYAML, "")
			root = nil
		}
	}()
	if len(data) > MaxFile {
		r.refuse(at, spec.FileTooLarge, strconv.Itoa(MaxFile))
		return nil
	}
	var doc, more yaml.Node
	d := yaml.NewDecoder(bytes.NewReader(data))
	if err := d.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return at
		}
		r.refuse(where(at, err), spec.NotYAML, "")
		return nil
	}
	if err := d.Decode(&more); err == nil {
		r.refuse(&node{file: file, line: more.Line, column: more.Column}, spec.SecondDocument, "")
		return nil
	} else if !errors.Is(err, io.EOF) {
		r.refuse(where(at, err), spec.NotYAML, "")
		return nil
	}
	if len(doc.Content) != 1 {
		return at
	}
	t := &tree{r: r, file: file}
	root = t.take(doc.Content[0], 0)
	if t.tooBig {
		return nil
	}
	if root.kind != mapping && root.kind != none {
		r.refuse(root, spec.WrongForm, "")
		return nil
	}
	return root
}

func where(at *node, err error) *node {
	n := *at
	if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
		if line, err := strconv.Atoi(m[1]); err == nil && line > 0 {
			n.line = line
		}
	}
	return &n
}

func (t *tree) stop(at *node, code spec.Code, limit int) {
	if !t.tooBig {
		t.tooBig = true
		t.r.refuse(at, code, strconv.Itoa(limit))
	}
}

func (t *tree) count(at *node, nodes, bytes int) bool {
	t.nodes += nodes
	t.bytes += bytes
	switch {
	case t.nodes > MaxNodes:
		t.stop(at, spec.TooMuch, MaxNodes)
	case t.bytes > MaxText:
		t.stop(at, spec.TooMuch, MaxText)
	}
	return !t.tooBig
}

func (t *tree) take(y *yaml.Node, depth int) *node {
	n := &node{file: t.file, line: y.Line, column: y.Column}
	if depth > MaxDepth {
		t.stop(n, spec.TooDeep, MaxDepth)
	}
	if !t.count(n, 1, len(y.Value)) {
		return n
	}
	if y.Kind == yaml.AliasNode {
		if y.Alias == nil {
			return n
		}
		return t.take(y.Alias, depth+1)
	}
	switch tag := y.ShortTag(); {
	case (tag == "!reset" || tag == "!override") && t.file == OverrideFile:
		n.op = tag
		if n.op == "!reset" {
			return n
		}
	case y.Style&yaml.TaggedStyle != 0 && !plainTag(tag):
		t.r.refuse(n, spec.UnknownTag, tag)
		n.failed = true
		return n
	}
	switch y.Kind {
	case yaml.ScalarNode:
		n.kind, n.raw, n.tag = scalar, y.Value, y.ShortTag()
		if n.op != "" {
			bare := *y
			bare.Tag, bare.Style = "", y.Style&^yaml.TaggedStyle
			n.tag = bare.ShortTag()
		}
		if n.tag == "!!null" {
			n.kind = none
		}
	case yaml.SequenceNode:
		n.kind = list
		for _, item := range y.Content {
			n.items = append(n.items, t.take(item, depth+1))
		}
	case yaml.MappingNode:
		n.kind = mapping
		t.mapping(n, y, depth)
	}
	return n
}

func plainTag(tag string) bool {
	switch tag {
	case "!!str", "!!int", "!!float", "!!bool", "!!null", "!!map", "!!seq":
		return true
	}
	return false
}

func (t *tree) mapping(n *node, y *yaml.Node, depth int) {
	seen := map[string]bool{}
	var merged []*node
	for i := 0; i+1 < len(y.Content) && !t.tooBig; i += 2 {
		k, v := y.Content[i], y.Content[i+1]
		at := &node{file: t.file, line: k.Line, column: k.Column}
		if k.Kind == yaml.AliasNode && k.Alias != nil {
			k = k.Alias
		}
		if k.Kind != yaml.ScalarNode {
			t.count(at, 1, 0)
			t.r.refuse(at, spec.WrongForm, "")
			continue
		}
		if !t.count(at, 0, len(k.Value)) {
			return
		}
		if len(k.Value) > MaxKey {
			t.count(at, 1, 0)
			t.r.refuse(at, spec.AboveLimit, strconv.Itoa(MaxKey))
			continue
		}
		value := t.take(v, depth+1)
		if k.ShortTag() == "!!merge" {
			merged = append(merged, t.sources(value)...)
			continue
		}
		if seen[k.Value] {
			t.r.refuse(at, spec.KeyTwice, k.Value)
			continue
		}
		seen[k.Value] = true
		n.keys = append(n.keys, field{k.Value, at, value})
	}
	for _, m := range merged {
		for _, f := range m.keys {
			if !seen[f.name] {
				seen[f.name] = true
				n.keys = append(n.keys, f)
			}
		}
	}
}

func (t *tree) sources(n *node) []*node {
	switch n.kind {
	case mapping:
		return []*node{n}
	case list:
		for _, item := range n.items {
			if item.kind != mapping {
				t.r.refuse(item, spec.WrongForm, "<<")
				return nil
			}
		}
		return n.items
	}
	if !t.tooBig && !n.failed {
		t.r.refuse(n, spec.WrongForm, "<<")
	}
	return nil
}

func name(n *node, path string) { place(n, path, "") }

func place(n *node, path, owner string) {
	if len(path) > maxPath {
		path = path[:maxPath]
	}
	n.path, n.owner = path, owner
	for _, f := range n.keys {
		p, o := f.name, owner
		if path != "" {
			p = path + "." + p
		}
		if path == "services" {
			o = f.name
		}
		f.at.path, f.at.owner = p, o
		place(f.node, p, o)
	}
	for i, item := range n.items {
		place(item, path+"["+strconv.Itoa(i)+"]", owner)
	}
}

func mark(n *node) (asked, answered bool) {
	take := func(c *node) {
		a, b := mark(c)
		n.asked, n.answered = n.asked || a, n.answered || b
	}
	for _, f := range n.keys {
		take(f.node)
	}
	for _, item := range n.items {
		take(item)
	}
	return n.asked, n.answered
}
