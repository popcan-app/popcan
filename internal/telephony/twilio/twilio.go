package twilio

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	DefaultBase = "https://api.twilio.com"
	maxPages    = 5
	emptyTwiML  = `<?xml version="1.0" encoding="UTF-8"?><Response></Response>`
)

type Provider struct {
	base   string
	client *http.Client
}

func New(base string, client *http.Client) *Provider {
	if base == "" {
		base = DefaultBase
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &Provider{base: strings.TrimRight(base, "/"), client: client}
}

func (p *Provider) Kind() string { return "twilio" }

func validSID(s string) bool {
	if len(s) != 34 || !strings.HasPrefix(s, "AC") {
		return false
	}
	for _, r := range s[2:] {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

func (p *Provider) do(ctx context.Context, cred telephony.Credentials, method, pathOrURI string, form url.Values, out any) error {
	if !validSID(cred.Account) || cred.Secret == "" {
		return telephony.ErrAuth
	}
	u := p.base + pathOrURI
	var req *http.Request
	var err error
	if method == http.MethodPost {
		req, err = http.NewRequestWithContext(ctx, method, u, strings.NewReader(form.Encode()))
		if req != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	} else {
		req, err = http.NewRequestWithContext(ctx, method, u, nil)
	}
	if err != nil {
		return telephony.ErrInvalid
	}
	req.SetBasicAuth(cred.Account, cred.Secret)
	code, body, err := telephony.Do(ctx, p.client, req)
	if err != nil {
		return err
	}
	if err := telephony.StatusErr(code); err != nil {
		return err
	}
	if json.Unmarshal(body, out) != nil {
		return telephony.ErrProvider
	}
	return nil
}

func (p *Provider) accountPath(cred telephony.Credentials) string {
	return "/2010-04-01/Accounts/" + cred.Account
}

func (p *Provider) Numbers(ctx context.Context, cred telephony.Credentials) ([]telephony.Number, error) {
	var out struct {
		Numbers []struct {
			SID          string          `json:"sid"`
			PhoneNumber  string          `json:"phone_number"`
			Capabilities map[string]bool `json:"capabilities"`
		} `json:"incoming_phone_numbers"`
	}
	if err := p.do(ctx, cred, http.MethodGet, p.accountPath(cred)+"/IncomingPhoneNumbers.json?PageSize=200", nil, &out); err != nil {
		return nil, err
	}
	nums := make([]telephony.Number, 0, len(out.Numbers))
	for _, n := range out.Numbers {
		num := telephony.Normalize(n.PhoneNumber)
		if num == "" || len(nums) == 200 {
			continue
		}
		var caps []telephony.Capability
		if n.Capabilities["sms"] {
			caps = append(caps, telephony.CapSMS)
		}
		if n.Capabilities["voice"] {
			caps = append(caps, telephony.CapVoice)
		}
		nums = append(nums, telephony.Number{Number: num, RemoteID: textcap.Line(n.SID, 64), Caps: caps})
	}
	return nums, nil
}

type message struct {
	SID       string `json:"sid"`
	From      string `json:"from"`
	To        string `json:"to"`
	Body      string `json:"body"`
	Direction string `json:"direction"`
	DateSent  string `json:"date_sent"`
}

func parseDate(s string, fallback time.Time) time.Time {
	if t, err := time.Parse(time.RFC1123Z, s); err == nil {
		return t
	}
	return fallback
}

func (p *Provider) Send(ctx context.Context, cred telephony.Credentials, from, to, text string) (telephony.Message, error) {
	to = telephony.Normalize(to)
	from = telephony.Normalize(from)
	if !strings.HasPrefix(to, "+") || from == "" || text == "" || len([]rune(text)) > telephony.MaxText {
		return telephony.Message{}, telephony.ErrInvalid
	}
	var out message
	if err := p.do(ctx, cred, http.MethodPost, p.accountPath(cred)+"/Messages.json", url.Values{"From": {from}, "To": {to}, "Body": {text}}, &out); err != nil {
		return telephony.Message{}, err
	}
	return telephony.Message{RemoteID: textcap.Line(out.SID, 64), From: from, To: to, Text: text, At: time.Now(), Direction: telephony.Out}, nil
}

func (p *Provider) Poll(ctx context.Context, cred telephony.Credentials, number string, since time.Time) ([]telephony.Message, error) {
	q := url.Values{"To": {number}, "PageSize": {"100"}, "DateSent>": {since.UTC().Format("2006-01-02")}}
	uri := p.accountPath(cred) + "/Messages.json?" + q.Encode()
	var all []telephony.Message
	for range maxPages {
		var out struct {
			Messages    []message `json:"messages"`
			NextPageURI *string   `json:"next_page_uri"`
		}
		if err := p.do(ctx, cred, http.MethodGet, uri, nil, &out); err != nil {
			return nil, err
		}
		for _, m := range out.Messages {
			if m.Direction != "inbound" || m.SID == "" {
				continue
			}
			at := parseDate(m.DateSent, since)
			if at.Before(since) {
				continue
			}
			all = append(all, telephony.Message{
				RemoteID: textcap.Line(m.SID, 64), From: telephony.Normalize(m.From), To: telephony.Normalize(m.To),
				Text: textcap.Clean(m.Body, telephony.MaxText), At: at, Direction: telephony.In,
			})
		}
		if out.NextPageURI == nil || *out.NextPageURI == "" || !strings.HasPrefix(*out.NextPageURI, "/2010-04-01/Accounts/"+cred.Account+"/") {
			break
		}
		uri = *out.NextPageURI
	}
	slices.SortStableFunc(all, func(a, b telephony.Message) int { return a.At.Compare(b.At) })
	return all, nil
}

func Signature(token, fullURL string, form url.Values) string {
	keys := make([]string, 0, len(form))
	for k := range form {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	b.WriteString(fullURL)
	for _, k := range keys {
		for _, v := range form[k] {
			b.WriteString(k)
			b.WriteString(v)
		}
	}
	m := hmac.New(sha1.New, []byte(token))
	m.Write([]byte(b.String()))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

func (p *Provider) Webhook(_ context.Context, cred telephony.Credentials, req telephony.Request, now time.Time) ([]telephony.Event, telephony.Reply, error) {
	if req.Method != http.MethodPost || len(req.Body) > 64<<10 {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	form, err := url.ParseQuery(string(req.Body))
	if err != nil {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	sig := req.Header.Get("X-Twilio-Signature")
	if cred.Secret == "" || sig == "" || !hmac.Equal([]byte(Signature(cred.Secret, req.URL, form)), []byte(sig)) {
		return nil, telephony.Reply{}, telephony.ErrSignature
	}
	reply := telephony.Reply{Status: http.StatusOK, ContentType: "text/xml", Body: []byte(emptyTwiML)}
	if form.Get("AccountSid") != "" && form.Get("AccountSid") != cred.Account {
		return nil, telephony.Reply{}, telephony.ErrSignature
	}
	sid := textcap.Line(form.Get("MessageSid"), 64)
	if sid == "" {
		return nil, reply, nil
	}
	from, to := telephony.Normalize(form.Get("From")), telephony.Normalize(form.Get("To"))
	if from == "" || to == "" {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	msg := &telephony.Message{RemoteID: sid, From: from, To: to, Text: textcap.Clean(form.Get("Body"), telephony.MaxText), At: now, Direction: telephony.In}
	return []telephony.Event{{Message: msg}}, reply, nil
}
