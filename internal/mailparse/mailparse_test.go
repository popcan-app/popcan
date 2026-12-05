package mailparse

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"mime/multipart"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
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
	if m.MessageID != "m3@corp.example" || m.InReplyTo != "m2@corp.example" || len(m.References) != 2 {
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
	if !strings.HasPrefix(m.Text, "Hi Alex, the room was taken.") || !m.HTML || m.Attachments != 1 {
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

func sign(key, ts, token string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(ts + token))
	return hex.EncodeToString(m.Sum(nil))
}

func TestMailgun(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ts := "1800000000"
	base := url.Values{
		"timestamp":       {ts},
		"token":           {"tok"},
		"signature":       {sign("key", ts, "tok")},
		"from":            {"Shop <no-reply@shop.example.com>"},
		"To":              {"alias@example.com"},
		"subject":         {"Your sign-in code"},
		"body-plain":      {"Use 482 113 to sign in."},
		"message-headers": {`[["Message-Id","<mg1@shop.example.com>"]]`},
	}
	raw, err := Mailgun(Hook{ContentType: "application/x-www-form-urlencoded", Body: []byte(base.Encode())}, []byte("key"), now)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Parse(raw)
	if err != nil || m.MessageID != "mg1@shop.example.com" || m.Subject != "Your sign-in code" || m.From.Addr != "no-reply@shop.example.com" {
		t.Fatalf("parse: %v %+v", err, m)
	}
	attacks := map[string]func(v url.Values) (url.Values, time.Time, string){
		"wrong key":  func(v url.Values) (url.Values, time.Time, string) { return v, now, "other" },
		"expired":    func(v url.Values) (url.Values, time.Time, string) { return v, now.Add(time.Hour), "key" },
		"future":     func(v url.Values) (url.Values, time.Time, string) { return v, now.Add(-time.Hour), "key" },
		"no sig":     func(v url.Values) (url.Values, time.Time, string) { v.Del("signature"); return v, now, "key" },
		"token swap": func(v url.Values) (url.Values, time.Time, string) { v.Set("token", "x"); return v, now, "key" },
		"empty key":  func(v url.Values) (url.Values, time.Time, string) { return v, now, "" },
	}
	for name, mod := range attacks {
		v := url.Values{}
		for k, vs := range base {
			v[k] = append([]string(nil), vs...)
		}
		v, at, key := mod(v)
		if _, err := Mailgun(Hook{ContentType: "application/x-www-form-urlencoded", Body: []byte(v.Encode())}, []byte(key), at); !errors.Is(err, ErrSignature) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestMailgunMime(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("timestamp", "1800000000")
	_ = w.WriteField("token", "t")
	_ = w.WriteField("signature", sign("k", "1800000000", "t"))
	_ = w.WriteField("body-mime", "From: a@example.com\r\nMessage-Id: <x@example.com>\r\n\r\nhi")
	fw, _ := w.CreateFormFile("attachment-1", "a.bin")
	_, _ = fw.Write([]byte("binary"))
	_ = w.Close()
	raw, err := Mailgun(Hook{ContentType: w.FormDataContentType(), Body: b.Bytes()}, []byte("k"), now)
	if err != nil || !strings.Contains(string(raw), "<x@example.com>") {
		t.Fatalf("%v %q", err, raw)
	}
}

func TestSendGridAndPostmark(t *testing.T) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("email", "From: a@example.com\r\nSubject: sg\r\n\r\nhi")
	_ = w.Close()
	raw, err := SendGrid(Hook{ContentType: w.FormDataContentType(), Body: b.Bytes()})
	if err != nil || !strings.Contains(string(raw), "Subject: sg") {
		t.Fatalf("sendgrid: %v", err)
	}
	if _, err := SendGrid(Hook{ContentType: "text/plain", Body: []byte("x")}); err == nil {
		t.Fatal("sendgrid accepted text/plain")
	}
	pm := `{"FromFull":{"Email":"bob@example.org","Name":"Bob"},"To":"me@example.com","Subject":"Hello\r\nBcc: x@example.net","TextBody":"Hi there","MessageID":"pm-1","Headers":[{"Name":"In-Reply-To","Value":"<prev@example.com>"}]}`
	raw, err = Postmark(Hook{ContentType: "application/json", Body: []byte(pm)})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Parse(raw)
	if err != nil || m.From.Addr != "bob@example.org" || m.InReplyTo != "prev@example.com" || m.MessageID != "pm-1" || m.Text != "Hi there" {
		t.Fatalf("postmark: %v %+v", err, m)
	}
	if len(m.To) != 1 || strings.Contains(string(raw), "\r\nBcc:") {
		t.Fatalf("header injection: %q", raw)
	}
	if _, err := Postmark(Hook{Body: []byte(`{}`)}); !errors.Is(err, ErrMalformed) {
		t.Fatalf("empty postmark: %v", err)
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

func FuzzHooks(f *testing.F) {
	f.Add("application/json", []byte(`{"From":"a@example.com","TextBody":"x"}`))
	f.Add("application/x-www-form-urlencoded", []byte("timestamp=1&token=a&signature=00"))
	f.Add("multipart/form-data; boundary=b", []byte("--b\r\nContent-Disposition: form-data; name=\"email\"\r\n\r\nx\r\n--b--"))
	f.Fuzz(func(t *testing.T, ct string, b []byte) {
		h := Hook{ContentType: ct, Body: b}
		_, _ = Postmark(h)
		_, _ = SendGrid(h)
		_, _ = Mailgun(h, []byte("k"), time.Unix(1, 0))
	})
}
