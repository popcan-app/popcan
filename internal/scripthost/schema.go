package scripthost

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrInvalid = errors.New("scripthost: value does not match schema")

const (
	maxSchemaBytes = 64 << 10
	maxSchemaDepth = 32
)

type Schema struct {
	Type                 any                `json:"type,omitempty"`
	Properties           map[string]*Schema `json:"properties,omitempty"`
	Required             []string           `json:"required,omitempty"`
	AdditionalProperties json.RawMessage    `json:"additionalProperties,omitempty"`
	Items                *Schema            `json:"items,omitempty"`
	Enum                 []any              `json:"enum,omitempty"`
	Const                any                `json:"const,omitempty"`
	AnyOf                []*Schema          `json:"anyOf,omitempty"`
	MinLength            *int               `json:"minLength,omitempty"`
	MaxLength            *int               `json:"maxLength,omitempty"`
	Minimum              *float64           `json:"minimum,omitempty"`
	Maximum              *float64           `json:"maximum,omitempty"`
	MaxItems             *int               `json:"maxItems,omitempty"`
	Description          string             `json:"description,omitempty"`
	// Format only says how to ask the owner for the value: date, address or size.
	Format string `json:"format,omitempty"`
}

func ParseSchema(raw []byte) (*Schema, error) {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return &Schema{}, nil
	}
	if len(raw) > maxSchemaBytes {
		return nil, fmt.Errorf("%w: schema too large", ErrTooLarge)
	}
	if depth(raw) > maxSchemaDepth*3 {
		return nil, fmt.Errorf("%w: schema too deep", ErrTooLarge)
	}
	var s Schema
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("%w: schema", ErrInvalid)
	}
	return &s, nil
}

func depth(b []byte) int {
	d, best := 0, 0
	inStr, esc := false, false
	for _, c := range b {
		switch {
		case esc:
			esc = false
		case inStr && c == '\\':
			esc = true
		case c == '"':
			inStr = !inStr
		case inStr:
		case c == '{' || c == '[':
			d++
			best = max(best, d)
		case c == '}' || c == ']':
			d--
		}
	}
	return best
}

func Validate(schemaRaw, valueRaw []byte, maxValue int) error {
	return validate(schemaRaw, valueRaw, maxValue, false)
}

// ValidateArgs is Validate for arguments an author wrote: a property the schema does not allow is named, with the allowed ones.
func ValidateArgs(schemaRaw, valueRaw []byte, maxValue int) error {
	return validate(schemaRaw, valueRaw, maxValue, true)
}

func validate(schemaRaw, valueRaw []byte, maxValue int, names bool) error {
	s, err := ParseSchema(schemaRaw)
	if err != nil {
		return err
	}
	if maxValue > 0 && len(valueRaw) > maxValue {
		return fmt.Errorf("%w: value too large", ErrTooLarge)
	}
	if depth(valueRaw) > 64 {
		return fmt.Errorf("%w: value too deep", ErrTooLarge)
	}
	var v any
	d := json.NewDecoder(bytes.NewReader(valueRaw))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		return fmt.Errorf("%w: not JSON", ErrInvalid)
	}
	return s.check(v, "$", 0, names)
}

