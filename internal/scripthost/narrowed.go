package scripthost

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strconv"
)

const maxNarrowed = 8

// Narrowed says what next no longer takes of the values s takes, in words with the names of the properties. Properties
// that are new and optional narrow nothing. When it cannot tell, it says that the place changed.
func (s *Schema) Narrowed(next *Schema, at string) []string {
	out := s.narrowed(next, at, 0)
	if len(out) > maxNarrowed {
		out = out[:maxNarrowed]
	}
	return out
}

func place(at string) string {
	if at == "" {
		return "the input"
	}
	return at
}

func (s *Schema) narrowed(next *Schema, at string, deep int) []string {
	if next == nil || deep > maxSchemaDepth {
		return []string{place(at) + " changes"}
	}
	if s == nil {
		s = &Schema{}
	}
	if len(next.AnyOf) > 0 || len(s.AnyOf) > 0 {
		return s.narrowedAny(next, at, deep)
	}
	var out []string
	if to := typeNames(next.Type); len(to) > 0 {
		from := typeNames(s.Type)
		if len(from) == 0 || slices.ContainsFunc(from, func(t string) bool {
			return !slices.Contains(to, t) && (t != "integer" || !slices.Contains(to, "number"))
		}) {
			return []string{place(at) + " takes another type"}
		}
	}
	if set := next.values(); set != nil {
		had := s.values()
		if had == nil || slices.ContainsFunc(had, func(v any) bool {
			return !slices.ContainsFunc(set, func(w any) bool { return reflect.DeepEqual(v, w) })
		}) {
			out = append(out, place(at)+" takes fewer values")
		}
	}
	if lower(s.MinLength, next.MinLength) || upper(s.MaxLength, next.MaxLength) || lower(s.Minimum, next.Minimum) || upper(s.Maximum, next.Maximum) || upper(s.MaxItems, next.MaxItems) {
		out = append(out, place(at)+" has tighter limits")
	}
	inner := func(name string) string {
		if at == "" {
			return name
		}
		return at + "." + name
	}
	for _, name := range slices.Sorted(maps.Keys(s.Properties)) {
		if p, ok := next.Properties[name]; ok {
			out = append(out, s.Properties[name].narrowed(p, inner(name), deep+1)...)
		} else {
			out = append(out, inner(name)+" is gone")
		}
	}
	for _, name := range next.Required {
		if !slices.Contains(s.Required, name) {
			out = append(out, inner(name)+" is required now")
		}
	}
	if !sameRest(s.AdditionalProperties, next.AdditionalProperties) {
		out = append(out, "the other properties of "+place(at)+" change")
	}
	if next.Items != nil {
		out = append(out, s.Items.narrowed(next.Items, at+"[]", deep+1)...)
	}
	return out
}

func (s *Schema) narrowedAny(next *Schema, at string, deep int) []string {
	alternatives := func(x *Schema) []*Schema {
		if len(x.AnyOf) > 0 {
			return x.AnyOf
		}
		return []*Schema{x}
	}
	beside := Schema{Type: next.Type, Properties: next.Properties, Required: next.Required, AdditionalProperties: next.AdditionalProperties, Items: next.Items, Enum: next.Enum, Const: next.Const, MinLength: next.MinLength, MaxLength: next.MaxLength, Minimum: next.Minimum, Maximum: next.Maximum, MaxItems: next.MaxItems}
	if len(next.AnyOf) > 0 && !reflect.DeepEqual(beside, Schema{}) && !reflect.DeepEqual(s, next) {
		return []string{place(at) + " changes"}
	}
	to := alternatives(next)
	for _, a := range alternatives(s) {
		if !slices.ContainsFunc(to, func(b *Schema) bool { return len(a.narrowed(b, at, deep+1)) == 0 }) {
			return []string{place(at) + " takes less than before"}
		}
	}
	return nil
}

func (s *Schema) values() []any {
	if s.Const != nil {
		return []any{s.Const}
	}
	return s.Enum
}

func lower[T int | float64](was, is *T) bool { return is != nil && (was == nil || *is > *was) }

func upper[T int | float64](was, is *T) bool { return is != nil && (was == nil || *is < *was) }

func sameRest(a, b json.RawMessage) bool {
	if open, err := strconv.ParseBool(string(b)); len(b) == 0 || err == nil && open {
		return true
	}
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}
