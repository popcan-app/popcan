package mailparse

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"strings"
	"time"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset"
	"github.com/emersion/go-message/mail"

	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrTooLarge  = errors.New("mailparse: message too large")
	ErrMalformed = errors.New("mailparse: malformed message")
)

const (
	MaxRaw      = 8 << 20
	MaxText     = 64 << 10
	maxParts    = 64
	maxPartRead = 2 << 20
	maxAddrs    = 50
	maxRefs     = 30
)

type Address struct {
	Name string
	Addr string
}

type Message struct {
	MessageID   string
	References  []string
	From        Address
	ReplyTo     []Address
	To          []Address
	Cc          []Address
	Subject     string
	Date        time.Time
	DeliveredTo []Address
	Text        string
	Links       []Link
	Attachments int
}

func Parse(raw []byte) (Message, error) { return parse(raw, false) }

// ParseShown takes the text from the HTML part, as a reader of mail shows it, and from the plain one only without words there.
func ParseShown(raw []byte) (Message, error) { return parse(raw, true) }

func parse(raw []byte, shown bool) (Message, error) {
	if len(raw) > MaxRaw {
		return Message{}, ErrTooLarge
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return Message{}, ErrMalformed
	}
	r, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil && !message.IsUnknownCharset(err) && !message.IsUnknownEncoding(err) {
		return Message{}, ErrMalformed
	}
	if r == nil {
		return Message{}, ErrMalformed
	}
	defer func() { _ = r.Close() }()
	m := Message{
		MessageID:  firstID(r.Header.Get("Message-Id")),
		References: idList(r.Header.Get("References")),
		Subject:    textcap.Line(decodeWord(r.Header.Get("Subject")), 1000),
	}
	m.From = first(addrs(r.Header, "From"))
	m.ReplyTo = addrs(r.Header, "Reply-To")
	m.To = addrs(r.Header, "To")
	m.Cc = addrs(r.Header, "Cc")
	m.DeliveredTo = append(addrs(r.Header, "Delivered-To"), addrs(r.Header, "X-Original-To")...)
	if d, err := r.Header.Date(); err == nil && !d.IsZero() {
		m.Date = d
	}
	var plain, html string
	for range maxParts {
		p, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if message.IsUnknownCharset(err) || message.IsUnknownEncoding(err) {
				continue
			}
			break
		}
		switch h := p.Header.(type) {
		case *mail.InlineHeader:
			ct, _, _ := h.ContentType()
			b, _ := io.ReadAll(io.LimitReader(p.Body, maxPartRead))
			switch {
			case ct == "text/plain" && plain == "":
				plain = string(b)
			case ct == "text/html" && html == "":
				html = string(b)
			}
		case *mail.AttachmentHeader:
			m.Attachments++
		}
	}
	if html != "" {
		m.Links = HTMLLinks(html)
	}
	if shown {
		m.Text = textcap.Clean(HTMLText(html), MaxText)
	}
	switch {
	case m.Text != "":
	case strings.TrimSpace(plain) != "":
		m.Text = textcap.Clean(normalizeNewlines(plain), MaxText)
	case html != "":
		m.Text = textcap.Clean(HTMLText(html), MaxText)
	}
	return m, nil
}

func normalizeNewlines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

var wordDecoder = &mime.WordDecoder{CharsetReader: func(charset string, input io.Reader) (io.Reader, error) {
	return message.CharsetReader(charset, input)
}}

func decodeWord(s string) string {
	if d, err := wordDecoder.DecodeHeader(s); err == nil {
		return d
	}
	return s
}

func addrs(h mail.Header, key string) []Address {
	list, err := h.AddressList(key)
	if err != nil {
		v := textcap.Line(h.Get(key), 320)
		if v == "" {
			return nil
		}
		return []Address{{Addr: v}}
	}
	out := make([]Address, 0, min(len(list), maxAddrs))
	for _, a := range list {
		if len(out) == maxAddrs {
			break
		}
		out = append(out, Address{Name: textcap.Line(a.Name, 200), Addr: textcap.Line(strings.ToLower(a.Address), 320)})
	}
	return out
}

func first(a []Address) Address {
	if len(a) == 0 {
		return Address{}
	}
	return a[0]
}

func firstID(s string) string {
	ids := idList(s)
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

func idList(s string) []string {
	var out []string
	for len(out) < maxRefs {
		i := strings.IndexByte(s, '<')
		if i < 0 {
			break
		}
		j := strings.IndexByte(s[i:], '>')
		if j < 0 {
			break
		}
		id := s[i+1 : i+j]
		s = s[i+j+1:]
		if id != "" && len(id) <= 500 && textcap.Valid(id, 500) && !strings.ContainsAny(id, " \t\r\n<>") {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		if f := strings.TrimSpace(s); f != "" && len(f) <= 500 && !strings.ContainsAny(f, " \t\r\n<>") && textcap.Valid(f, 500) {
			out = append(out, f)
		}
	}
	return out
}
