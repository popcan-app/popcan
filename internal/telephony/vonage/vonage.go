package vonage

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	DefaultBase = "https://rest.nexmo.com"
	maxSkew     = 5 * time.Minute
	maxBody     = 64 << 10
	maxParams   = 64
	pageSize    = 100
	maxPages    = 2
	Currency    = "EUR"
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

func (p *Provider) Kind() string { return "vonage" }

func authed(cred telephony.Credentials, v url.Values) (url.Values, error) {
	if cred.Account == "" || cred.Secret == "" {
		return nil, telephony.ErrAuth
	}
	if v == nil {
		v = url.Values{}
	}
	v.Set("api_key", cred.Account)
	v.Set("api_secret", cred.Secret)
	return v, nil
}

func (p *Provider) do(ctx context.Context, cred telephony.Credentials, method, path string, params url.Values, out any) error {
	params, err := authed(cred, params)
	if err != nil {
		return err
	}
	var req *http.Request
	if method == http.MethodGet {
		req, err = http.NewRequestWithContext(ctx, method, p.base+path+"?"+params.Encode(), nil)
	} else {
		req, err = http.NewRequestWithContext(ctx, method, p.base+path, strings.NewReader(params.Encode()))
		if req != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	}
	if err != nil {
		return telephony.ErrInvalid
	}
	req.Header.Set("Accept", "application/json")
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

func (p *Provider) Numbers(ctx context.Context, cred telephony.Credentials) ([]telephony.Number, error) {
	var nums []telephony.Number
	for page := 1; page <= maxPages; page++ {
		var out struct {
			Count   int `json:"count"`
			Numbers []struct {
				Country  string   `json:"country"`
				MSISDN   string   `json:"msisdn"`
				Features []string `json:"features"`
			} `json:"numbers"`
		}
		q := url.Values{"size": {strconv.Itoa(pageSize)}, "index": {strconv.Itoa(page)}}
		if err := p.do(ctx, cred, http.MethodGet, "/account/numbers", q, &out); err != nil {
			return nil, err
		}
		for _, n := range out.Numbers {
			num := telephony.Normalize(n.MSISDN)
			if !strings.HasPrefix(num, "+") && len(num) > 6 {
				num = telephony.Normalize("+" + n.MSISDN)
			}
			if num == "" || len(nums) == 200 {
				continue
			}
			var caps []telephony.Capability
			if slices.Contains(n.Features, "SMS") {
				caps = append(caps, telephony.CapSMS)
			}
			if slices.Contains(n.Features, "VOICE") {
				caps = append(caps, telephony.CapVoice)
			}
			nums = append(nums, telephony.Number{Number: num, RemoteID: country(n.Country), Caps: caps})
		}
		if len(out.Numbers) < pageSize || page*pageSize >= out.Count {
			break
		}
	}
	return nums, nil
}

func country(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) != 2 || s[0] < 'A' || s[0] > 'Z' || s[1] < 'A' || s[1] > 'Z' {
		return ""
	}
	return s
}

func sendErr(status string) error {
	switch status {
	case "0":
		return nil
	case "4", "8", "9":
		return telephony.ErrAuth
	case "1", "5":
		return telephony.ErrProvider
	}
	return telephony.ErrRejected
}

func (p *Provider) Send(ctx context.Context, cred telephony.Credentials, from, to, text string) (telephony.Message, error) {
	to, from = telephony.Normalize(to), telephony.Normalize(from)
	if !strings.HasPrefix(to, "+") || from == "" || text == "" || len([]rune(text)) > telephony.MaxText {
		return telephony.Message{}, telephony.ErrInvalid
	}
	var out struct {
		Messages []struct {
			Status    string `json:"status"`
			MessageID string `json:"message-id"`
			Price     string `json:"message-price"`
		} `json:"messages"`
	}
	form := url.Values{"from": {strings.TrimPrefix(from, "+")}, "to": {strings.TrimPrefix(to, "+")}, "text": {text}, "type": {"unicode"}}
	if err := p.do(ctx, cred, http.MethodPost, "/sms/json", form, &out); err != nil {
		return telephony.Message{}, err
	}
	if len(out.Messages) == 0 {
		return telephony.Message{}, telephony.ErrProvider
	}
	m := telephony.Message{From: from, To: to, Text: text, At: time.Now(), Direction: telephony.Out, Cost: telephony.Money{Currency: Currency}}
	var failed error
	sent := 0
	for _, part := range out.Messages {
		if err := sendErr(part.Status); err != nil {
			failed = cmp.Or(failed, err)
			continue
		}
		sent++
		if m.RemoteID == "" {
			m.RemoteID = textcap.Line(part.MessageID, 64)
		}
		if c, ok := telephony.ParseMoney(part.Price, Currency); ok {
			m.Cost.Micros += c.Abs().Micros
		}
	}
	switch {
	case failed == nil:
		return m, nil
	case sent == 0:
		return telephony.Message{}, failed
	}
	return m, errors.Join(telephony.ErrPartial, failed)
}

