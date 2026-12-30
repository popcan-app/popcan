package spec

import (
	"encoding/json"
	"errors"
	"strings"
)

var errText = errors.New("spec: not a text")

// AddressPart is the address at which the page of the app itself opens, known only when its containers are made.
type AddressPart string

const (
	// AddressWhole is scheme, host and port without a slash at the end.
	AddressWhole AddressPart = "whole"
	// AddressHost is the host name in it, without the port.
	AddressHost AddressPart = "host"
)

// Part is one of four: words, the name of a value in the Stash, the app's own address, or the name of a value Popcan gives.
type Part struct {
	Text    string      `json:"text,omitempty"`
	Secret  string      `json:"secret,omitempty"`
	Address AddressPart `json:"address,omitempty"`
	Given   string      `json:"given,omitempty"`
}

func (p Part) ok() bool {
	n := 0
	for _, there := range []bool{p.Text != "", p.Secret != "", p.Address != "", p.Given != ""} {
		if there {
			n++
		}
	}
	return n == 1 && (p.Address == "" || p.Address == AddressWhole || p.Address == AddressHost) && (p.Given == "" || givenForm.MatchString(p.Given))
}

type Text []Part

func Plain(s string) Text {
	if s == "" {
		return Text{}
	}
	return Text{{Text: s}}
}

// Plain is false for a text that holds a secret, an address or a value Popcan gives.
func (t Text) Plain() (string, bool) {
	var b strings.Builder
	for _, p := range t {
		if p.Secret != "" || p.Address != "" || p.Given != "" {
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
		if p.Address != "" {
			b.WriteString("[address:" + string(p.Address) + "]")
		}
		if p.Given != "" {
			b.WriteString("[given:" + p.Given + "]")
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
		if !p.ok() {
			return errText
		}
	}
	*t = parts
	return nil
}
