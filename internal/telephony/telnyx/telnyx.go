package telnyx

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	DefaultBase = "https://api.telnyx.com"
	maxSkew     = 5 * time.Minute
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

func (p *Provider) Kind() string { return "telnyx" }

func (p *Provider) do(ctx context.Context, cred telephony.Credentials, method, path string, in, out any) error {
	if cred.Secret == "" {
		return telephony.ErrAuth
	}
	var body *bytes.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.base+path, body)
	if err != nil {
		return telephony.ErrInvalid
	}
	req.Header.Set("Authorization", "Bearer "+cred.Secret)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	code, b, err := telephony.Do(ctx, p.client, req)
	if err != nil {
		return err
	}
	if err := telephony.StatusErr(code); err != nil {
		return err
	}
	if out != nil && json.Unmarshal(b, out) != nil {
		return telephony.ErrProvider
	}
	return nil
}

func (p *Provider) Numbers(ctx context.Context, cred telephony.Credentials) ([]telephony.Number, error) {
	var out struct {
		Data []struct {
			ID                 string `json:"id"`
			PhoneNumber        string `json:"phone_number"`
			MessagingProfileID string `json:"messaging_profile_id"`
			ConnectionID       string `json:"connection_id"`
		} `json:"data"`
	}
	if err := p.do(ctx, cred, http.MethodGet, "/v2/phone_numbers?page%5Bsize%5D=250", nil, &out); err != nil {
		return nil, err
	}
	nums := make([]telephony.Number, 0, len(out.Data))
	for _, n := range out.Data {
		num := telephony.Normalize(n.PhoneNumber)
		if num == "" || len(nums) == 200 {
			continue
		}
		var caps []telephony.Capability
		if n.MessagingProfileID != "" {
			caps = append(caps, telephony.CapSMS)
		}
		if n.ConnectionID != "" {
			caps = append(caps, telephony.CapVoice)
		}
		nums = append(nums, telephony.Number{Number: num, RemoteID: textcap.Line(n.ID, 64), Caps: caps})
	}
	return nums, nil
}

func (p *Provider) Send(ctx context.Context, cred telephony.Credentials, from, to, text string) (telephony.Message, error) {
	to, from = telephony.Normalize(to), telephony.Normalize(from)
	if !strings.HasPrefix(to, "+") || from == "" || text == "" || len([]rune(text)) > telephony.MaxText {
		return telephony.Message{}, telephony.ErrInvalid
	}
	var out struct {
		Data struct {
			ID   string  `json:"id"`
			Cost *amount `json:"cost"`
		} `json:"data"`
	}
	if err := p.do(ctx, cred, http.MethodPost, "/v2/messages", map[string]string{"from": from, "to": to, "text": text}, &out); err != nil {
		return telephony.Message{}, err
	}
	m := telephony.Message{RemoteID: textcap.Line(out.Data.ID, 64), From: from, To: to, Text: text, At: time.Now(), Direction: telephony.Out}
	m.Cost, _ = cost(out.Data.Cost)
	return m, nil
}

type amount struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

func cost(a *amount) (telephony.Money, bool) {
	if a == nil {
		return telephony.Money{}, false
	}
	c, ok := telephony.ParseMoney(a.Amount, a.Currency)
	if !ok || c.Currency == "" {
		return telephony.Money{}, false
	}
	return c.Abs(), true
}

func (p *Provider) Price(ctx context.Context, cred telephony.Credentials, remoteID string) (telephony.Money, bool, error) {
	if !validID(remoteID) {
		return telephony.Money{}, false, telephony.ErrInvalid
	}
	var out struct {
		Data struct {
			Cost *amount `json:"cost"`
		} `json:"data"`
	}
	if err := p.do(ctx, cred, http.MethodGet, "/v2/messages/"+remoteID, nil, &out); err != nil {
		return telephony.Money{}, false, err
	}
	c, ok := cost(out.Data.Cost)
	return c, ok, nil
}

func (p *Provider) Balance(ctx context.Context, cred telephony.Credentials, _ time.Time) (telephony.Balance, error) {
	var out struct {
		Data struct {
			Balance  string `json:"balance"`
			Currency string `json:"currency"`
		} `json:"data"`
	}
	if err := p.do(ctx, cred, http.MethodGet, "/v2/balance", nil, &out); err != nil {
		return telephony.Balance{}, err
	}
	b, ok := telephony.ParseMoney(out.Data.Balance, out.Data.Currency)
	if !ok {
		return telephony.Balance{}, telephony.ErrProvider
	}
	return telephony.Balance{Balance: b}, nil
}

func validID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && r != '-' {
			return false
		}
	}
	return true
}

func (p *Provider) Release(ctx context.Context, cred telephony.Credentials, n telephony.Number) error {
	if !strings.HasPrefix(telephony.Normalize(n.Number), "+") || !validID(n.RemoteID) {
		return telephony.ErrInvalid
	}
	return p.do(ctx, cred, http.MethodDelete, "/v2/phone_numbers/"+n.RemoteID, nil, nil)
}

type event struct {
	Data struct {
		EventType string `json:"event_type"`
		ID        string `json:"id"`
		Payload   struct {
			ID   string `json:"id"`
			Text string `json:"text"`
			From struct {
				PhoneNumber string `json:"phone_number"`
			} `json:"from"`
			To []struct {
				PhoneNumber string `json:"phone_number"`
			} `json:"to"`
			ReceivedAt string `json:"received_at"`
		} `json:"payload"`
	} `json:"data"`
}

func Verify(publicKey string, header http.Header, body []byte, now time.Time) bool {
	pub, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(header.Get("Telnyx-Signature-Ed25519"))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return false
	}
	tsS := header.Get("Telnyx-Timestamp")
	ts, err := strconv.ParseInt(tsS, 10, 64)
	if err != nil {
		return false
	}
	if d := now.Sub(time.Unix(ts, 0)); d > maxSkew || d < -maxSkew {
		return false
	}
	msg := make([]byte, 0, len(tsS)+1+len(body))
	msg = append(append(append(msg, tsS...), '|'), body...)
	return ed25519.Verify(pub, msg, sig)
}

func (p *Provider) Webhook(_ context.Context, cred telephony.Credentials, req telephony.Request, now time.Time) ([]telephony.Event, telephony.Reply, error) {
	if req.Method != http.MethodPost || len(req.Body) > 256<<10 {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	if !Verify(cred.Key, req.Header, req.Body, now) {
		return nil, telephony.Reply{}, telephony.ErrSignature
	}
	reply := telephony.Reply{Status: http.StatusOK, ContentType: "application/json", Body: []byte("{}")}
	var ev event
	if err := json.Unmarshal(req.Body, &ev); err != nil {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	if ev.Data.EventType != "message.received" {
		return nil, reply, nil
	}
	pl := ev.Data.Payload
	from := telephony.Normalize(pl.From.PhoneNumber)
	to := ""
	if len(pl.To) > 0 {
		to = telephony.Normalize(pl.To[0].PhoneNumber)
	}
	id := textcap.Line(pl.ID, 64)
	if from == "" || to == "" || id == "" {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	at := now
	if t, err := time.Parse(time.RFC3339Nano, pl.ReceivedAt); err == nil && t.Before(now.Add(maxSkew)) {
		at = t
	}
	msg := &telephony.Message{RemoteID: id, From: from, To: to, Text: textcap.Clean(pl.Text, telephony.MaxText), At: at, Direction: telephony.In}
	return []telephony.Event{{Message: msg}}, reply, nil
}
