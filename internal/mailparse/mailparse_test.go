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
	"slices"
	"strconv"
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

func TestMailjetAndBrevo(t *testing.T) {
	mj := `{"Sender":"bounce@mj.example.net","Recipient":"greenleaf.k7q2@alias.example","From":"Shop <no-reply@shop.example.com>","Subject":"Your code","Headers":{"Message-ID":"<mj1@shop.example.com>","To":["greenleaf.k7q2@alias.example"],"X-Evil":"a\r\nBcc: x@example.net"},"Text-part":"Code 739204","Html-part":"<p>Code 739204</p><img src=\"https://img.example.com/logo.png\">"}`
	raw, err := Mailjet(Hook{ContentType: "application/json", Body: []byte(mj)})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Parse(raw)
	if err != nil || m.From.Addr != "no-reply@shop.example.com" || m.MessageID != "mj1@shop.example.com" || m.Text != "Code 739204" {
		t.Fatalf("mailjet: %v %+v", err, m)
	}
	if len(m.DeliveredTo) != 1 || m.DeliveredTo[0].Addr != "greenleaf.k7q2@alias.example" || strings.Contains(string(raw), "Bcc:") {
		t.Fatalf("mailjet envelope: %+v %q", m.DeliveredTo, raw)
	}
	for _, bad := range []string{`{}`, `[`, `{"Headers":{"From":5}}`, `{"Text-part":"x"}`} {
		if _, err := Mailjet(Hook{Body: []byte(bad)}); !errors.Is(err, ErrMalformed) {
			t.Errorf("mailjet %s: %v", bad, err)
		}
	}
	br := `{"items":[{"MessageId":"<b1@shop.example.com>","From":{"Name":"Shop\r\nBcc: x@example.net","Address":"news@shop.example.com"},"To":[{"Name":null,"Address":"me@example.com"}],"Subject":"One","RawTextBody":"first"},{"From":{"Address":""}},{"MessageId":"<b2@shop.example.com>","From":{"Address":"b@example.org"},"Subject":"Two","RawHtmlBody":"<p>second</p>"}]}`
	raws, err := Brevo(Hook{ContentType: "application/json", Body: []byte(br)})
	if err != nil || len(raws) != 2 {
		t.Fatalf("brevo: %d %v", len(raws), err)
	}
	m1, _ := Parse(raws[0])
	m2, _ := Parse(raws[1])
	if m1.MessageID != "b1@shop.example.com" || m1.To[0].Addr != "me@example.com" || m2.Text != "second" || strings.Contains(string(raws[0]), "\r\nBcc:") {
		t.Fatalf("brevo parsed %+v %+v", m1, m2)
	}
	var many strings.Builder
	many.WriteString(`{"items":[`)
	for i := range 50 {
		if i > 0 {
			many.WriteString(",")
		}
		many.WriteString(`{"From":{"Address":"a@example.com"},"RawTextBody":"x"}`)
	}
	many.WriteString(`]}`)
	if raws, _ := Brevo(Hook{Body: []byte(many.String())}); len(raws) != maxBatch {
		t.Fatalf("brevo batch cap: %d", len(raws))
	}
	for _, bad := range []string{`{}`, `{"items":[]}`, `{"items":[{"From":{}}]}`, `nope`} {
		if _, err := Brevo(Hook{Body: []byte(bad)}); !errors.Is(err, ErrMalformed) {
			t.Errorf("brevo %s: %v", bad, err)
		}
	}
	if _, err := Brevo(Hook{Body: make([]byte, MaxRaw+maxField+1)}); !errors.Is(err, ErrTooLarge) {
		t.Fatal("brevo oversize")
	}
}

func TestImages(t *testing.T) {
	src := `<img src="https://img.example.com/a.png"><img src="javascript:alert(1)"><img src="data:image/png;base64,AA"><img src="http://user:pw@img.example.com/x"><img width="1" height="1" src="https://t.example.net/pixel.gif"><IMG SRC="https://img.example.com/a.png#x"><img src="//cdn.example.com/b.png"><img src="http://img.example.org/c.jpg">`
	got := HTMLImages(src)
	if strings.Join(got, " ") != "https://img.example.com/a.png http://img.example.org/c.jpg" {
		t.Fatalf("images %v", got)
	}
	var many strings.Builder
	for i := range 100 {
		many.WriteString(`<img src="https://img.example.com/` + strings.Repeat("x", i+1) + `.png">`)
	}
	if len(HTMLImages(many.String())) != MaxImages {
		t.Fatal("image cap")
	}
	m, _ := Parse([]byte("From: a@example.com\r\nX-Original-To: alias@alias.example\r\nContent-Type: text/html\r\n\r\n<p>hi</p><img src=\"https://img.example.com/a.png\">"))
	if len(m.Images) != 1 || len(m.DeliveredTo) != 1 {
		t.Fatalf("parsed %+v", m)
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
	f.Add("application/json", []byte(`{"items":[{"From":{"Address":"a@example.com"}}]}`))
	f.Add("application/json", []byte(`{"Sender":"a@example.com","Headers":{"To":["b@example.com"]}}`))
	f.Add("multipart/form-data; boundary=b", []byte("--b\r\nContent-Disposition: form-data; name=\"email\"\r\n\r\nx\r\n--b--"))
	f.Fuzz(func(t *testing.T, ct string, b []byte) {
		h := Hook{ContentType: ct, Body: b}
		_, _ = Postmark(h)
		_, _ = SendGrid(h)
		_, _ = Mailgun(h, []byte("k"), time.Unix(1, 0))
		_, _ = Mailjet(h)
		if raws, err := Brevo(h); err == nil && len(raws) > maxBatch {
			t.Fatal("brevo over batch cap")
		}
	})
}

func FuzzImages(f *testing.F) {
	f.Add(`<img src="https://img.example.com/a.png">`)
	f.Add(`<img width=1 src=x><img src="http://[::1]:80/">`)
	f.Fuzz(func(t *testing.T, s string) {
		got := HTMLImages(s)
		if len(got) > MaxImages {
			t.Fatal("over cap")
		}
		for _, u := range got {
			if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
				t.Fatalf("scheme %q", u)
			}
		}
	})
}
