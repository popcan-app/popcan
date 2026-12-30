package takes

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
)

func decode(raw json.RawMessage) (any, bool) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, true
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil, false
	}
	_, err := d.Token()
	return v, err == io.EOF //nolint:errorlint // the decoder answers the sentinel itself
}

// SameShape says whether two return values have the same fields, lengths and states, and are empty in the same places.
func SameShape(real, cleaned json.RawMessage) bool {
	a, ok := decode(real)
	b, fine := decode(cleaned)
	return ok && fine && sameShape(a, b)
}

func sameShape(a, b any) bool {
	switch a := a.(type) {
	case map[string]any:
		m, ok := b.(map[string]any)
		if !ok || len(a) != len(m) {
			return false
		}
		for k, v := range a {
			if w, ok := m[k]; !ok || !sameShape(v, w) {
				return false
			}
		}
		return true
	case []any:
		l, ok := b.([]any)
		if !ok || len(a) != len(l) {
			return false
		}
		for i := range a {
			if !sameShape(a[i], l[i]) {
				return false
			}
		}
		return true
	case string:
		s, ok := b.(string)
		return ok && (strings.TrimSpace(a) == "") == (strings.TrimSpace(s) == "")
	case json.Number:
		n, ok := b.(json.Number)
		return ok && zero(a) == zero(n)
	}
	return a == b
}

func zero(n json.Number) bool {
	f, err := n.Float64()
	return err == nil && f == 0
}

func sameValue(a, b json.RawMessage) bool {
	if bytes.Equal(a, b) {
		return true
	}
	var x, y any
	if len(a) > 0 && json.Unmarshal(a, &x) != nil || len(b) > 0 && json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func sortedKeys(a, b map[string]any) []string {
	all := maps.Clone(a)
	maps.Copy(all, b)
	return slices.Sorted(maps.Keys(all))
}
