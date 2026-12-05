package mailparse

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/textcap"
)

var ErrSignature = errors.New("mailparse: bad signature")

const (
	maxFormParts = 128
	maxField     = 256 << 10
	mailgunSkew  = 15 * time.Minute
)

type Hook struct {
	ContentType string
	Body        []byte
}

type fields map[string]string

func form(h Hook) (fields, error) {
	if len(h.Body) > MaxRaw+maxField {
		return nil, ErrTooLarge
	}
	mt, params, err := mime.ParseMediaType(h.ContentType)
	if err != nil {
		return nil, ErrMalformed
	}
	out := fields{}
	switch mt {
	case "application/x-www-form-urlencoded":
		v, err := url.ParseQuery(string(h.Body))
		if err != nil {
			return nil, ErrMalformed
		}
		for k, vs := range v {
			if len(vs) > 0 && len(out) < maxFormParts {
				out[k] = vs[0]
			}
		}
	case "multipart/form-data":
		mr := multipart.NewReader(bytes.NewReader(h.Body), params["boundary"])
		for range maxFormParts {
			p, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, ErrMalformed
			}
			name := p.FormName()
			limit := int64(maxField)
			if name == "body-mime" || name == "email" {
				limit = MaxRaw + 1
			}
			if p.FileName() != "" || name == "" {
				continue
			}
			b, err := io.ReadAll(io.LimitReader(p, limit))
			if err != nil {
				return nil, ErrMalformed
			}
			if int64(len(b)) >= limit {
				return nil, ErrTooLarge
			}
			if _, ok := out[name]; !ok {
				out[name] = string(b)
			}
		}
	default:
		return nil, ErrMalformed
	}
	return out, nil
}

func Raw(h Hook) ([]byte, error) {
	if len(h.Body) > MaxRaw {
		return nil, ErrTooLarge
	}
	if len(bytes.TrimSpace(h.Body)) == 0 {
		return nil, ErrMalformed
	}
	return h.Body, nil
}

func SendGrid(h Hook) ([]byte, error) {
	f, err := form(h)
	if err != nil {
		return nil, err
	}
	if raw := f["email"]; raw != "" {
		return []byte(raw), nil
	}
	return nil, ErrMalformed
}

func MailgunVerify(f map[string]string, key []byte, now time.Time) error {
	ts, err := strconv.ParseInt(f["timestamp"], 10, 64)
	if err != nil || len(key) == 0 {
		return ErrSignature
	}
	if d := now.Sub(time.Unix(ts, 0)); d > mailgunSkew || d < -mailgunSkew {
		return ErrSignature
	}
	sig, err := hex.DecodeString(f["signature"])
	if err != nil {
		return ErrSignature
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte(f["timestamp"] + f["token"]))
	if !hmac.Equal(m.Sum(nil), sig) {
		return ErrSignature
	}
	return nil
}

func Mailgun(h Hook, key []byte, now time.Time) ([]byte, error) {
	f, err := form(h)
	if err != nil {
		return nil, err
	}
	if err := MailgunVerify(f, key, now); err != nil {
		return nil, err
	}
	if raw := f["body-mime"]; raw != "" {
		return []byte(raw), nil
	}
	hdr := map[string]string{}
	var pairs [][2]string
	if json.Unmarshal([]byte(f["message-headers"]), &pairs) == nil {
		for _, p := range pairs {
			k := strings.ToLower(p[0])
			if _, ok := hdr[k]; !ok {
				hdr[k] = p[1]
			}
		}
	}
	pick := func(formKey, header string) string {
		if v := f[formKey]; v != "" {
			return v
		}
		return hdr[header]
	}
	return Synthesize(Synth{
		From:       pick("from", "from"),
		To:         pick("To", "to"),
		Subject:    pick("subject", "subject"),
		MessageID:  pick("Message-Id", "message-id"),
		InReplyTo:  pick("In-Reply-To", "in-reply-to"),
		References: pick("References", "references"),
		Date:       pick("Date", "date"),
		Text:       f["body-plain"],
		HTML:       f["body-html"],
	}), nil
}

