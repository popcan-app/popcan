package toolbox

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
)

const (
	maxFixtureKinds = 10
	maxFixtureKeys  = 1000
	maxCutsNamed    = 6
)

// fixtureTrim cuts a value: lists to items and one of each of the first kinds, strings to text bytes, objects to keys.
type fixtureTrim struct {
	items, kinds, text, keys int

	ranks map[*any]ranked
	lists map[string]listCut
	strs  int
}

// listCut is a list that was cut; lost says how many shapes it had when not all of them are left.
type listCut struct{ from, to, lost int }

type ranked struct {
	order []int
	kinds int
}

// rank orders the items of a list: the first of every shape, then the others.
func (t *fixtureTrim) rank(x []any) ranked {
	if r, ok := t.ranks[&x[0]]; ok {
		return r
	}
	seen := map[string]bool{}
	var first, rest []int
	for i, e := range x {
		if s := sketch.OfValue(e, sketch.Options{Max: 64}).Shape; !seen[s] {
			seen[s] = true
			first = append(first, i)
		} else {
			rest = append(rest, i)
		}
	}
	r := ranked{append(first, rest...), len(first)}
	t.ranks[&x[0]] = r
	return r
}

func (t *fixtureTrim) value(v any, path string, depth int) any {
	if depth > 64 {
		return nil
	}
	switch x := v.(type) {
	case map[string]any:
		keys := slices.Sorted(maps.Keys(x))
		if len(keys) > t.keys {
			t.cut(path+" (fields)", listCut{from: len(keys), to: t.keys})
			keys = keys[:t.keys]
		}
		out := make(map[string]any, len(keys))
		for _, k := range keys {
			out[k] = t.value(x[k], path+"."+k, depth+1)
		}
		return out
	case []any:
		keep := make([]int, len(x))
		for i := range keep {
			keep[i] = i
		}
		lost := 0
		if len(x) > t.items {
			r := t.rank(x)
			keep = slices.Clone(r.order[:min(len(x), max(t.items, min(r.kinds, t.kinds)))])
			if r.kinds > len(keep) {
				lost = r.kinds
			}
			slices.Sort(keep)
		}
		if len(keep) < len(x) {
			t.cut(path, listCut{len(x), len(keep), lost})
		}
		out := make([]any, 0, len(keep))
		for _, i := range keep {
			out = append(out, t.value(x[i], path+"[]", depth+1))
		}
		return out
	case string:
		if len(x) > t.text {
			n := t.text
			for n > 0 && !utf8.RuneStart(x[n]) {
				n--
			}
			t.strs++
			return x[:n] + "…"
		}
	}
	return v
}

func (t *fixtureTrim) cut(path string, c listCut) {
	was, ok := t.lists[path]
	if lost := max(was.lost, c.lost); !ok || c.from > was.from {
		was = c
		was.lost = lost
	} else {
		was.lost = lost
	}
	t.lists[path] = was
}

func (t *fixtureTrim) String() string {
	var parts []string
	for _, p := range slices.Sorted(maps.Keys(t.lists)) {
		if len(parts) == maxCutsNamed {
			parts = append(parts, fmt.Sprintf("%d more lists", len(t.lists)-maxCutsNamed))
			break
		}
		c := t.lists[p]
		s := fmt.Sprintf("%s %d to %d", textcap.Line(p, 120), c.from, c.to)
		if c.lost > 0 {
			s += fmt.Sprintf(" (it has %d shapes, not all are left)", c.lost)
		}
		parts = append(parts, s)
	}
	if t.strs > 0 {
		parts = append(parts, fmt.Sprintf("%d texts to %d bytes", t.strs, t.text))
	}
	return strings.Join(parts, ", ")
}

// fitFixture cuts v to items per list, and further until it takes at most max bytes: fewer items first, then shorter
// texts, then only one shape of each list, then fewer fields.
func fitFixture(v any, items, max int) (cut any, content, what string, ok bool) {
	if items <= 0 {
		items = 3
	}
	t := fixtureTrim{items: items, kinds: maxFixtureKinds, text: maxFixtureString, keys: maxFixtureKeys, ranks: map[*any]ranked{}}
	for {
		t.lists, t.strs = map[string]listCut{}, 0
		out := t.value(v, "$", 0)
		b, err := json.MarshalIndent(out, "", "  ")
		switch {
		case err != nil:
			return nil, "", "", false
		case len(b) < max:
			return out, string(b) + "\n", t.String(), true
		case t.items > 1:
			t.items -= (t.items + 3) / 4
		case t.text > 100:
			t.text /= 4
		case t.kinds > 1:
			t.kinds -= (t.kinds + 3) / 4
		case t.keys > 10:
			t.keys /= 2
		default:
			return nil, "", "", false
		}
	}
}
