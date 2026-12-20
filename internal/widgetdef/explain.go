package widgetdef

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxListed = 32
	maxClose  = 8
)

// explain turns a failed strict decode of raw into the path of the first wrong field, what was expected there and what
// kind of value came. It never repeats a value.
func explain(raw json.RawMessage, t reflect.Type, path string, err error) *Error {
	if e := mismatch(raw, t, path); e != nil {
		return e
	}
	if e, ok := errors.AsType[*Error](err); ok {
		return e
	}
	return &Error{Path: path, Code: "type", Hint: jsonHint(err)}
}

type member struct {
	name string
	typ  reflect.Type
}

func membersOf(t reflect.Type) []member {
	var out []member
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case f.Anonymous && name == "":
			out = append(out, membersOf(f.Type)...)
		case name != "" && name != "-":
			out = append(out, member{name, f.Type})
		}
	}
	return out
}

func kindOf(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return "nothing"
	}
	switch raw[0] {
	case '"':
		return "a string"
	case '{':
		return "an object"
	case '[':
		return "a list"
	case 't', 'f':
		return "true or false"
	case 'n':
		return "null"
	}
	return "a number"
}

func wrong(path, want string, raw json.RawMessage) *Error {
	return &Error{Path: path, Code: "type", Hint: "expected " + want + "; got " + kindOf(raw)}
}

func mismatch(raw json.RawMessage, t reflect.Type, path string) *Error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if string(bytes.TrimSpace(raw)) == "null" {
		return nil
	}
	if v, ok := reflect.TypeAssert[json.Unmarshaler](reflect.New(t)); ok {
		if e, known := errors.AsType[*Error](v.UnmarshalJSON(raw)); known {
			return e
		}
		return nil
	}
	switch t.Kind() {
	case reflect.Struct:
		return wrongMember(raw, t, path)
	case reflect.Slice:
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return wrong(path, "a list", raw)
		}
		for i, it := range items {
			if e := mismatch(it, t.Elem(), idx(path, i)); e != nil {
				return e
			}
		}
		return nil
	}
	if json.Unmarshal(raw, reflect.New(t).Interface()) == nil {
		return nil
	}
	want := "a whole number"
	switch t.Kind() {
	case reflect.String:
		want = "a string"
	case reflect.Bool:
		want = "true or false"
	case reflect.Float64:
		want = "a number"
	}
	return wrong(path, want, raw)
}

func wrongMember(raw json.RawMessage, t reflect.Type, path string) *Error {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return wrong(path, "an object", raw)
	}
	known := membersOf(t)
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		i := slices.IndexFunc(known, func(m member) bool { return strings.EqualFold(m.name, name) })
		if i < 0 {
			names := make([]string, 0, len(known))
			for _, m := range known {
				names = append(names, m.name)
			}
			return &Error{Path: at(path, textcap.Line(name, 48)), Code: "unknown_field", Hint: "expected " + strings.Join(names, ", ")}
		}
		if e := mismatch(fields[name], known[i].typ, at(path, name)); e != nil {
			return e
		}
	}
	return nil
}

func sent(s string) string { return strconv.Quote(textcap.Line(s, 40)) }

// enumHint lists the words a field takes; a long list is cut to the words that look like the one that came.
func enumHint(got string, list []string) string {
	if len(list) <= maxListed {
		return "expected " + strings.Join(list, ", ") + "; got " + sent(got)
	}
	var near []string
	for _, w := range list {
		if len(near) < maxClose && alike(strings.ToLower(textcap.Line(got, 40)), w) {
			near = append(near, w)
		}
	}
	if len(near) == 0 {
		return fmt.Sprintf("widgets_schema lists all %d; got %s", len(list), sent(got))
	}
	return fmt.Sprintf("close to it: %s; widgets_schema lists all %d; got %s", strings.Join(near, ", "), len(list), sent(got))
}

func alike(got, want string) bool {
	split := func(r rune) bool { return r == '-' || r == '_' || r == ' ' || r == ':' }
	for g := range strings.FieldsFuncSeq(strings.TrimPrefix(got, "ms:"), split) {
		for w := range strings.FieldsFuncSeq(strings.TrimPrefix(want, "ms:"), split) {
			if len(g) > 2 && (strings.HasPrefix(w, g) || len(w) > 2 && strings.HasPrefix(g, w)) {
				return true
			}
		}
	}
	return false
}