func typeNames(t any) []string {
	switch x := t.(type) {
	case string:
		return []string{x}
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func kindOf(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case json.Number:
		if _, err := strconv.ParseInt(x.String(), 10, 64); err == nil {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "unknown"
}

func fail(at, why string) error { return fmt.Errorf("%w: %s %s", ErrInvalid, at, why) }

func (s *Schema) check(v any, at string, d int, names bool) error {
	if s == nil {
		return nil
	}
	if d > maxSchemaDepth {
		return fmt.Errorf("%w: schema too deep", ErrTooLarge)
	}
	if len(s.AnyOf) > 0 {
		ok := false
		for _, alt := range s.AnyOf[:min(len(s.AnyOf), 16)] {
			if alt.check(v, at, d+1, names) == nil {
				ok = true
				break
			}
		}
		if !ok {
			return fail(at, "matches no alternative")
		}
	}
	if names := typeNames(s.Type); len(names) > 0 {
		k := kindOf(v)
		if !slices.Contains(names, k) && (k != "integer" || !slices.Contains(names, "number")) {
			return fail(at, "must be "+s.expected(names)+"; got "+article(k))
		}
	}
	if s.Const != nil && !sameJSON(s.Const, v) {
		return fail(at, "is not the constant")
	}
	if len(s.Enum) > 0 && !slices.ContainsFunc(s.Enum, func(e any) bool { return sameJSON(e, v) }) {
		return fail(at, "is not one of the allowed values")
	}
	switch x := v.(type) {
	case string:
		n := utf8.RuneCountInString(x)
		if s.MinLength != nil && n < *s.MinLength {
			return fail(at, "is too short")
		}
		if s.MaxLength != nil && n > *s.MaxLength {
			return fail(at, "is too long")
		}
	case json.Number:
		f, err := x.Float64()
		if err != nil || math.IsInf(f, 0) {
			return fail(at, "is not a finite number")
		}
		if s.Minimum != nil && f < *s.Minimum {
			return fail(at, "is below the minimum")
		}
		if s.Maximum != nil && f > *s.Maximum {
			return fail(at, "is above the maximum")
		}
	case []any:
		if s.MaxItems != nil && len(x) > *s.MaxItems {
			return fail(at, "has too many items")
		}
		for i, e := range x {
			if err := s.Items.check(e, at+"["+strconv.Itoa(i)+"]", d+1, names); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, r := range s.Required {
			if _, ok := x[r]; !ok {
				return fail(at+"."+r, "is missing")
			}
		}
		var extra *Schema
		closed := false
		if len(s.AdditionalProperties) > 0 {
			switch string(bytes.TrimSpace(s.AdditionalProperties)) {
			case "false":
				closed = true
			case "true":
			default:
				extra = &Schema{}
				if err := json.Unmarshal(s.AdditionalProperties, extra); err != nil {
					return fmt.Errorf("%w: schema", ErrInvalid)
				}
			}
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			if ps, ok := s.Properties[k]; ok {
				if err := ps.check(x[k], at+"."+k, d+1, names); err != nil {
					return err
				}
				continue
			}
			if closed {
				if names {
					return fail(at, notAllowed(k, s.Properties))
				}
				return fail(at, "has a property that is not allowed")
			}
			if err := extra.check(x[k], at+".*", d+1, names); err != nil {
				return err
			}
		}
	}
	return nil
}

func article(kind string) string {
	switch kind {
	case "null", "unknown":
		return kind
	case "integer", "object", "array":
		return "an " + kind
	}
	return "a " + kind
}

func (s *Schema) expected(names []string) string {
	alts := make([]string, 0, len(names))
	for _, n := range names {
		a := article(n)
		switch {
		case n == "array" && s.Items != nil && len(typeNames(s.Items.Type)) == 1:
			a += " of " + typeNames(s.Items.Type)[0] + "s"
		case n == "object" && len(s.Properties) > 0:
			a += " " + s.shape()
		}
		alts = append(alts, a)
	}
	return strings.Join(alts, " or ")
}

func (s *Schema) shape() string {
	keys := s.Required
	if len(keys) == 0 {
		keys = slices.Sorted(maps.Keys(s.Properties))
		keys = keys[:min(len(keys), 3)]
	}
	keys = slices.Clone(keys[:min(len(keys), 6)])
	if len(keys) < len(s.Properties) {
		keys = append(keys, "...")
	}
	shape := "{" + strings.Join(keys, ", ") + "}"
	if d := strings.TrimSpace(s.Description); d != "" && utf8.RuneCountInString(d) <= 40 {
		r, n := utf8.DecodeRuneInString(d)
		if next, _ := utf8.DecodeRuneInString(d[n:]); !unicode.IsUpper(next) {
			d = string(unicode.ToLower(r)) + d[n:]
		}
		return "(" + d + ": " + shape + ")"
	}
	return shape
}

// TypeMismatch describes a decoding type error in the validator's words: the value's path, what it must be and what came.
func TypeMismatch(err error) (path, expected, got string, ok bool) {
	ute, ok := errors.AsType[*json.UnmarshalTypeError](err)
	if !ok || ute.Type == nil {
		return "", "", "", false
	}
	path = "$"
	for seg := range strings.SplitSeq(ute.Field, ".") {
		switch {
		case seg == "":
		case strings.Trim(seg, "0123456789") == "":
			path += "[" + seg + "]"
		default:
			path += "." + seg
		}
	}
	if len(path) > 96 {
		path = strings.ToValidUTF8(path[:96], "") + "…"
	}
	kind, _, _ := strings.Cut(ute.Value, " ")
	if kind == "bool" {
		kind = "boolean"
	}
	return path, article(goKind(ute.Type.Kind())), article(kind), true
}

func goKind(k reflect.Kind) string {
	switch k {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Slice, reflect.Array:
		return "array"
	case reflect.Map, reflect.Struct:
		return "object"
	}
	return "unknown"
}

func notAllowed(k string, props map[string]*Schema) string {
	if len(k) > 64 {
		k = k[:64]
		for !utf8.ValidString(k) {
			k = k[:len(k)-1]
		}
		k += "…"
	}
	allowed := slices.Sorted(maps.Keys(props))
	if len(allowed) == 0 {
		return fmt.Sprintf("has %q, which is not allowed; it takes no properties", k)
	}
	return fmt.Sprintf("has %q, which is not allowed; allowed: %s", k, strings.Join(allowed, ", "))
}

func sameJSON(a, b any) bool {
	ab, err1 := json.Marshal(a)
	bb, err2 := json.Marshal(b)
	if err1 != nil || err2 != nil {
		return false
	}
	var x, y any
	_ = json.Unmarshal(ab, &x)
	_ = json.Unmarshal(bb, &y)
	xb, _ := json.Marshal(x)
	yb, _ := json.Marshal(y)
	return bytes.Equal(xb, yb)
}
