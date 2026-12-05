package zadarma

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/textcap"
)

const DefaultBase = "https://api.zadarma.com"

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

func (p *Provider) Kind() string { return "zadarma" }

func Sign(secret, path string, params url.Values) string {
	enc := params.Encode()
	sum := md5.Sum([]byte(enc))
	m := hmac.New(sha1.New, []byte(secret))
	m.Write([]byte(path + enc + hex.EncodeToString(sum[:])))
	return base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(m.Sum(nil))))
}

func (p *Provider) call(ctx context.Context, cred telephony.Credentials, method, path string, params url.Values, out any) error {
	if cred.Account == "" || cred.Secret == "" {
		return telephony.ErrAuth
	}
	var req *http.Request
	var err error
	if method == http.MethodGet {
		u := p.base + path
		if len(params) > 0 {
			u += "?" + params.Encode()
		}
		req, err = http.NewRequestWithContext(ctx, method, u, nil)
	} else {
		req, err = http.NewRequestWithContext(ctx, method, p.base+path, strings.NewReader(params.Encode()))
		if req != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	}
	if err != nil {
		return telephony.ErrInvalid
	}
	req.Header.Set("Authorization", cred.Account+":"+Sign(cred.Secret, path, params))
	code, body, err := telephony.Do(ctx, p.client, req)
	if err != nil {
		return err
	}
	var st struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(body, &st) != nil {
		if e := telephony.StatusErr(code); e != nil {
			return e
		}
		return telephony.ErrProvider
	}
	if e := telephony.StatusErr(code); e != nil {
		return e
	}
	if st.Status != "success" {
		return telephony.ErrRejected
	}
	if out != nil && json.Unmarshal(body, out) != nil {
		return telephony.ErrProvider
	}
	return nil
}

func (p *Provider) Numbers(ctx context.Context, cred telephony.Credentials) ([]telephony.Number, error) {
	var out struct {
		Info []struct {
			Number string `json:"number"`
			Status string `json:"status"`
		} `json:"info"`
	}
	if err := p.call(ctx, cred, http.MethodGet, "/v1/direct_numbers/", nil, &out); err != nil {
		return nil, err
	}
	nums := make([]telephony.Number, 0, len(out.Info))
	for _, n := range out.Info {
		num := telephony.Normalize(n.Number)
		if num == "" || len(nums) == 200 {
			continue
		}
		nums = append(nums, telephony.Number{Number: num, RemoteID: num, Caps: []telephony.Capability{telephony.CapSMS, telephony.CapVoice}})
	}
	return nums, nil
}

func (p *Provider) Send(ctx context.Context, cred telephony.Credentials, from, to, text string) (telephony.Message, error) {
	to = telephony.Normalize(to)
	if !strings.HasPrefix(to, "+") || text == "" || len([]rune(text)) > telephony.MaxText {
		return telephony.Message{}, telephony.ErrInvalid
	}
	params := url.Values{"number": {strings.TrimPrefix(to, "+")}, "message": {text}}
	if f := telephony.Normalize(from); strings.HasPrefix(f, "+") {
		params.Set("caller_id", f)
	}
	var out struct {
		Cost     telephony.Amount `json:"cost"`
		Currency string           `json:"currency"`
	}
	if err := p.call(ctx, cred, http.MethodPost, "/v1/sms/send/", params, &out); err != nil {
		return telephony.Message{}, err
	}
	m := telephony.Message{From: telephony.Normalize(from), To: to, Text: text, At: time.Now(), Direction: telephony.Out}
	if c, ok := telephony.ParseMoney(string(out.Cost), out.Currency); ok {
		m.Cost = c.Abs()
	}
	return m, nil
}

