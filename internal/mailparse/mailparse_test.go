package mailparse

import (
	"bytes"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestParseMultipart(t *testing.T) {
	raw, err := os.ReadFile("testdata/multipart.eml")
	if err != nil {
		t.Fatal(err)
	}
	m, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if m.MessageID != "m3@corp.example" || len(m.References) != 2 {
		t.Fatalf("ids: %+v", m)
	}
	if m.From.Addr != "jonas@corp.example" || m.From.Name != "Jonas Berg" {
		t.Fatalf("from: %+v", m.From)
	}
	if len(m.To) != 2 || len(m.Cc) != 1 {
		t.Fatalf("to/cc: %+v %+v", m.To, m.Cc)
	}
	if m.Subject != "Design review moved — 13:45" {
		t.Fatalf("subject: %q", m.Subject)
	}
	if !strings.HasPrefix(m.Text, "Hi Alex, the room was taken.") || m.Attachments != 1 {
		t.Fatalf("body: %+v", m)
	}
	if m.Date.IsZero() {
		t.Fatal("no date")
	}
}

func TestParseHTMLOnly(t *testing.T) {
	raw := "From: a@example.com\r\nSubject: hi\r\nContent-Type: text/html\r\n\r\n<html><head><style>p{}</style><script>alert(1)</script></head><body><p>Hello</p><p>World &amp; more</p></body></html>"
	m, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if m.Text != "Hello\n\nWorld & more" {
		t.Fatalf("text: %q", m.Text)
	}
}

func TestParseShownPrefersWhatAReaderShows(t *testing.T) {
	mail := func(html string) []byte {
		return []byte("Content-Type: multipart/alternative; boundary=x\r\n\r\n--x\r\nContent-Type: text/plain\r\n\r\n| ## Hello |\r\n--x\r\nContent-Type: text/html\r\n\r\n" + html + "\r\n--x--\r\n")
	}
	for html, want := range map[string]string{"<h2>Hello</h2>": "Hello", "<img src=a>": "| ## Hello |"} {
		if m, err := ParseShown(mail(html)); err != nil || m.Text != want {
			t.Errorf("%q: %q %v", html, m.Text, err)
		}
		if m, err := Parse(mail(html)); err != nil || m.Text != "| ## Hello |" {
			t.Errorf("%q: %q %v", html, m.Text, err)
		}
	}
}

func TestParseHostile(t *testing.T) {
	cases := [][]byte{
		nil,
		[]byte("   "),
		bytes.Repeat([]byte("a"), MaxRaw+1),
	}
	for i, c := range cases {
		if _, err := Parse(c); err == nil {
			t.Errorf("case %d: want error", i)
		}
	}
	raw := "From: \u202eevil@example.com\r\nSubject: \x00bad\u202e\r\n\r\nbody\x07"
	m, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(m.Subject+m.Text, "\x00\x07\u202e") {
		t.Fatalf("control characters kept: %q %q", m.Subject, m.Text)
	}
}

func TestLinks(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []Link
	}{
		{"anchor with text", `<p>Hi</p><a href="https://greenleaf.example/verify?t=1">Confirm <b>email</b></a>`, []Link{{URL: "https://greenleaf.example/verify?t=1", Text: "Confirm email"}}},
		{"unsafe schemes skipped", `<a href="javascript:alert(1)">x</a><a href="mailto:a@example.com">m</a><a href="https://u:p@example.com/">c</a>`, nil},
		{"duplicates once", `<a href="https://a.example/x">one</a><a href="https://a.example/x">two</a>`, []Link{{URL: "https://a.example/x", Text: "one"}}},
		{"unclosed anchor", `<a href="https://a.example/y">open`, []Link{{URL: "https://a.example/y", Text: "open"}}},
		{"nested anchors", `<a href="https://a.example/1">a<a href="https://a.example/2">b</a>`, []Link{{URL: "https://a.example/1", Text: "a"}, {URL: "https://a.example/2", Text: "b"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := HTMLLinks(c.src); !slices.Equal(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
	var many strings.Builder
	for i := range 100 {
		many.WriteString(`<a href="https://a.example/` + strconv.Itoa(i) + `">x</a>`)
	}
	if len(HTMLLinks(many.String())) != MaxLinks {
		t.Fatal("link cap")
	}
	m, _ := Parse([]byte("From: a@example.com\r\nContent-Type: text/html\r\n\r\n<a href=\"https://a.example/verify\">Verify</a>"))
	if len(m.Links) != 1 || m.Links[0].Text != "Verify" {
		t.Fatalf("parsed %+v", m.Links)
	}
}

func FuzzLinks(f *testing.F) {
	f.Add(`<a href="https://a.example/verify">Verify</a>`)
	f.Add(`<a href=x><a href="http://[::1]:80/">`)
	f.Fuzz(func(t *testing.T, s string) {
		got := HTMLLinks(s)
		if len(got) > MaxLinks {
			t.Fatal("over cap")
		}
		for _, l := range got {
			if !strings.HasPrefix(l.URL, "http://") && !strings.HasPrefix(l.URL, "https://") || len(l.Text) > maxAnchorText*4 {
				t.Fatalf("link %+v", l)
			}
		}
	})
}

func TestTheEnvelopeIsReadFromItsHeaders(t *testing.T) {
	m, err := Parse([]byte("From: a@example.com\r\nX-Original-To: alias@alias.example\r\nDelivered-To: Me@example.com\r\n\r\nhi"))
	if err != nil || len(m.DeliveredTo) != 2 || m.DeliveredTo[0].Addr != "me@example.com" || m.DeliveredTo[1].Addr != "alias@alias.example" {
		t.Fatalf("%+v %v", m.DeliveredTo, err)
	}
}

func FuzzParse(f *testing.F) {
	raw, _ := os.ReadFile("testdata/multipart.eml")
	f.Add(raw)
	f.Add([]byte("Content-Type: multipart/mixed; boundary=x\r\n\r\n--x\r\n\r\n--x--"))
	f.Add([]byte("Subject: =?bogus?q?x?=\r\nContent-Type: text/html; charset=koi8-r\r\n\r\n<p>\xff"))
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := Parse(b)
		if err == nil && len(m.Text) > MaxText*4 {
			t.Fatal("text over cap")
		}
	})
}
