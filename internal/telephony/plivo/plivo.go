package plivo

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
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
	DefaultBase = "https://api.plivo.com"
	pageSize    = 20
	maxPages    = 10
	maxBody     = 64 << 10
	maxParams   = 64
	maxSigs     = 8
	currency    = "USD"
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

func (p *Provider) Kind() string { return "plivo" }

func validID(s string) bool {
	if len(s) < 10 || len(s) > 40 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

func (p *Provider) do(ctx context.Context, cred telephony.Credentials, method, path string, in, out any) error {
	if !validID(cred.Account) || cred.Secret == "" {
		return telephony.ErrAuth
	}
	var body *bytes.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.base+"/v1/Account/"+cred.Account+path, body)
	if err != nil {
		return telephony.ErrInvalid
	}
	req.SetBasicAuth(cred.Account, cred.Secret)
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

type page struct {
	Meta struct {
		Next *string `json:"next"`
	} `json:"meta"`
}

func (p *Provider) Numbers(ctx context.Context, cred telephony.Credentials) ([]telephony.Number, error) {
	var nums []telephony.Number
	for i := range maxPages {
		var out struct {
			page
			Objects []struct {
				Number       string `json:"number"`
				SMSEnabled   bool   `json:"sms_enabled"`
				VoiceEnabled bool   `json:"voice_enabled"`
			} `json:"objects"`
		}
		q := url.Values{"limit": {strconv.Itoa(pageSize)}, "offset": {strconv.Itoa(i * pageSize)}}
		if err := p.do(ctx, cred, http.MethodGet, "/Number/?"+q.Encode(), nil, &out); err != nil {
			return nil, err
		}
		for _, n := range out.Objects {
			num := telephony.Normalize(n.Number)
			if num == "" || len(nums) == 200 {
				continue
			}
			var caps []telephony.Capability
			if n.SMSEnabled {
				caps = append(caps, telephony.CapSMS)
			}
			if n.VoiceEnabled {
				caps = append(caps, telephony.CapVoice)
			}
			nums = append(nums, telephony.Number{Number: num, RemoteID: strings.TrimPrefix(num, "+"), Caps: caps})
		}
		if out.Meta.Next == nil || *out.Meta.Next == "" || len(out.Objects) < pageSize {
			break
		}
	}
	return nums, nil
}

func (p *Provider) Send(ctx context.Context, cred telephony.Credentials, from, to, text string) (telephony.Message, error) {
	to, from = telephony.Normalize(to), telephony.Normalize(from)
	if !strings.HasPrefix(to, "+") || from == "" || text == "" || len([]rune(text)) > telephony.MaxText {
		return telephony.Message{}, telephony.ErrInvalid
	}
	var out struct {
		UUIDs []string `json:"message_uuid"`
	}
	in := map[string]string{"src": strings.TrimPrefix(from, "+"), "dst": strings.TrimPrefix(to, "+"), "text": text}
	if err := p.do(ctx, cred, http.MethodPost, "/Message/", in, &out); err != nil {
		return telephony.Message{}, err
	}
	m := telephony.Message{From: from, To: to, Text: text, At: time.Now(), Direction: telephony.Out}
	if len(out.UUIDs) > 0 {
		m.RemoteID = textcap.Line(out.UUIDs[0], 64)
	}
	return m, nil
}

func validUUID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && r != '-' {
			return false
		}
	}
	return true
}

func (p *Provider) Price(ctx context.Context, cred telephony.Credentials, remoteID string) (telephony.Money, bool, error) {
	if !validUUID(remoteID) {
		return telephony.Money{}, false, telephony.ErrInvalid
	}
	var out struct {
		Total telephony.Amount `json:"total_amount"`
	}
	if err := p.do(ctx, cred, http.MethodGet, "/Message/"+remoteID+"/", nil, &out); err != nil {
		return telephony.Money{}, false, err
	}
	c, ok := telephony.ParseMoney(string(out.Total), currency)
	if !ok || c.Micros == 0 {
		return telephony.Money{}, false, nil
	}
	return c.Abs(), true, nil
}

type cdr struct {
	UUID       string  `json:"call_uuid"`
	From       string  `json:"from_number"`
	To         string  `json:"to_number"`
	Direction  string  `json:"call_direction"`
	Initiated  string  `json:"initiation_time"`
	Answered   *string `json:"answer_time"`
	Duration   int     `json:"call_duration"`
	HangupName string  `json:"hangup_cause_name"`
}

