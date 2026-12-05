package vcard

import (
	"errors"
	"strings"
	"testing"
)

const sample = "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:u-1\r\nN:Doe;Jane;;;\r\nFN:Jane Doe\r\nORG:Example Co;Research\r\nTEL;TYPE=CELL:+1 555 0100\r\nTEL;TYPE=work,voice:tel:+1 555 0101\r\nEMAIL;TYPE=INTERNET:jane@example.com\r\nEMAIL:not-an-email\r\nADR;TYPE=home:;;1 Main St;Springfield;;12345;\r\nNOTE:Met at the fair\\, twice\\nSecond line\r\nBDAY:1990-04-01\r\nEND:VCARD\r\n" +
	"BEGIN:VCARD\r\nN:;;;;\r\nTEL:+1 555 0199\r\nEND:VCARD\r\n" +
	"BEGIN:VCARD\r\nVERSION:4.0\r\nEND:VCARD\r\n" +
	"BEGIN:VCARD\r\nFN:\u202eevil\x00name\r\nEND:VCARD\r\n"

func TestParse(t *testing.T) {
	cards, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 3 {
		t.Fatalf("%d cards", len(cards))
	}
	c := cards[0]
	if c.UID != "u-1" || c.Name != "Jane Doe" || c.Given != "Jane" || c.Family != "Doe" || c.Org != "Example Co" || c.Birthday != "1990-04-01" {
		t.Fatalf("%+v", c)
	}
	if len(c.Phones) != 2 || c.Phones[0] != (Value{Label: "mobile", Value: "+1 555 0100"}) || c.Phones[1] != (Value{Label: "work", Value: "+1 555 0101"}) {
		t.Fatalf("phones %+v", c.Phones)
	}
	if len(c.Emails) != 1 || c.Emails[0].Value != "jane@example.com" {
		t.Fatalf("emails %+v", c.Emails)
	}
	if len(c.Addresses) != 1 || c.Addresses[0].Value != "1 Main St, Springfield, 12345" {
		t.Fatalf("adr %+v", c.Addresses)
	}
	if c.Note != "Met at the fair, twice\nSecond line" {
		t.Fatalf("note %q", c.Note)
	}
	if cards[1].Name != "+1 555 0199" {
		t.Fatalf("fallback name %q", cards[1].Name)
	}
	if strings.ContainsRune(cards[2].Name, 0) {
		t.Fatalf("control characters kept: %q", cards[2].Name)
	}
}

func TestRoundTrip(t *testing.T) {
	cards, _ := Parse([]byte(sample))
	again, err := Parse(Encode(cards))
	if err != nil || len(again) != len(cards) {
		t.Fatal(err)
	}
	a, b := cards[0], again[0]
	if a.Name != b.Name || a.Note != b.Note || len(a.Phones) != len(b.Phones) || a.Phones[0] != b.Phones[0] || a.Org != b.Org || a.UID != b.UID {
		t.Fatalf("%+v\n%+v", a, b)
	}
}

func TestLimits(t *testing.T) {
	if _, err := Parse([]byte("nothing here")); !errors.Is(err, ErrEmpty) {
		t.Fatal(err)
	}
	if _, err := Parse([]byte(strings.Repeat("x", MaxBytes+1))); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	many := strings.Repeat("BEGIN:VCARD\nFN:a\nEND:VCARD\n", MaxCards+1)
	if _, err := Parse([]byte(many)); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	props := "BEGIN:VCARD\nFN:a\n" + strings.Repeat("TEL:1\n", 500) + "END:VCARD\n"
	cards, err := Parse([]byte(props))
	if err != nil || len(cards[0].Phones) != maxValues {
		t.Fatalf("%v %d", err, len(cards[0].Phones))
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(sample))
	f.Add([]byte("BEGIN:VCARD\nN:\\;;\\\nEND:VCARD"))
	f.Fuzz(func(t *testing.T, b []byte) {
		cards, err := Parse(b)
		if err != nil {
			return
		}
		if len(cards) > MaxCards {
			t.Fatal("cap")
		}
		for _, c := range cards {
			if c.Name == "" || len(c.Phones) > maxValues || len(c.Name) > maxField*3 {
				t.Fatalf("%+v", c)
			}
		}
		if _, err := Parse(Encode(cards)); err != nil {
			t.Fatalf("encode output does not parse: %v", err)
		}
	})
}
