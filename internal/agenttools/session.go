package agenttools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const (
	DefaultKeepDays = 30
	MaxKeepDays     = 365
	MaxSessionName  = 32
)

// SessionHelp is all a model reads about sessions, wherever one can be named.
const SessionHelp = "Only for a second account at a site; normally left out."

// Keep is how long a browser session is kept: KeepRun, KeepAlways, days without use, or KeepUnset.
type Keep int

const (
	KeepRun    Keep = -2
	KeepAlways Keep = -1
	KeepUnset  Keep = 0
)

// Session names a separate browser session. Without a name it is the shared one of the whole phone.
type Session struct {
	Name string
	Keep Keep
}

func ValidSessionName(s string) bool {
	if s == "" || len(s) > MaxSessionName || strings.HasPrefix(strings.ToLower(s), "display_") {
		return false
	}
	switch strings.ToLower(s) {
	case "default", "shared", "main", "none", "null":
		return false
	}
	return !strings.ContainsFunc(s, func(c rune) bool {
		return (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_'
	})
}

func ParseKeep(s string) (Keep, error) {
	switch s = strings.ToLower(strings.TrimSpace(s)); s {
	case "":
		return KeepUnset, nil
	case "run":
		return KeepRun, nil
	case "always":
		return KeepAlways, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(s, "days"), "day")))
	if err != nil || n < 1 || n > MaxKeepDays {
		return 0, fmt.Errorf(`%w: keep is "run", "always" or 1 to %d days without use`, ErrInvalid, MaxKeepDays)
	}
	return Keep(n), nil
}

func (k Keep) String() string {
	switch k {
	case KeepUnset:
		return ""
	case KeepRun:
		return "run"
	case KeepAlways:
		return "always"
	}
	return strconv.Itoa(int(k))
}

// Longer says whether k keeps a session longer than other.
func (k Keep) Longer(other Keep) bool {
	rank := func(k Keep) int {
		if k == KeepAlways {
			return MaxKeepDays + 1
		}
		return int(k)
	}
	return k != KeepUnset && rank(k) > rank(other)
}

func (k *Keep) UnmarshalJSON(b []byte) error {
	var s string
	if b = bytes.TrimSpace(b); len(b) > 0 && b[0] == '"' {
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
	} else if s = string(b); s == "null" {
		s = ""
	}
	v, err := ParseKeep(s)
	*k = v
	return err
}

// UnmarshalJSON takes a name or {name, keep}.
func (s *Session) UnmarshalJSON(b []byte) error {
	*s = Session{}
	var in struct {
		Name string `json:"name"`
		Keep Keep   `json:"keep"`
	}
	b = bytes.TrimSpace(b)
	named := false
	switch {
	case bytes.Equal(b, []byte("null")):
		return nil
	case len(b) > 0 && b[0] == '"':
		if err := json.Unmarshal(b, &in.Name); err != nil {
			return err
		}
	default:
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		if d.Decode(&in) != nil {
			return errSession
		}
		named = true
	}
	v, err := NewSession(in.Name, in.Keep)
	if err == nil && named && v.Name == "" {
		err = errSession
	}
	if err != nil {
		return err
	}
	*s = v
	return nil
}

var errSession = fmt.Errorf(`%w: session is a name, or { name, keep } with keep "run", "always" or days`, ErrInvalid)

// NewSession checks what a caller asks for. An empty name is the shared session, which has no time to be kept.
func NewSession(name string, keep Keep) (Session, error) {
	switch {
	case name == "" && keep != KeepUnset:
		return Session{}, fmt.Errorf("%w: keep needs a session; without a name the phone's normal sign-ins are used, which stay", ErrInvalid)
	case name != "" && !ValidSessionName(name):
		return Session{}, fmt.Errorf(`%w: a session name has 1 to %d letters, digits, "-" or "_" and is no word for the shared one, such as "default" or display_*; leave it out for the phone's normal sign-ins`, ErrInvalid, MaxSessionName)
	}
	return Session{Name: name, Keep: keep}, nil
}

// FlatSession is a session as the arguments of a tool name it.
type FlatSession struct {
	Session string `json:"session"`
	Keep    Keep   `json:"keep"`
}

func (f FlatSession) Wish() (Session, error) { return NewSession(f.Session, f.Keep) }
