package compose

import (
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// shape turns the list form of what is really a map into the map.
func (r *reader) shape(root *node) {
	services := root.get("services")
	if services == nil {
		return
	}
	for _, s := range services.keys {
		for _, f := range s.node.keys {
			switch f.name {
			case "environment", "labels":
				r.pairs(f.node)
			case "depends_on", "networks":
				r.names(f.node)
			case "tmpfs", "env_file":
				listed(f.node)
			case "extra_hosts":
				hostList(f.node)
			}
		}
	}
}

// unasked takes out the services that stand under a profile, as docker compose does unless somebody asks for them. The
// rest of what they say is not looked at, since nothing of it runs.
func (r *reader) unasked(base, over *node) {
	services := whole(base, over).get("services")
	if services == nil {
		return
	}
	left := map[string]bool{}
	for _, s := range services.keys {
		for _, f := range s.node.keys {
			if f.name != "profiles" || f.node.kind != list || len(f.node.items) == 0 {
				continue
			}
			var names []string
			for _, item := range f.node.items {
				if item.kind == scalar && item.tag == "!!str" {
					names = append(names, item.raw)
				}
			}
			if len(names) < len(f.node.items) {
				continue
			}
			r.say(spec.Dropped, f.at, spec.OnlyOnRequest, strings.Join(names, ", "))
			left[s.name] = true
		}
	}
	for _, root := range []*node{base, over} {
		if n := root.get("services"); n != nil {
			n.keys = slices.DeleteFunc(n.keys, func(k field) bool { return left[k.name] })
		}
	}
}

func listed(n *node) {
	if n.kind != scalar {
		return
	}
	item := *n
	item.op = ""
	n.kind, n.items = list, []*node{&item}
}

func hostList(n *node) {
	if n.kind != mapping || slices.ContainsFunc(n.keys, func(f field) bool { return f.node.kind != scalar || f.node.op != "" }) {
		return
	}
	for _, f := range n.keys {
		item := *f.node
		item.line, item.column = f.at.line, f.at.column
		item.text = append(spec.Plain(f.name+"="), item.text...)
		n.items = append(n.items, &item)
	}
	n.kind, n.keys = list, nil
}

func (r *reader) pairs(n *node) {
	if n.kind != list {
		return
	}
	at := map[string]int{}
	var keys []field
	for _, item := range n.items {
		if item.failed {
			continue
		}
		if item.kind != scalar || len(item.text) == 0 || item.text[0].Text == "" {
			r.refuse(item, spec.WrongForm, "")
			continue
		}
		key, value, assigned := strings.Cut(item.text[0].Text, "=")
		v := *item
		v.tag = "!!str"
		switch {
		case assigned:
			v.raw, v.text = value, append(spec.Plain(value), item.text[1:]...)
		case len(item.text) > 1:
			r.refuse(item, notHere(item.text), "")
			continue
		default:
			v.kind, v.text = none, nil
		}
		if i, twice := at[key]; twice {
			r.say(spec.Dropped, keys[i].at, spec.Repeated, key)
			keys[i] = field{key, item, &v}
			continue
		}
		at[key] = len(keys)
		keys = append(keys, field{key, item, &v})
	}
	n.kind, n.items, n.keys = mapping, nil, keys
}

func (r *reader) names(n *node) {
	if n.kind != list {
		return
	}
	seen := map[string]bool{}
	var keys []field
	for _, item := range n.items {
		key, ok := r.word(item)
		if !ok {
			continue
		}
		if seen[key] {
			r.say(spec.Dropped, item, spec.Repeated, key)
			continue
		}
		seen[key] = true
		keys = append(keys, field{key, item, &node{file: item.file, line: item.line, column: item.column, answered: item.answered}})
	}
	n.kind, n.items, n.keys = mapping, nil, keys
}

func whole(base, over *node) *node {
	switch {
	case over.kind != mapping:
		return settle(base)
	case base.kind == none:
		return settle(over)
	}
	return join(base, over, nil)
}

func join(base, over *node, path []string) *node {
	switch {
	case over.op != "":
		return settle(over)
	case over.kind == none && base.kind != none:
		if len(path) == 4 && path[2] == "environment" {
			return over
		}
		return base
	case base.kind == mapping && over.kind == mapping:
		return joinMaps(base, over, path)
	case base.kind == list && over.kind == list && !replaced(path):
		return joinLists(base, over, path)
	}
	return settle(over)
}

func replaced(path []string) bool {
	if len(path) < 3 || path[0] != "services" {
		return false
	}
	switch strings.Join(path[2:], ".") {
	case "command", "entrypoint", "healthcheck.test":
		return true
	}
	return false
}

func joinMaps(base, over *node, path []string) *node {
	out := *base
	out.keys = slices.Clone(base.keys)
	at, gone := map[string]int{}, map[string]bool{}
	for i, f := range base.keys {
		at[f.name] = i
	}
	for _, f := range over.keys {
		i, had := at[f.name]
		switch {
		case f.node.op == "!reset":
			gone[f.name] = true
		case !had:
			out.keys = append(out.keys, field{f.name, f.at, settle(f.node)})
		default:
			out.keys[i] = field{f.name, f.at, join(out.keys[i].node, f.node, append(slices.Clone(path), f.name))}
		}
	}
	out.keys = slices.DeleteFunc(out.keys, func(f field) bool { return gone[f.name] })
	return &out
}

// settle takes away what an override wanted to reset where there is nothing to reset.
func settle(n *node) *node {
	out := *n
	out.keys, out.items = nil, nil
	for _, f := range n.keys {
		if f.node.op != "!reset" {
			out.keys = append(out.keys, field{f.name, f.at, settle(f.node)})
		}
	}
	for _, item := range n.items {
		if item.op != "!reset" {
			out.items = append(out.items, settle(item))
		}
	}
	return &out
}

func joinLists(base, over *node, path []string) *node {
	key := func(*node) string { return "" }
	if len(path) == 3 && path[0] == "services" {
		switch path[2] {
		case "volumes":
			key = volumeKey
		case "ports":
			key = portKey
		}
	}
	out := *base
	out.items = nil
	replaced := map[string]bool{}
	for _, item := range over.items {
		if k := key(item); k != "" {
			replaced[k] = true
		}
	}
	for _, item := range base.items {
		if k := key(item); k == "" || !replaced[k] {
			out.items = append(out.items, item)
		}
	}
	for _, item := range over.items {
		if item.op != "!reset" {
			out.items = append(out.items, settle(item))
		}
	}
	return &out
}

func volumeKey(n *node) string {
	if n.kind == mapping {
		n = n.get("target")
		if n == nil {
			return ""
		}
		s, _ := n.text.Plain()
		return trimmed(s)
	}
	s, _ := n.text.Plain()
	parts := strings.Split(s, ":")
	if len(parts) > 1 {
		return trimmed(parts[1])
	}
	return trimmed(s)
}

func portKey(n *node) string {
	text := func(n *node) string {
		if n == nil {
			return ""
		}
		s, _ := n.text.Plain()
		return s
	}
	port, protocol := "", ""
	if n.kind == mapping {
		port, protocol = text(n.get("target")), text(n.get("protocol"))
	} else {
		port, protocol, _ = strings.Cut(text(n), "/")
		port = port[strings.LastIndex(port, ":")+1:]
	}
	if port == "" {
		return ""
	}
	if protocol == "" {
		protocol = "tcp"
	}
	return port + "/" + strings.ToLower(protocol)
}
