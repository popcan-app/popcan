package vcard

import (
	"errors"
	"strings"
)

const (
	// MaxBytes leaves room for pictures.
	MaxBytes = 16 << 20
	MaxCards = 5000
	// MaxObject is the size of one card with its picture.
	MaxObject = 1 << 20
	maxLines  = 400_000
	maxValues = 20
	maxField  = 1000
	maxNote   = 4000
)

var (
	ErrTooLarge = errors.New("vcard: input over its limits")
	ErrEmpty    = errors.New("vcard: no cards")
)

type Value struct {
	Label string `json:"label,omitempty"`
	Value string `json:"value"`
}

type Card struct {
	UID       string
	Name      string
	Given     string
	Family    string
	Org       string
	Title     string
	Note      string
	Birthday  string
	Phones    []Value
	Emails    []Value
	Addresses []Value
}

func Parse(data []byte) ([]Card, error) {
	f, err := Read(data)
	if err != nil {
		return nil, err
	}
	out := make([]Card, 0, len(f.Objects))
	for _, o := range f.Objects {
		out = append(out, o.Card())
	}
	return out, nil
}

func finish(c Card) Card {
	if c.Name == "" {
		c.Name = strings.TrimSpace(c.Given + " " + c.Family)
	}
	if c.Name == "" {
		c.Name = c.Org
	}
	if c.Name == "" && len(c.Emails) > 0 {
		c.Name = c.Emails[0].Value
	}
	if c.Name == "" && len(c.Phones) > 0 {
		c.Name = c.Phones[0].Value
	}
	return c
}