func parseTime(s string) (time.Time, bool) {
	for _, layout := range []string{"2006-01-02 15:04:05-07:00", "2006-01-02 15:04:05Z07:00", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func status(c cdr, dir telephony.Direction) telephony.CallStatus {
	if c.Answered != nil && *c.Answered != "" {
		return telephony.CallCompleted
	}
	h := strings.ToLower(c.HangupName)
	switch {
	case strings.Contains(h, "busy"):
		return telephony.CallBusy
	case dir == telephony.In, strings.Contains(h, "no answer"), strings.Contains(h, "cancel"):
		return telephony.CallMissed
	}
	return telephony.CallFailed
}

func (p *Provider) Calls(ctx context.Context, cred telephony.Credentials, since, _ time.Time) ([]telephony.Call, error) {
	var all []telephony.Call
	for i := range maxPages {
		var out struct {
			page
			Objects []cdr `json:"objects"`
		}
		q := url.Values{"limit": {strconv.Itoa(pageSize)}, "offset": {strconv.Itoa(i * pageSize)}, "end_time__gte": {since.UTC().Format("2006-01-02 15:04:05")}}
		if err := p.do(ctx, cred, http.MethodGet, "/Call/?"+q.Encode(), nil, &out); err != nil {
			return nil, err
		}
		for _, c := range out.Objects {
			at, ok := parseTime(c.Initiated)
			if c.UUID == "" || !ok || at.Before(since) {
				continue
			}
			dir := telephony.In
			if c.Direction == "outbound" {
				dir = telephony.Out
			}
			all = append(all, telephony.Call{
				RemoteID: textcap.Line(c.UUID, 64), From: telephony.Normalize(c.From), To: telephony.Normalize(c.To), At: at,
				Duration: time.Duration(min(max(c.Duration, 0), 86400)) * time.Second, Direction: dir, Status: status(c, dir),
			})
		}
		if out.Meta.Next == nil || *out.Meta.Next == "" || len(out.Objects) < pageSize {
			break
		}
	}
	return telephony.SortCalls(all), nil
}

func (p *Provider) Balance(ctx context.Context, cred telephony.Credentials, _ time.Time) (telephony.Balance, error) {
	var out struct {
		Cash string `json:"cash_credits"`
	}
	if err := p.do(ctx, cred, http.MethodGet, "/", nil, &out); err != nil {
		return telephony.Balance{}, err
	}
	b, ok := telephony.ParseMoney(out.Cash, currency)
	if !ok {
		return telephony.Balance{}, telephony.ErrProvider
	}
	return telephony.Balance{Balance: b}, nil
}

func (p *Provider) Release(ctx context.Context, cred telephony.Credentials, n telephony.Number) error {
	num := telephony.Normalize(n.Number)
	if !strings.HasPrefix(num, "+") {
		return telephony.ErrInvalid
	}
	return p.do(ctx, cred, http.MethodDelete, "/Number/"+strings.TrimPrefix(num, "+")+"/", nil, nil)
}

func sortedQuery(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+params[k])
	}
	return strings.Join(parts, "&")
}

func sortedPairs(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString(params[k])
	}
	return b.String()
}

func single(v url.Values) (map[string]string, bool) {
	if len(v) > maxParams {
		return nil, false
	}
	out := make(map[string]string, len(v))
	for k, x := range v {
		if len(x) != 1 {
			return nil, false
		}
		out[k] = x[0]
	}
	return out, true
}

func BaseString(rawURL string, form map[string]string) (string, bool) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false
	}
	query, ok := single(u.Query())
	if !ok {
		return "", false
	}
	s := u.Scheme + "://" + u.Host + u.Path
	if len(form) > 0 || len(query) > 0 {
		s += "?"
	}
	if len(query) > 0 {
		s += strings.TrimRight(sortedQuery(query)+"."+sortedPairs(form), ".")
	} else {
		s += sortedPairs(form)
	}
	return s, true
}

func Signature(token, rawURL, nonce string, form map[string]string) string {
	base, _ := BaseString(rawURL, form)
	m := hmac.New(sha256.New, []byte(token))
	m.Write([]byte(base + "." + nonce))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

func (p *Provider) Webhook(_ context.Context, cred telephony.Credentials, req telephony.Request, now time.Time) ([]telephony.Event, telephony.Reply, error) {
	if req.Method != http.MethodPost || len(req.Body) > maxBody {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	vals, err := url.ParseQuery(string(req.Body))
	if err != nil {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	form, ok := single(vals)
	if !ok {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	nonce, sigs := req.Header.Get("X-Plivo-Signature-V3-Nonce"), req.Header.Get("X-Plivo-Signature-V3")
	if cred.Secret == "" || nonce == "" || sigs == "" || len(nonce) > 128 || len(sigs) > 1024 {
		return nil, telephony.Reply{}, telephony.ErrSignature
	}
	if _, ok := BaseString(req.URL, form); !ok {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	want := []byte(Signature(cred.Secret, req.URL, nonce, form))
	match := false
	for i, s := range strings.Split(sigs, ",") {
		if i == maxSigs {
			break
		}
		if hmac.Equal([]byte(strings.TrimSpace(s)), want) {
			match = true
		}
	}
	if !match {
		return nil, telephony.Reply{}, telephony.ErrSignature
	}
	reply := telephony.Reply{Status: http.StatusOK, ContentType: "text/plain; charset=utf-8"}
	id := textcap.Line(form["MessageUUID"], 64)
	if id == "" || (form["Type"] != "" && form["Type"] != "sms") {
		return nil, reply, nil
	}
	from, to := telephony.Normalize(form["From"]), telephony.Normalize(form["To"])
	if from == "" || to == "" {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	msg := &telephony.Message{RemoteID: id, From: from, To: to, Text: textcap.Clean(form["Text"], telephony.MaxText), At: now, Direction: telephony.In}
	return []telephony.Event{{Message: msg}}, reply, nil
}