type postmarkAddr struct {
	Email string `json:"Email"`
	Name  string `json:"Name"`
}

type postmark struct {
	From      string         `json:"From"`
	FromFull  postmarkAddr   `json:"FromFull"`
	To        string         `json:"To"`
	ToFull    []postmarkAddr `json:"ToFull"`
	Cc        string         `json:"Cc"`
	Subject   string         `json:"Subject"`
	MessageID string         `json:"MessageID"`
	Date      string         `json:"Date"`
	TextBody  string         `json:"TextBody"`
	HTMLBody  string         `json:"HtmlBody"`
	RawEmail  string         `json:"RawEmail"`
	Headers   []struct {
		Name  string `json:"Name"`
		Value string `json:"Value"`
	} `json:"Headers"`
}

func Postmark(h Hook) ([]byte, error) {
	if len(h.Body) > MaxRaw+maxField {
		return nil, ErrTooLarge
	}
	var p postmark
	if err := json.Unmarshal(h.Body, &p); err != nil {
		return nil, ErrMalformed
	}
	if p.RawEmail != "" {
		if len(p.RawEmail) > MaxRaw {
			return nil, ErrTooLarge
		}
		return []byte(p.RawEmail), nil
	}
	if p.From == "" && p.FromFull.Email == "" {
		return nil, ErrMalformed
	}
	s := Synth{From: p.From, To: p.To, Cc: p.Cc, Subject: p.Subject, Date: p.Date, Text: p.TextBody, HTML: p.HTMLBody}
	if p.FromFull.Email != "" {
		s.From = formatAddr(p.FromFull.Name, p.FromFull.Email)
	}
	for _, hd := range p.Headers {
		switch strings.ToLower(hd.Name) {
		case "message-id":
			s.MessageID = hd.Value
		case "in-reply-to":
			s.InReplyTo = hd.Value
		case "references":
			s.References = hd.Value
		}
	}
	if s.MessageID == "" && p.MessageID != "" {
		s.MessageID = "<" + p.MessageID + ">"
	}
	return Synthesize(s), nil
}

type Synth struct {
	From, To, Cc, DeliveredTo, Subject, MessageID, InReplyTo, References, Date, Text, HTML string
}

func formatAddr(name, addr string) string {
	if name == "" {
		return addr
	}
	return mime.QEncoding.Encode("utf-8", textcap.Line(name, 200)) + " <" + textcap.Line(addr, 320) + ">"
}

