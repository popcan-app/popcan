package spec

import (
	"encoding/json"
	"errors"
	"strings"
)

var errText = errors.New("spec: not a text")

// Part is either words or the name of a value in the Stash.
type Part struct {
	Text   string `json:"text,omitempty"`
	Secret string `json:"secret,omitempty"`
}

type Text []Part

func Plain(s string) Text {
	if s == "" {
		return Text{}
	}
	return Text{{Text: s}}
}

// Plain is false for a text that holds a secret.
func (t Text) Plain() (string, bool) {
	var b strings.Builder
	for _, p := range t {
		if p.Secret != "" {
			return "", false
		}
		b.WriteString(p.Text)
	}
	return b.String(), true
}

func (t Text) String() string {
	var b strings.Builder
	for _, p := range t {
		b.WriteString(p.Text)
		if p.Secret != "" {
			b.WriteString("[" + p.Secret + "]")
		}
	}
	return b.String()
}

func (t Text) MarshalJSON() ([]byte, error) {
	if s, ok := t.Plain(); ok {
		return json.Marshal(s)
	}
	return json.Marshal([]Part(t))
}

func (t *Text) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil && string(b) != "null" {
		*t = Plain(s)
		return nil
	}
	var parts []Part
	if json.Unmarshal(b, &parts) != nil || len(parts) == 0 {
		return errText
	}
	for _, p := range parts {
		if (p.Text == "") == (p.Secret == "") {
			return errText
		}
	}
	*t = parts
	return nil
}
