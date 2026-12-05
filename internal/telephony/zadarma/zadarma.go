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
	if err := p.call(ctx, cred, http.MethodPost, "/v1/sms/send/", params, nil); err != nil {
		return telephony.Message{}, err
	}
	return telephony.Message{From: telephony.Normalize(from), To: to, Text: text, At: time.Now(), Direction: telephony.Out}, nil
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
