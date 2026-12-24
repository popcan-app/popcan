package widgetdef

import (
	"encoding/json"
	"errors"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	statePrefix = "state:"
	// MaxStates is how many values one widget, or one page with its params, keeps.
	MaxStates = 16
	// minStep is the smallest step: values are rounded to as many digits.
	minStep = 1e-6

	StateSet    = "set"
	StateToggle = "toggle"
	StateStep   = "step"
)

var (
	ErrState = errors.New("invalid state tap")

	stateKeyRe    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,31}$`)
	stateTextRe   = regexp.MustCompile(`^[A-Za-z0-9._-]{0,64}$`)
	stateNumberRe = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:e-[0-9]+)?$`)
)

// StateError says what is wrong with a state: tap or with the values a view keeps, without repeating them.
type StateError struct{ Hint string }

func (e *StateError) Error() string { return ErrState.Error() + ": " + e.Hint }

func (e *StateError) Unwrap() error { return ErrState }

func stateErr(hint string) error { return &StateError{Hint: hint} }

const valueHint = "a value is true or false, a number up to 1e15, or up to 64 letters, digits, dots, dashes and underscores"

// StateTap changes one value a render reads with useState. It is data: one of three changes, each with one spelling.
type StateTap struct {
	Key string
	Op  string
	// Value is what StateSet sets: a bool, a float64 or a string.
	Value any
	// By is what StateStep adds; the result stays within Min and Max.
	By       float64
	Min, Max *float64
}

func IsState(action string) bool { return strings.HasPrefix(action, statePrefix) }

// ParseState reads state:<key>=<json>, state:<key>?toggle and state:<key>?step=<n>&min=<n>&max=<n>, as the setter of
// useState writes them. It is the one reader of state taps.
func ParseState(action string) (StateTap, error) {
	rest, ok := strings.CutPrefix(action, statePrefix)
	if !ok {
		return StateTap{}, stateErr("a state tap starts with state:")
	}
	if len(action) > MaxIDLength {
		return StateTap{}, stateErr("a state tap takes at most 128 characters")
	}
	at := strings.IndexAny(rest, "=?")
	if at < 0 || !stateKeyRe.MatchString(rest[:at]) {
		return StateTap{}, stateErr("expected state:<key>=<value>, state:<key>?toggle or state:<key>?step=<n>; a key is a letter and up to 31 letters, digits, dashes and underscores")
	}
	t, change := StateTap{Key: rest[:at]}, rest[at+1:]
	if rest[at] == '=' {
		t.Op, t.Value = StateSet, stateValue(change)
		if t.Value == nil {
			return StateTap{}, stateErr(valueHint)
		}
		return t, nil
	}
	if change == StateToggle {
		t.Op = StateToggle
		return t, nil
	}
	return t.step(change)
}

func (t StateTap) step(change string) (StateTap, error) {
	t.Op = StateStep
	names := []string{"step", "min", "max"}
	for pair := range strings.SplitSeq(change, "&") {
		name, raw, _ := strings.Cut(pair, "=")
		at := slices.Index(names, name)
		n, ok := stateNumber(raw)
		if at < 0 || !ok || at > 0 && len(names) == 3 {
			return StateTap{}, stateErr("a step is step=<n>, then min=<n> and max=<n> when it has them")
		}
		names = names[at+1:]
		switch name {
		case "step":
			t.By = n
		case "min":
			t.Min = &n
		case "max":
			t.Max = &n
		}
	}
	if math.Abs(t.By) < minStep || t.Min != nil && t.Max != nil && *t.Min >= *t.Max {
		return StateTap{}, stateErr("a step is at least 0.000001 up or down, and its min is under its max")
	}
	return t, nil
}

func stateNumber(s string) (float64, bool) {
	if !stateNumberRe.MatchString(s) {
		return 0, false
	}
	n, err := strconv.ParseFloat(s, 64)
	return n, err == nil && math.Abs(n) <= MaxNumber && plainJSON(n) == s && s != "-0"
}

func stateValue(s string) any {
	switch s {
	case "true":
		return true
	case "false":
		return false
	}
	if n, ok := stateNumber(s); ok {
		return n
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' && stateTextRe.MatchString(s[1:len(s)-1]) {
		return s[1 : len(s)-1]
	}
	return nil
}

// String is the action as it is stored.
func (t StateTap) String() string {
	out := statePrefix + t.Key
	switch t.Op {
	case StateToggle:
		return out + "?toggle"
	case StateStep:
		out += "?step=" + plainJSON(t.By)
		if t.Min != nil {
			out += "&min=" + plainJSON(*t.Min)
		}
		if t.Max != nil {
			out += "&max=" + plainJSON(*t.Max)
		}
		return out
	}
	return out + "=" + plainJSON(t.Value)
}

