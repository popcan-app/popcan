package compose

import (
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

var braced = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// Told is a file as an agent reads it: a value that the override replaced by one Popcan makes stands there as in the
// override. Without tips it says nothing about a first account either.
func Told(file, override []byte, tips bool) []byte {
	var doc, over yaml.Node
	if yaml.Unmarshal(file, &doc) != nil || yaml.Unmarshal(override, &over) != nil || len(doc.Content) != 1 {
		return file
	}
	changed := false
	if !tips {
		changed = drop(under(doc.Content[0], "x-casaos"), "tips")
	}
	if len(over.Content) == 1 {
		made := names(under(over.Content[0], "x-popcan", "secrets"))
		by := under(over.Content[0], "services")
		for _, service := range names(by) {
			is := under(doc.Content[0], "services", service, "environment")
			for _, part := range []string{"command", "entrypoint"} {
				if x, was := under(by, service, part), under(doc.Content[0], "services", service, part); x != nil && was != nil && holds(x, made) {
					*was, changed = *x, true
				}
			}
			for name, value := range environment(under(by, service, "environment")) {
				if uses(value, made) {
					changed = put(is, name, value) || changed
				}
			}
		}
	}
	if !changed {
		return file
	}
	b, err := yaml.Marshal(&doc)
	if err != nil {
		return file
	}
	return b
}

func uses(text string, made []string) bool {
	return slices.ContainsFunc(braced.FindAllStringSubmatch(text, -1), func(m []string) bool { return slices.Contains(made, m[1]) })
}

func holds(n *yaml.Node, made []string) bool {
	return uses(n.Value, made) || slices.ContainsFunc(n.Content, func(x *yaml.Node) bool { return uses(x.Value, made) })
}

func under(n *yaml.Node, path ...string) *yaml.Node {
	for _, name := range path {
		if n == nil || n.Kind != yaml.MappingNode {
			return nil
		}
		i := slices.Index(names(n), name)
		if i < 0 {
			return nil
		}
		n = n.Content[2*i+1]
	}
	return n
}

func names(n *yaml.Node) (out []string) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		out = append(out, n.Content[i].Value)
	}
	return out
}

func drop(n *yaml.Node, name string) bool {
	i := slices.Index(names(n), name)
	if i >= 0 {
		n.Content = slices.Delete(n.Content, 2*i, 2*i+2)
	}
	return i >= 0
}

// environment is a map or a list of NAME=value.
func environment(n *yaml.Node) map[string]string {
	out := map[string]string{}
	for i, name := range names(n) {
		out[name] = n.Content[2*i+1].Value
	}
	if n != nil && n.Kind == yaml.SequenceNode {
		for _, x := range n.Content {
			name, value, _ := strings.Cut(x.Value, "=")
			out[name] = value
		}
	}
	return out
}

func put(n *yaml.Node, name, value string) bool {
	text := yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
	if i := slices.Index(names(n), name); i >= 0 {
		*n.Content[2*i+1] = text
		return true
	}
	if n == nil || n.Kind != yaml.SequenceNode {
		return false
	}
	i := slices.IndexFunc(n.Content, func(x *yaml.Node) bool { return strings.HasPrefix(x.Value, name+"=") })
	if i >= 0 {
		text.Value = name + "=" + value
		*n.Content[i] = text
	}
	return i >= 0
}
