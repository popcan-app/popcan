package sketch

import (
	"fmt"
	"slices"
	"strings"
)

const minShare = 16

// fit renders a shape in about max bytes: every field stays named, and the largest parts lose their insides first.
func (s *shape) fit(o opts, depth, max int) string {
	var b strings.Builder
	s.render(&b, o, depth)
	if b.Len() <= max || s.secret {
		return b.String()
	}
	out := ""
	switch {
	case s.arr != nil && s.arr.elem != nil:
		head := fmt.Sprintf("[%d×", s.arr.len)
		in := "…"
		if room := max - len(head) - 1; room >= minShare && depth < o.depth {
			in = s.arr.elem.fit(o, depth+1, room)
		}
		out = head + in + "]"
	case s.obj != nil:
		if out = "{…}"; max >= minShare && depth < o.depth {
			out = s.obj.fit(o, depth, max)
		}
	default:
		return Fit(b.String(), max)
	}
	if s.null {
		out += "|null"
	}
	return out
}

func (ob *object) fit(o opts, depth, max int) string {
	const sep, more = len(", "), len("…+999 keys")
	keys := ob.order[:min(len(ob.order), maxKeys)]
	room := max - len("{}")
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = fieldName(k)
		if ob.fields[k].seen < ob.n {
			names[i] += "?"
		}
		if room -= len(names[i]) + sep; room < more && i < len(ob.order)-1 {
			room += len(names[i]) + sep - more
			keys = keys[:i]
			break
		}
	}
	sizes := make([]int, len(keys))
	order := make([]int, len(keys))
	for i, k := range keys {
		var b strings.Builder
		ob.fields[k].render(&b, o, depth+1)
		sizes[i], order[i] = b.Len(), i
	}
	slices.SortStableFunc(order, func(a, b int) int { return sizes[a] - sizes[b] })
	parts := make([]string, len(keys))
	for n, i := range order {
		share := room/(len(order)-n) - len(": ")
		if share < 4 {
			parts[i] = names[i]
			continue
		}
		v := ob.fields[keys[i]].fit(o, depth+1, share)
		room -= len(v) + len(": ")
		parts[i] = names[i] + ": " + v
	}
	if left := len(ob.order) - len(keys); left > 0 {
		parts = append(parts, fmt.Sprintf("…+%d keys", left))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}