// States are values by key, each a bool, a float64 or a string.
type States map[string]any

func sameType(a, b any) bool {
	switch a.(type) {
	case bool:
		_, ok := b.(bool)
		return ok
	case float64:
		_, ok := b.(float64)
		return ok
	case string:
		_, ok := b.(string)
		return ok
	}
	return false
}

// ParseStates reads the initial values a render names, nil when it names none.
func ParseStates(raw json.RawMessage) (States, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var list map[string]json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		return nil, stateErr("state is an object of values by key")
	}
	if len(list) > MaxStates {
		return nil, stateErr("a widget or a page keeps at most 16 values")
	}
	out := States{}
	for k, v := range list {
		if !stateKeyRe.MatchString(k) {
			return nil, stateErr("a key is a letter and up to 31 letters, digits, dashes and underscores")
		}
		if out[k] = stateValue(string(v)); out[k] == nil {
			return nil, stateErr(valueHint)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// Check says whether a tap changes one of these values, in a way its type takes.
func (s States) Check(t StateTap) error {
	first, ok := s[t.Key]
	if !ok {
		return stateErr("a state tap works only in what a render of a widget module draws, for a value it reads with useState")
	}
	_, flag := first.(bool)
	_, number := first.(float64)
	if t.Op == StateSet && !sameType(first, t.Value) || t.Op == StateToggle && !flag || t.Op == StateStep && !number {
		return stateErr("the value of a key keeps the type of its initial value; toggle is for a flag and step for a number")
	}
	return nil
}

// CheckStates refuses actions that change values other than these.
func (s States) CheckStates(actions []string) error {
	for _, a := range actions {
		if !IsState(a) {
			continue
		}
		t, err := ParseState(a)
		if err != nil {
			return err
		}
		if err := s.Check(t); err != nil {
			return err
		}
	}
	return nil
}

// Kept is what the server keeps for one widget, or one page with its params: the initial values its last drawing
// named, and what the owner's taps made of them.
type Kept struct {
	Initial States `json:"initial,omitempty"`
	Values  States `json:"values,omitempty"`
}

func (k Kept) IsZero() bool { return len(k.Initial) == 0 && len(k.Values) == 0 }

// ReadKept reads what Encode wrote; anything else is nothing kept.
func ReadKept(raw string) Kept {
	var k Kept
	if raw == "" || json.Unmarshal([]byte(raw), &k) != nil {
		return Kept{}
	}
	return k
}

func (k Kept) Encode() string {
	if k.IsZero() {
		return ""
	}
	return plainJSON(k)
}

// Declare is what stays once a drawing named these initial values: a value whose key is gone or has another type goes.
func (k Kept) Declare(initial States) Kept {
	out := Kept{Initial: initial}
	for key, v := range k.Values {
		if sameType(initial[key], v) {
			if out.Values == nil {
				out.Values = States{}
			}
			out.Values[key] = v
		}
	}
	return out
}

// Without is what stays once a drawing failed with these values and another one with the initial values did not. A value
// that was changed since stays.
func (k Kept) Without(broke States) Kept {
	out := Kept{Initial: k.Initial, Values: maps.Clone(k.Values)}
	maps.DeleteFunc(out.Values, func(key string, v any) bool { return broke[key] == v })
	return out
}

// Apply is what is kept after a tap, and whether that is anything else than before. It counts from the value as it is
// now, not as the viewer saw it. A step that cannot go further its way answers ErrStateLimit, a value the last drawing does not
// have a StateError.
func (k Kept) Apply(t StateTap) (Kept, bool, error) {
	if err := k.Initial.Check(t); err != nil {
		return k, false, err
	}
	now, ok := k.Values[t.Key]
	if !ok || !sameType(k.Initial[t.Key], now) {
		now = k.Initial[t.Key]
	}
	next := t.Value
	switch t.Op {
	case StateToggle:
		flag, _ := now.(bool)
		next = !flag
	case StateStep:
		n, _ := now.(float64)
		to := roundedNumber(n + t.By)
		if t.Min != nil {
			to = max(to, *t.Min)
		}
		if t.Max != nil {
			to = min(to, *t.Max)
		}
		if to == n || to > n != (t.By > 0) || math.Abs(to) > MaxNumber {
			return k, false, ErrStateLimit
		}
		next = to
	}
	if next == now {
		return k, false, nil
	}
	out := Kept{Initial: k.Initial, Values: maps.Clone(k.Values)}
	if out.Values == nil {
		out.Values = States{}
	}
	out.Values[t.Key] = next
	return out, true, nil
}

// ErrStateLimit is a step past its min or max.
var ErrStateLimit = errors.New("the value is at its limit")

func roundedNumber(v float64) float64 {
	if math.Abs(v) > 1e9 {
		return v
	}
	return math.Round(v*1e6)/1e6 + 0
}
