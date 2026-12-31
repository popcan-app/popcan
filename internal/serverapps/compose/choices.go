package compose

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// Defaults says for each part of a file whether it is on at first.
func Defaults(file []byte) map[string]bool {
	r := &reader{}
	n := r.parse(File, Visible(file)).get(popcanBlock).get("parts")
	if n.empty() {
		return nil
	}
	out := map[string]bool{}
	for _, f := range n.keys {
		out[f.name] = strings.EqualFold(f.node.get("default").plain(), "true")
	}
	return out
}

// Choices are the parts an override has a line for, and whether each is on.
func Choices(override []byte) map[string]bool {
	r := &reader{}
	n := r.parse(OverrideFile, override).get(popcanBlock).get("parts")
	if n.empty() {
		return nil
	}
	out := map[string]bool{}
	for _, f := range n.keys {
		if use := f.node.get("use"); use != nil {
			out[f.name] = strings.EqualFold(use.plain(), "true")
		}
	}
	return out
}

// SetChoices writes into an override which parts are on and which slots of storage go into a bucket. The rest of it stays.
// parts are all there are: a line for another one goes. With nil the lines stay. An override that is empty or JSON is JSON
// afterwards, so that the panel can go on writing it.
func SetChoices(override []byte, parts, storage map[string]bool) ([]byte, error) {
	if parts == nil && len(storage) == 0 {
		return override, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(override, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}, HeadComment: doc.HeadComment}
	}
	if parts != nil {
		lines, err := within(doc.Content[0], popcanBlock, "parts")
		if err != nil {
			return nil, err
		}
		for _, name := range keys(lines) {
			if _, stays := parts[name]; !stays {
				drop(lines, name)
			}
		}
		if err := setUses(lines, parts); err != nil {
			return nil, err
		}
		if len(parts) == 0 {
			drop(under(doc.Content[0], popcanBlock), "parts")
		}
	}
	if len(storage) > 0 {
		slots, err := within(doc.Content[0], popcanBlock, "storage")
		if err != nil {
			return nil, err
		}
		if err := setUses(slots, storage); err != nil {
			return nil, err
		}
	}
	var out bytes.Buffer
	if len(bytes.TrimSpace(override)) == 0 || json.Valid(override) {
		if err := asJSON(&out, doc.Content[0]); err != nil {
			return nil, err
		}
		var lines bytes.Buffer
		if err := json.Indent(&lines, out.Bytes(), "", "  "); err != nil {
			return nil, err
		}
		return append(lines.Bytes(), '\n'), nil
	}
	e := yaml.NewEncoder(&out)
	e.SetIndent(2)
	if err := e.Encode(&doc); err != nil {
		return nil, err
	}
	return out.Bytes(), e.Close()
}

func setUses(lines *yaml.Node, uses map[string]bool) error {
	for _, name := range slices.Sorted(maps.Keys(uses)) {
		line, err := within(lines, name)
		if err != nil {
			return err
		}
		value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(uses[name])}
		if i := slices.Index(keys(line), "use"); i >= 0 {
			line.Content[2*i+1] = value
			continue
		}
		line.Content = append(line.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "use"}, value)
	}
	return nil
}

// asJSON writes what was read from JSON in the order it had.
func asJSON(out *bytes.Buffer, n *yaml.Node) error {
	text := func(s string) error {
		e := json.NewEncoder(out)
		e.SetEscapeHTML(false)
		return e.Encode(s)
	}
	switch n.Kind {
	case yaml.MappingNode:
		out.WriteByte('{')
		for i := 0; i+1 < len(n.Content); i += 2 {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := text(n.Content[i].Value); err != nil {
				return err
			}
			out.WriteByte(':')
			if err := asJSON(out, n.Content[i+1]); err != nil {
				return err
			}
		}
		out.WriteByte('}')
	case yaml.SequenceNode:
		out.WriteByte('[')
		for i, item := range n.Content {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := asJSON(out, item); err != nil {
				return err
			}
		}
		out.WriteByte(']')
	case yaml.ScalarNode:
		if n.ShortTag() == "!!str" {
			return text(n.Value)
		}
		out.WriteString(n.Value)
	default:
		return spec.ErrPlan
	}
	return nil
}

// within goes down to a map and makes those that are missing.
func within(n *yaml.Node, path ...string) (*yaml.Node, error) {
	for _, key := range path {
		if n.Kind != yaml.MappingNode {
			return nil, spec.ErrPlan
		}
		var next *yaml.Node
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				next = n.Content[i+1]
			}
		}
		if next == nil {
			next = &yaml.Node{Kind: yaml.MappingNode}
			n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, next)
		}
		if next.Kind == yaml.ScalarNode && next.Tag == "!!null" {
			*next = yaml.Node{Kind: yaml.MappingNode}
		}
		n = next
	}
	if n.Kind != yaml.MappingNode {
		return nil, spec.ErrPlan
	}
	return n, nil
}
