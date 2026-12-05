package vcard

import (
	"errors"
	"strings"

	"github.com/popcan-app/popcan/internal/contentline"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	MaxBytes    = 2 << 20
	MaxCards    = 5000
	maxProps    = 200
	maxValues   = 20
	maxField    = 1000
	maxNote     = 4000
	maxLineSize = 16 << 10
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
	lines, err := contentline.Parse(data, contentline.Limits{Bytes: MaxBytes, Lines: MaxCards * 40, LineBytes: maxLineSize})
	if err != nil {
		return nil, ErrTooLarge
	}
	var out []Card
	var cur *Card
	props := 0
	for _, l := range lines {
		switch {
		case l.Name == "BEGIN" && strings.EqualFold(l.Value, "VCARD"):
			cur, props = &Card{}, 0
		case l.Name == "END" && strings.EqualFold(l.Value, "VCARD"):
			if cur != nil {
				if c, ok := finish(*cur); ok {
					if len(out) == MaxCards {
						return nil, ErrTooLarge
					}
					out = append(out, c)
				}
			}
			cur = nil
		case cur != nil:
			props++
			if props <= maxProps {
				apply(cur, l)
			}
		}
	}
	if len(out) == 0 {
		return nil, ErrEmpty
	}
	return out, nil
}

func text(v string, n int) string { return textcap.Line(contentline.Unescape(v), n) }

func label(l contentline.Line) string {
	for _, t := range l.Params["TYPE"] {
		switch t {
		case "cell", "mobile", "iphone":
			return "mobile"
		case "home", "work", "fax", "pager", "main", "other":
			return t
		}
	}
	return ""
}

func apply(c *Card, l contentline.Line) {
	switch l.Name {
	case "UID":
		c.UID = text(l.Value, 200)
	case "FN":
		c.Name = text(l.Value, maxField)
	case "N":
		parts := contentline.Split(l.Value, ';')
		if len(parts) > 0 {
			c.Family = text(parts[0], maxField)
		}
		if len(parts) > 1 {
			c.Given = text(parts[1], maxField)
		}
	case "ORG":
		c.Org = text(contentline.Split(l.Value, ';')[0], maxField)
	case "TITLE":
		c.Title = text(l.Value, maxField)
	case "NOTE":
		c.Note = textcap.Clean(contentline.Unescape(l.Value), maxNote)
	case "BDAY":
		c.Birthday = text(l.Value, 40)
	case "TEL":
		v := strings.TrimPrefix(text(l.Value, 80), "tel:")
		if v != "" && len(c.Phones) < maxValues {
			c.Phones = append(c.Phones, Value{Label: label(l), Value: v})
		}
	case "EMAIL":
		v := strings.TrimPrefix(text(l.Value, 320), "mailto:")
		if strings.Contains(v, "@") && len(c.Emails) < maxValues {
			c.Emails = append(c.Emails, Value{Label: label(l), Value: v})
		}
	case "ADR":
		var parts []string
		for _, p := range contentline.Split(l.Value, ';') {
			if p = text(p, maxField); p != "" {
				parts = append(parts, p)
			}
		}
		if len(parts) > 0 && len(c.Addresses) < maxValues {
			c.Addresses = append(c.Addresses, Value{Label: label(l), Value: textcap.Line(strings.Join(parts, ", "), maxField)})
		}
	}
}

func finish(c Card) (Card, bool) {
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
	return c, c.Name != ""
}

func Encode(cards []Card) []byte {
	var b strings.Builder
	for _, c := range cards {
		b.WriteString("BEGIN:VCARD\r\nVERSION:4.0\r\n")
		if c.UID != "" {
			b.WriteString(contentline.Fold("UID:" + contentline.Escape(c.UID)))
		}
		b.WriteString(contentline.Fold("FN:" + contentline.Escape(c.Name)))
		if c.Given != "" || c.Family != "" {
			b.WriteString(contentline.Fold("N:" + contentline.Escape(c.Family) + ";" + contentline.Escape(c.Given) + ";;;"))
		}
		if c.Org != "" {
			b.WriteString(contentline.Fold("ORG:" + contentline.Escape(c.Org)))
		}
		if c.Title != "" {
			b.WriteString(contentline.Fold("TITLE:" + contentline.Escape(c.Title)))
		}
		if c.Birthday != "" {
			b.WriteString(contentline.Fold("BDAY:" + contentline.Escape(c.Birthday)))
		}
		for _, p := range c.Phones {
			b.WriteString(contentline.Fold("TEL" + typeParam(p.Label) + ":" + contentline.Escape(p.Value)))
		}
		for _, e := range c.Emails {
			b.WriteString(contentline.Fold("EMAIL" + typeParam(e.Label) + ":" + contentline.Escape(e.Value)))
		}
		for _, a := range c.Addresses {
			b.WriteString(contentline.Fold("ADR" + typeParam(a.Label) + ":;;" + contentline.Escape(a.Value) + ";;;;"))
		}
		if c.Note != "" {
			b.WriteString(contentline.Fold("NOTE:" + contentline.Escape(c.Note)))
		}
		b.WriteString("END:VCARD\r\n")
	}
	return []byte(b.String())
}

func typeParam(label string) string {
	switch label {
	case "mobile":
		return ";TYPE=cell"
	case "home", "work", "fax", "pager", "main", "other":
		return ";TYPE=" + label
	}
	return ""
}