func Synthesize(s Synth) []byte {
	var b bytes.Buffer
	line := func(k, v string) {
		v = textcap.Line(v, 4000)
		if v != "" {
			b.WriteString(k + ": " + v + "\r\n")
		}
	}
	line("From", s.From)
	line("To", s.To)
	line("Cc", s.Cc)
	line("Delivered-To", s.DeliveredTo)
	line("Subject", mime.QEncoding.Encode("utf-8", textcap.Line(s.Subject, 1000)))
	line("Message-Id", s.MessageID)
	line("In-Reply-To", s.InReplyTo)
	line("References", s.References)
	line("Date", s.Date)
	b.WriteString("MIME-Version: 1.0\r\n")
	text, ct := s.Text, "text/plain"
	if strings.TrimSpace(text) == "" && s.HTML != "" {
		text, ct = s.HTML, "text/html"
	}
	b.WriteString("Content-Type: " + ct + "; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(strings.ToValidUTF8(text, "�"))
	return b.Bytes()
}

const maxBatch = 20

func headerValue(raw json.RawMessage) string {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return one
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil && len(many) > 0 {
		return many[0]
	}
	return ""
}

func headerMap(in map[string]json.RawMessage) map[string]string {
	out := make(map[string]string, min(len(in), 64))
	for k, v := range in {
		if len(out) >= 64 {
			break
		}
		lk := strings.ToLower(k)
		switch lk {
		case "message-id", "in-reply-to", "references", "date", "to", "cc", "from", "subject":
			out[lk] = headerValue(v)
		}
	}
	return out
}

type mailjet struct {
	Sender    string                     `json:"Sender"`
	Recipient string                     `json:"Recipient"`
	From      string                     `json:"From"`
	Subject   string                     `json:"Subject"`
	Headers   map[string]json.RawMessage `json:"Headers"`
	Text      string                     `json:"Text-part"`
	HTML      string                     `json:"Html-part"`
}

func Mailjet(h Hook) ([]byte, error) {
	if len(h.Body) > MaxRaw+maxField {
		return nil, ErrTooLarge
	}
	var p mailjet
	if err := json.Unmarshal(h.Body, &p); err != nil {
		return nil, ErrMalformed
	}
	hdr := headerMap(p.Headers)
	from := p.From
	if from == "" {
		from = hdr["from"]
	}
	if from == "" {
		from = p.Sender
	}
	if from == "" {
		return nil, ErrMalformed
	}
	subject := p.Subject
	if subject == "" {
		subject = hdr["subject"]
	}
	return Synthesize(Synth{
		From: from, To: hdr["to"], Cc: hdr["cc"], DeliveredTo: p.Recipient, Subject: decodeWord(subject),
		MessageID: hdr["message-id"], InReplyTo: hdr["in-reply-to"], References: hdr["references"], Date: hdr["date"],
		Text: p.Text, HTML: p.HTML,
	}), nil
}

type brevoAddr struct {
	Name    string `json:"Name"`
	Address string `json:"Address"`
}

type brevoItem struct {
	MessageID  string                     `json:"MessageId"`
	InReplyTo  string                     `json:"InReplyTo"`
	From       brevoAddr                  `json:"From"`
	To         []brevoAddr                `json:"To"`
	Cc         []brevoAddr                `json:"Cc"`
	SentAtDate string                     `json:"SentAtDate"`
	Subject    string                     `json:"Subject"`
	Text       string                     `json:"RawTextBody"`
	HTML       string                     `json:"RawHtmlBody"`
	Headers    map[string]json.RawMessage `json:"Headers"`
}

func joinAddrs(in []brevoAddr) string {
	parts := make([]string, 0, min(len(in), maxAddrs))
	for _, a := range in {
		if len(parts) == maxAddrs {
			break
		}
		if a.Address != "" {
			parts = append(parts, formatAddr(a.Name, a.Address))
		}
	}
	return strings.Join(parts, ", ")
}

func Brevo(h Hook) ([][]byte, error) {
	if len(h.Body) > MaxRaw+maxField {
		return nil, ErrTooLarge
	}
	var p struct {
		Items []brevoItem `json:"items"`
	}
	if err := json.Unmarshal(h.Body, &p); err != nil || len(p.Items) == 0 {
		return nil, ErrMalformed
	}
	out := make([][]byte, 0, min(len(p.Items), maxBatch))
	for _, it := range p.Items {
		if len(out) == maxBatch {
			break
		}
		if it.From.Address == "" {
			continue
		}
		hdr := headerMap(it.Headers)
		date := it.SentAtDate
		if date == "" {
			date = hdr["date"]
		}
		out = append(out, Synthesize(Synth{
			From: formatAddr(it.From.Name, it.From.Address), To: joinAddrs(it.To), Cc: joinAddrs(it.Cc), Subject: it.Subject,
			MessageID: it.MessageID, InReplyTo: it.InReplyTo, References: hdr["references"], Date: date,
			Text: it.Text, HTML: it.HTML,
		}))
	}
	if len(out) == 0 {
		return nil, ErrMalformed
	}
	return out, nil
}