func (p *Provider) Balance(ctx context.Context, cred telephony.Credentials, _ time.Time) (telephony.Balance, error) {
	var out struct {
		Value telephony.Amount `json:"value"`
	}
	if err := p.do(ctx, cred, http.MethodGet, "/account/get-balance", nil, &out); err != nil {
		return telephony.Balance{}, err
	}
	b, ok := telephony.ParseMoney(string(out.Value), Currency)
	if !ok {
		return telephony.Balance{}, telephony.ErrProvider
	}
	return telephony.Balance{Balance: b}, nil
}

func (p *Provider) Release(ctx context.Context, cred telephony.Credentials, n telephony.Number) error {
	num := telephony.Normalize(n.Number)
	c := country(n.RemoteID)
	if !strings.HasPrefix(num, "+") || c == "" {
		return telephony.ErrInvalid
	}
	var out struct {
		Code string `json:"error-code"`
	}
	if err := p.do(ctx, cred, http.MethodPost, "/number/cancel", url.Values{"country": {c}, "msisdn": {strings.TrimPrefix(num, "+")}}, &out); err != nil {
		return err
	}
	switch out.Code {
	case "200":
		return nil
	case "401":
		return telephony.ErrAuth
	}
	return telephony.ErrRejected
}

func Signature(secret string, params map[string]string) string {
	return hex.EncodeToString(sign(sha256.New, secret, params))
}

func sign(h func() hash.Hash, secret string, params map[string]string) []byte {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k != "sig" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	m := hmac.New(h, []byte(secret))
	r := strings.NewReplacer("&", "_", "=", "_")
	for _, k := range keys {
		m.Write([]byte("&" + k + "=" + r.Replace(params[k])))
	}
	return m.Sum(nil)
}

func params(req telephony.Request) (map[string]string, error) {
	var vals url.Values
	switch req.Method {
	case http.MethodGet:
		u, err := url.Parse(req.URL)
		if err != nil {
			return nil, telephony.ErrMalformed
		}
		vals, err = url.ParseQuery(u.RawQuery)
		if err != nil {
			return nil, telephony.ErrMalformed
		}
	case http.MethodPost:
		ct, _, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
		if ct == "application/json" {
			var raw map[string]any
			if json.Unmarshal(req.Body, &raw) != nil || len(raw) > maxParams {
				return nil, telephony.ErrMalformed
			}
			out := make(map[string]string, len(raw))
			for k, v := range raw {
				switch x := v.(type) {
				case string:
					out[k] = x
				case bool:
					out[k] = strconv.FormatBool(x)
				case float64:
					out[k] = strconv.FormatFloat(x, 'f', -1, 64)
				default:
					return nil, telephony.ErrMalformed
				}
			}
			return out, nil
		}
		var err error
		vals, err = url.ParseQuery(string(req.Body))
		if err != nil {
			return nil, telephony.ErrMalformed
		}
	default:
		return nil, telephony.ErrMalformed
	}
	if len(vals) > maxParams {
		return nil, telephony.ErrMalformed
	}
	out := make(map[string]string, len(vals))
	for k, v := range vals {
		if len(v) != 1 {
			return nil, telephony.ErrMalformed
		}
		out[k] = v[0]
	}
	return out, nil
}

func verify(cred telephony.Credentials, ps map[string]string, now time.Time) error {
	sig := strings.ToLower(ps["sig"])
	if cred.Key == "" || sig == "" {
		return telephony.ErrSignature
	}
	var h func() hash.Hash
	switch len(sig) {
	case sha256.Size * 2:
		h = sha256.New
	case sha512.Size * 2:
		h = sha512.New
	default:
		return telephony.ErrSignature
	}
	got, err := hex.DecodeString(sig)
	if err != nil || !hmac.Equal(got, sign(h, cred.Key, ps)) {
		return telephony.ErrSignature
	}
	ts, err := strconv.ParseInt(ps["timestamp"], 10, 64)
	if err != nil {
		return telephony.ErrSignature
	}
	if d := now.Sub(time.Unix(ts, 0)); d > maxSkew || d < -maxSkew {
		return telephony.ErrSignature
	}
	if k := ps["api-key"]; k != "" && k != cred.Account {
		return telephony.ErrSignature
	}
	return nil
}

func (p *Provider) Webhook(_ context.Context, cred telephony.Credentials, req telephony.Request, now time.Time) ([]telephony.Event, telephony.Reply, error) {
	if len(req.Body) > maxBody || len(req.URL) > maxBody {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	ps, err := params(req)
	if err != nil {
		return nil, telephony.Reply{}, err
	}
	if err := verify(cred, ps, now); err != nil {
		return nil, telephony.Reply{}, err
	}
	reply := telephony.Reply{Status: http.StatusOK, ContentType: "text/plain; charset=utf-8"}
	id := textcap.Line(ps["messageId"], 64)
	if t := ps["type"]; id == "" || (t != "text" && t != "unicode") {
		return nil, reply, nil
	}
	from := telephony.Normalize(ps["msisdn"])
	if !strings.HasPrefix(from, "+") && len(from) > 6 {
		from = telephony.Normalize("+" + ps["msisdn"])
	}
	to := telephony.Normalize("+" + strings.TrimPrefix(ps["to"], "+"))
	if from == "" || to == "" {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	msg := &telephony.Message{RemoteID: id, From: from, To: to, Text: textcap.Clean(ps["text"], telephony.MaxText), At: now, Direction: telephony.In}
	return []telephony.Event{{Message: msg}}, reply, nil
}
