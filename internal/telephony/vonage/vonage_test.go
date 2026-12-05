package vonage_test

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/telephonytest"
	"github.com/popcan-app/popcan/internal/telephony/vonage"
)

const (
	apiKey    = "vn-key"
	apiSecret = "vn-secret"
	sigSecret = "vn-signature-secret"
	hook      = "https://popcan.example.com/api/v1/hooks/numbers/h4"
)

type fake struct {
	mu       sync.Mutex
	sent     []telephonytest.Sent
	released []string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	if r.Form.Get("api_key") != apiKey || r.Form.Get("api_secret") != apiSecret {
		if r.URL.Path == "/sms/json" {
			_, _ = io.WriteString(w, `{"message-count":"1","messages":[{"status":"4","error-text":"Bad Credentials"}]}`)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error-code":"401","error-code-label":"authentication failed"}`)
		return
	}
	switch r.URL.Path {
	case "/account/numbers":
		_, _ = io.WriteString(w, `{"count":2,"numbers":[{"country":"GB","msisdn":"447700900123","type":"mobile-lvn","features":["VOICE","SMS"]},{"country":"US","msisdn":"bogus","features":[]}]}`)
	case "/sms/json":
		f.mu.Lock()
		f.sent = append(f.sent, telephonytest.Sent{From: r.Form.Get("from"), To: r.Form.Get("to"), Text: r.Form.Get("text")})
		f.mu.Unlock()
		_, _ = io.WriteString(w, `{"message-count":"1","messages":[{"to":"15550142","message-id":"0A0000000123ABCD1","status":"0","remaining-balance":"3.14","message-price":"0.03330000","network":"12345"}]}`)
	case "/account/get-balance":
		_, _ = io.WriteString(w, `{"value":10.28,"autoReload":false}`)
	case "/number/cancel":
		if r.Form.Get("country") != "GB" {
			_, _ = io.WriteString(w, `{"error-code":"420","error-code-label":"wrong country"}`)
			return
		}
		f.mu.Lock()
		f.released = append(f.released, "+"+r.Form.Get("msisdn"))
		f.mu.Unlock()
		_, _ = io.WriteString(w, `{"error-code":"200","error-code-label":"success"}`)
	default:
		http.NotFound(w, r)
	}
}

func signed(ps map[string]string) url.Values {
	ps["sig"] = vonage.Signature(sigSecret, ps)
	v := url.Values{}
	for k, x := range ps {
		v.Set(k, x)
	}
	return v
}

func inbound(from, to, text string, at time.Time) telephony.Request {
	ps := map[string]string{
		"msisdn": strings.TrimPrefix(telephony.Normalize(from), "+"), "to": strings.TrimPrefix(to, "+"), "messageId": "0A00000" + strconv.Itoa(len(text)),
		"text": text, "type": "unicode", "keyword": "YOUR", "api-key": apiKey, "message-timestamp": at.UTC().Format("2006-01-02 15:04:05"),
		"timestamp": strconv.FormatInt(at.Unix(), 10), "nonce": "aaaaaaaa-bbbb-cccc-dddd-0123456789ab",
	}
	return telephony.Request{Method: http.MethodPost, URL: hook, Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, Body: []byte(signed(ps).Encode())}
}

func stripSig(r telephony.Request) telephony.Request {
	v, _ := url.ParseQuery(string(r.Body))
	v.Del("sig")
	r.Body = []byte(v.Encode())
	return r
}

func TestConformance(t *testing.T) {
	telephonytest.Run(t, func(t *testing.T) telephonytest.Env {
		f := &fake{}
		srv := httptest.NewServer(f)
		t.Cleanup(srv.Close)
		return telephonytest.Env{
			Provider: vonage.New(srv.URL, srv.Client()),
			Cred:     telephony.Credentials{Account: apiKey, Secret: apiSecret, Key: sigSecret},
			Bad:      telephony.Credentials{Account: apiKey, Secret: "wrong", Key: "wrong-signature-secret"},
			Number:   "+447700900123",
			Inbound:  inbound,
			Strip:    stripSig,
			Sent: func() []telephonytest.Sent {
				f.mu.Lock()
				defer f.mu.Unlock()
				return append([]telephonytest.Sent(nil), f.sent...)
			},
			Released: func() []string {
				f.mu.Lock()
				defer f.mu.Unlock()
				return append([]string(nil), f.released...)
			},
			Now:         time.Unix(1_800_000_000, 0),
			Timestamped: true,
			Balance:     10_280_000,
			SendCost:    33_300,
		}
	})
}

func TestKnownSignature(t *testing.T) {
	ps := map[string]string{"a": "1&2", "b": "x=y", "timestamp": "1800000000"}
	m := hmac.New(sha512.New, []byte("s"))
	m.Write([]byte("&a=1_2&b=x_y&timestamp=1800000000"))
	ps["sig"] = strings.ToUpper(hex.EncodeToString(m.Sum(nil)))
	v := url.Values{}
	for k, x := range ps {
		v.Set(k, x)
	}
	evs, reply, err := vonage.New("", nil).Webhook(t.Context(), telephony.Credentials{Key: "s"}, telephony.Request{Method: http.MethodGet, URL: hook + "?" + v.Encode()}, time.Unix(1_800_000_000, 0))
	if err != nil || len(evs) != 0 || reply.Status != 200 {
		t.Fatalf("sha512 upper-case signature: %v %d", err, len(evs))
	}
}

func TestJSONAndQueryDelivery(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ps := map[string]string{"msisdn": "15550150", "to": "447700900123", "messageId": "m1", "text": "hi", "type": "text", "timestamp": strconv.FormatInt(now.Unix(), 10)}
	ps["sig"] = vonage.Signature(sigSecret, ps)
	body, _ := json.Marshal(ps)
	cred := telephony.Credentials{Account: apiKey, Key: sigSecret}
	evs, _, err := vonage.New("", nil).Webhook(t.Context(), cred, telephony.Request{Method: http.MethodPost, URL: hook, Header: http.Header{"Content-Type": {"application/json"}}, Body: body}, now)
	if err != nil || len(evs) != 1 || evs[0].Message.From != "+15550150" || evs[0].Message.To != "+447700900123" {
		t.Fatalf("json: %v %+v", err, evs)
	}
	q := url.Values{}
	for k, v := range ps {
		q.Set(k, v)
	}
	if evs, _, err := vonage.New("", nil).Webhook(t.Context(), cred, telephony.Request{Method: http.MethodGet, URL: hook + "?" + q.Encode()}, now); err != nil || len(evs) != 1 {
		t.Fatalf("query: %v", err)
	}
}

func TestWebhookAttacks(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	cred := telephony.Credentials{Account: apiKey, Key: sigSecret}
	base := func() map[string]string {
		return map[string]string{"msisdn": "15550150", "to": "447700900123", "messageId": "m1", "text": "hi", "type": "text", "timestamp": strconv.FormatInt(now.Unix(), 10)}
	}
	post := func(v url.Values) telephony.Request {
		return telephony.Request{Method: http.MethodPost, URL: hook, Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, Body: []byte(v.Encode())}
	}
	other := base()
	other["api-key"] = "someone-else"
	noTS := base()
	delete(noTS, "timestamp")
	dup := signed(base())
	dup.Add("text", "second")
	md5ish := signed(base())
	md5ish.Set("sig", strings.Repeat("a", 32))
	cases := map[string]telephony.Request{
		"other account":    post(signed(other)),
		"no timestamp":     post(signed(noTS)),
		"duplicate keys":   post(dup),
		"md5 hash length":  post(md5ish),
		"put method":       {Method: http.MethodPut, URL: hook, Body: []byte(signed(base()).Encode())},
		"json non-string":  {Method: http.MethodPost, URL: hook, Header: http.Header{"Content-Type": {"application/json"}}, Body: []byte(`{"sig":"00","x":{"y":1}}`)},
		"future timestamp": post(signed(map[string]string{"msisdn": "15550150", "to": "447700900123", "messageId": "m1", "text": "hi", "type": "text", "timestamp": strconv.FormatInt(now.Add(time.Hour).Unix(), 10)})),
	}
	for name, req := range cases {
		if evs, _, err := vonage.New("", nil).Webhook(t.Context(), cred, req, now); err == nil || len(evs) != 0 {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestDeliveryReceiptAcknowledged(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	v := signed(map[string]string{"msisdn": "15550142", "to": "447700900123", "messageId": "m1", "status": "delivered", "timestamp": strconv.FormatInt(now.Unix(), 10)})
	evs, reply, err := vonage.New("", nil).Webhook(t.Context(), telephony.Credentials{Key: sigSecret}, telephony.Request{Method: http.MethodPost, URL: hook, Body: []byte(v.Encode())}, now)
	if err != nil || len(evs) != 0 || reply.Status != 200 {
		t.Fatalf("%v %d", err, len(evs))
	}
}

func FuzzWebhook(f *testing.F) {
	f.Add([]byte("msisdn=1&to=2&text=x&sig=00&timestamp=1"), "application/x-www-form-urlencoded")
	f.Add([]byte(`{"sig":"00"}`), "application/json")
	f.Fuzz(func(t *testing.T, body []byte, ct string) {
		_, _, _ = vonage.New("", nil).Webhook(t.Context(), telephony.Credentials{Account: apiKey, Key: sigSecret}, telephony.Request{Method: http.MethodPost, URL: hook, Header: http.Header{"Content-Type": {ct}}, Body: body}, time.Unix(1_800_000_000, 0))
	})
}

func TestSendCurrencyAndPartialMultipart(t *testing.T) {
	cred := telephony.Credentials{Account: apiKey, Secret: apiSecret}
	for name, c := range map[string]struct {
		body    string
		cost    int64
		id      string
		partial bool
		fails   bool
	}{
		"all parts":    {`{"messages":[{"status":"0","message-id":"p1","message-price":"0.0333"},{"status":"0","message-id":"p2","message-price":"0.0333"}]}`, 66_600, "p1", false, false},
		"second fails": {`{"messages":[{"status":"0","message-id":"p1","message-price":"0.0333"},{"status":"2","error-text":"Missing params"}]}`, 33_300, "p1", true, false},
		"first fails":  {`{"messages":[{"status":"2"},{"status":"0","message-id":"p2","message-price":"0.0333"}]}`, 33_300, "p2", true, false},
		"none sent":    {`{"messages":[{"status":"2"},{"status":"6"}]}`, 0, "", false, true},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, c.body) }))
			defer srv.Close()
			m, err := vonage.New(srv.URL, srv.Client()).Send(t.Context(), cred, "+447700900123", "+15550142", strings.Repeat("long text ", 30))
			switch {
			case c.fails:
				if err == nil || errors.Is(err, telephony.ErrPartial) || m.RemoteID != "" {
					t.Fatalf("%v %+v", err, m)
				}
				return
			case c.partial:
				if !errors.Is(err, telephony.ErrPartial) || !errors.Is(err, telephony.ErrRejected) {
					t.Fatalf("partial: %v", err)
				}
			case err != nil:
				t.Fatal(err)
			}
			if m.RemoteID != c.id || m.Cost != (telephony.Money{Micros: c.cost, Currency: "EUR"}) {
				t.Fatalf("%+v", m)
			}
		})
	}
}

func TestBalanceInEuro(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"value":-1.5}`) }))
	defer srv.Close()
	b, err := vonage.New(srv.URL, srv.Client()).Balance(t.Context(), telephony.Credentials{Account: apiKey, Secret: apiSecret}, time.Unix(1_800_000_000, 0))
	if err != nil || b.Balance != (telephony.Money{Micros: -1_500_000, Currency: "EUR"}) {
		t.Fatalf("%v %+v", err, b)
	}
}
