package zadarma_test

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/telephonytest"
	"github.com/popcan-app/popcan/internal/telephony/zadarma"
)

const (
	key    = "zd-key"
	secret = "zd-secret"
)

type fake struct {
	mu    sync.Mutex
	sent  []telephonytest.Sent
	calls map[string][]map[string]any
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var params url.Values
	if r.Method == http.MethodGet {
		params = r.URL.Query()
	} else {
		b, _ := io.ReadAll(r.Body)
		params, _ = url.ParseQuery(string(b))
	}
	if r.Header.Get("Authorization") != key+":"+zadarma.Sign(secret, r.URL.Path, params) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"status":"error","message":"Not authorized"}`)
		return
	}
	switch r.URL.Path {
	case "/v1/direct_numbers/":
		_, _ = io.WriteString(w, `{"status":"success","info":[{"number":"442038085555","status":"on","country":"United Kingdom"},{"number":"bogus","status":"on"}]}`)
	case "/v1/sms/send/":
		f.mu.Lock()
		f.sent = append(f.sent, telephonytest.Sent{From: params.Get("caller_id"), To: params.Get("number"), Text: params.Get("message")})
		f.mu.Unlock()
		_, _ = io.WriteString(w, `{"status":"success","messages":1,"cost":0.05,"currency":"USD"}`)
	case "/v1/info/balance/":
		_, _ = io.WriteString(w, `{"status":"success","balance":10.34,"currency":"USD"}`)
	case "/v1/statistics/":
		_, _ = io.WriteString(w, `{"status":"success","cost":38.094,"currency":"USD","seconds":9785}`)
	case "/v1/statistics/pbx/":
		f.mu.Lock()
		stats := f.calls[params.Get("call_type")]
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "stats": stats})
	default:
		http.NotFound(w, r)
	}
}

func inbound(from, to, text string, _ time.Time) telephony.Request {
	res, _ := json.Marshal(map[string]string{"caller_id": strings.TrimPrefix(telephony.Normalize(from), "+"), "caller_did": strings.TrimPrefix(to, "+"), "text": text})
	m := hmac.New(sha1.New, []byte(secret))
	m.Write(res)
	sig := base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(m.Sum(nil))))
	body := url.Values{"event": {"SMS"}, "result": {string(res)}}.Encode()
	return telephony.Request{
		Method: http.MethodPost, URL: "https://popcan.example.com/api/v1/hooks/numbers/h1",
		Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "Signature": {sig}},
		Body:   []byte(body),
	}
}

func TestConformance(t *testing.T) {
	telephonytest.Run(t, func(t *testing.T) telephonytest.Env {
		f := &fake{}
		srv := httptest.NewServer(f)
		t.Cleanup(srv.Close)
		return telephonytest.Env{
			Provider: zadarma.New(srv.URL, srv.Client()),
			Cred:     telephony.Credentials{Account: key, Secret: secret},
			Bad:      telephony.Credentials{Account: key, Secret: "wrong"},
			Number:   "+442038085555",
			Inbound:  inbound,
			Sent: func() []telephonytest.Sent {
				f.mu.Lock()
				defer f.mu.Unlock()
				return append([]telephonytest.Sent(nil), f.sent...)
			},
			Now:      time.Unix(1_800_000_000, 0),
			Balance:  10_340_000,
			SendCost: 50_000,
			SeedCall: func(c telephony.Call) {
				kind, disp := "in", "answered"
				if c.Direction == telephony.Out {
					kind, disp = "out", "no answer"
				}
				f.mu.Lock()
				if f.calls == nil {
					f.calls = map[string][]map[string]any{}
				}
				f.calls[kind] = append(f.calls[kind], map[string]any{
					"call_id": 1439981389.27, "pbx_call_id": "in_" + c.RemoteID, "callstart": c.At.UTC().Format("2006-01-02 15:04:05"),
					"clid": strings.TrimPrefix(c.From, "+"), "destination": strings.TrimPrefix(c.To, "+"), "disposition": disp, "seconds": int(c.Duration.Seconds()),
				})
				f.mu.Unlock()
			},
		}
	})
}

func TestEcho(t *testing.T) {
	p := zadarma.New("", nil)
	evs, reply, err := p.Webhook(t.Context(), telephony.Credentials{}, telephony.Request{Method: http.MethodGet, URL: "https://popcan.example.com/api/v1/hooks/numbers/h1?zd_echo=abc123"}, time.Now())
	if err != nil || len(evs) != 0 || string(reply.Body) != "abc123" || reply.Status != 200 {
		t.Fatalf("%v %+v", err, reply)
	}
	if _, _, err := p.Webhook(t.Context(), telephony.Credentials{}, telephony.Request{Method: http.MethodGet, URL: "https://popcan.example.com/x?zd_echo=%3Cscript%3E"}, time.Now()); err == nil {
		t.Fatal("echoed markup")
	}
}

func TestOtherEventsIgnored(t *testing.T) {
	m := hmac.New(sha1.New, []byte(secret))
	m.Write([]byte(`{"x":1}`))
	sig := base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(m.Sum(nil))))
	req := telephony.Request{Method: http.MethodPost, URL: "https://popcan.example.com/h", Header: http.Header{"Signature": {sig}}, Body: []byte(url.Values{"event": {"NOTIFY_START"}, "result": {`{"x":1}`}}.Encode())}
	evs, reply, err := zadarma.New("", nil).Webhook(t.Context(), telephony.Credentials{Secret: secret}, req, time.Now())
	if err != nil || len(evs) != 0 || reply.Status != 200 {
		t.Fatalf("%v %d", err, len(evs))
	}
}

func TestBalanceMonthSpend(t *testing.T) {
	srv := httptest.NewServer(&fake{})
	t.Cleanup(srv.Close)
	b, err := zadarma.New(srv.URL, srv.Client()).Balance(t.Context(), telephony.Credentials{Account: key, Secret: secret}, time.Unix(1_800_000_000, 0))
	if err != nil || !b.HasSpend || b.MonthSpend.Micros != 38_094_000 || b.MonthSpend.Currency != "USD" {
		t.Fatalf("%v %+v", err, b)
	}
}

func TestSignKnownVector(t *testing.T) {
	got := zadarma.Sign("secret", "/v1/sms/send/", url.Values{"number": {"71234567890"}, "message": {"hi there"}})
	if got != "NzQxMGUyODNjYzkzYWZkOWU3OTA0YzNjYjI2MzI2Y2NhNTY3MTUwYw==" {
		t.Fatalf("signature %q", got)
	}
}

func FuzzWebhook(f *testing.F) {
	f.Add([]byte("event=SMS&result=%7B%7D"), "sig")
	f.Add([]byte("%zz"), "")
	f.Fuzz(func(t *testing.T, body []byte, sig string) {
		_, _, _ = zadarma.New("", nil).Webhook(t.Context(), telephony.Credentials{Secret: secret}, telephony.Request{Method: http.MethodPost, URL: "https://popcan.example.com/h", Header: http.Header{"Signature": {sig}}, Body: body}, time.Now())
	})
}