func (p *Provider) Balance(ctx context.Context, cred telephony.Credentials, now time.Time) (telephony.Balance, error) {
	var bal struct {
		Balance  telephony.Amount `json:"balance"`
		Currency string           `json:"currency"`
	}
	if err := p.call(ctx, cred, http.MethodGet, "/v1/info/balance/", nil, &bal); err != nil {
		return telephony.Balance{}, err
	}
	b, ok := telephony.ParseMoney(string(bal.Balance), bal.Currency)
	if !ok {
		return telephony.Balance{}, telephony.ErrProvider
	}
	out := telephony.Balance{Balance: b}
	start := time.Date(now.UTC().Year(), now.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	var spend struct {
		Cost     telephony.Amount `json:"cost"`
		Currency string           `json:"currency"`
	}
	q := url.Values{"start": {start.Format(statTime)}, "end": {now.UTC().Format(statTime)}, "cost_only": {"1"}}
	if err := p.call(ctx, cred, http.MethodGet, "/v1/statistics/", q, &spend); err == nil {
		if m, ok := telephony.ParseMoney(string(spend.Cost), spend.Currency); ok {
			out.MonthSpend, out.HasSpend = m.Abs(), true
		}
	}
	return out, nil
}

const (
	statTime = "2006-01-02 15:04:05"
	maxStats = 30 * 24 * time.Hour
)

type pbxCall struct {
	CallID      telephony.Amount `json:"call_id"`
	PbxCallID   string           `json:"pbx_call_id"`
	CallStart   string           `json:"callstart"`
	Clid        telephony.Amount `json:"clid"`
	Destination telephony.Amount `json:"destination"`
	Disposition string           `json:"disposition"`
	Seconds     telephony.Amount `json:"seconds"`
}

func disposition(s string) telephony.CallStatus {
	switch s {
	case "answered":
		return telephony.CallCompleted
	case "busy":
		return telephony.CallBusy
	case "no answer", "cancel":
		return telephony.CallMissed
	}
	return telephony.CallFailed
}

func (p *Provider) Calls(ctx context.Context, cred telephony.Credentials, since, now time.Time) ([]telephony.Call, error) {
	if now.Sub(since) > maxStats {
		since = now.Add(-maxStats)
	}
	var all []telephony.Call
	for _, kind := range []string{"in", "out"} {
		var out struct {
			Stats []pbxCall `json:"stats"`
		}
		q := url.Values{"start": {since.UTC().Format(statTime)}, "end": {now.UTC().Format(statTime)}, "version": {"2"}, "call_type": {kind}, "limit": {"1000"}}
		if err := p.call(ctx, cred, http.MethodGet, "/v1/statistics/pbx/", q, &out); err != nil {
			return nil, err
		}
		dir := telephony.In
		if kind == "out" {
			dir = telephony.Out
		}
		for _, c := range out.Stats {
			id := textcap.Line(c.PbxCallID, 64)
			if id == "" {
				id = textcap.Line(string(c.CallID), 64)
			}
			at, err := time.ParseInLocation(statTime, c.CallStart, time.UTC)
			if id == "" || err != nil || at.Before(since) {
				continue
			}
			secs, _ := strconv.Atoi(string(c.Seconds))
			all = append(all, telephony.Call{
				RemoteID: "zd-" + id, From: telephony.Normalize(string(c.Clid)), To: telephony.Normalize(string(c.Destination)), At: at,
				Duration: time.Duration(min(max(secs, 0), 86400)) * time.Second, Direction: dir, Status: disposition(c.Disposition),
			})
		}
	}
	return telephony.SortCalls(all), nil
}

type smsResult struct {
	CallerID  string `json:"caller_id"`
	CallerDID string `json:"caller_did"`
	Text      string `json:"text"`
}

func (p *Provider) Webhook(_ context.Context, cred telephony.Credentials, req telephony.Request, now time.Time) ([]telephony.Event, telephony.Reply, error) {
	ok := telephony.Reply{Status: http.StatusOK, ContentType: "text/plain; charset=utf-8"}
	u, err := url.Parse(req.URL)
	if err != nil {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	if echo := u.Query().Get("zd_echo"); echo != "" {
		if len(echo) > 128 || strings.ContainsAny(echo, "\r\n<>&\"'") {
			return nil, telephony.Reply{}, telephony.ErrMalformed
		}
		ok.Body = []byte(echo)
		return nil, ok, nil
	}
	if req.Method != http.MethodPost || len(req.Body) > 64<<10 {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	form, err := url.ParseQuery(string(req.Body))
	if err != nil {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	result := form.Get("result")
	if result == "" || cred.Secret == "" {
		return nil, telephony.Reply{}, telephony.ErrSignature
	}
	m := hmac.New(sha1.New, []byte(cred.Secret))
	m.Write([]byte(result))
	want := base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(m.Sum(nil))))
	if !hmac.Equal([]byte(want), []byte(req.Header.Get("Signature"))) {
		return nil, telephony.Reply{}, telephony.ErrSignature
	}
	if form.Get("event") != "SMS" {
		return nil, ok, nil
	}
	var r smsResult
	if err := json.Unmarshal([]byte(result), &r); err != nil {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	from, to := telephony.Normalize(r.CallerID), telephony.Normalize(r.CallerDID)
	if from == "" || to == "" {
		return nil, telephony.Reply{}, telephony.ErrMalformed
	}
	sum := sha256.Sum256([]byte(result))
	msg := &telephony.Message{
		RemoteID: "zd-" + hex.EncodeToString(sum[:12]), From: from, To: to,
		Text: textcap.Clean(r.Text, telephony.MaxText), At: now, Direction: telephony.In,
	}
	return []telephony.Event{{Message: msg}}, ok, nil
}
