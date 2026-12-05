package plivo_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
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
	"github.com/popcan-app/popcan/internal/telephony/plivo"
	"github.com/popcan-app/popcan/internal/telephony/telephonytest"
)

const (
	authID    = "MAEXAMPLE0000000000A"
	authToken = "pl-token"
	hook      = "https://popcan.example.com/api/v1/hooks/numbers/h5"
)

type fake struct {
	mu       sync.Mutex
	sent     []telephonytest.Sent
	calls    []map[string]any
	released []string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if u, p, ok := r.BasicAuth(); !ok || u != authID || p != authToken {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"authentication failed"}`)
		return
	}
	base := "/v1/Account/" + authID
	switch {
	case r.URL.Path == base+"/Number/" && r.Method == http.MethodGet:
		_, _ = io.WriteString(w, `{"meta":{"limit":20,"next":null,"offset":0},"objects":[{"number":"14155550101","sms_enabled":true,"voice_enabled":true},{"number":"x","sms_enabled":true}]}`)
	case r.URL.Path == base+"/Number/14155550101/" && r.Method == http.MethodDelete:
		f.mu.Lock()
		f.released = append(f.released, "+14155550101")
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == base+"/Message/" && r.Method == http.MethodPost:
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		f.sent = append(f.sent, telephonytest.Sent{From: in["src"], To: in["dst"], Text: in["text"]})
		f.mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"api_id":"a1","message":"message(s) queued","message_uuid":["db3ce55a-7f1d-11e1-8ea7-1231380bc196"]}`)
	case r.URL.Path == base+"/Call/":
		f.mu.Lock()
		calls := append([]map[string]any(nil), f.calls...)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]any{"next": nil}, "objects": calls})
	case r.URL.Path == base+"/":
		_, _ = io.WriteString(w, `{"account_type":"standard","auth_id":"`+authID+`","cash_credits":"23.40000"}`)
	default:
		http.NotFound(w, r)
	}
}

func inbound(from, to, text string, _ time.Time) telephony.Request {
	form := map[string]string{"From": strings.TrimPrefix(telephony.Normalize(from), "+"), "To": strings.TrimPrefix(to, "+"), "Text": text, "Type": "sms", "MessageUUID": "uuid-" + strconv.Itoa(len(text)), "TotalRate": "0", "Units": "1"}
	v := url.Values{}
	for k, x := range form {
		v.Set(k, x)
	}
	nonce := "05429567804466091622"
	return telephony.Request{
		Method: http.MethodPost, URL: hook,
		Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "X-Plivo-Signature-V3": {plivo.Signature(authToken, hook, nonce, form)}, "X-Plivo-Signature-V3-Nonce": {nonce}},
		Body:   []byte(v.Encode()),
	}
}

func TestConformance(t *testing.T) {
	telephonytest.Run(t, func(t *testing.T) telephonytest.Env {
		f := &fake{}
		srv := httptest.NewServer(f)
		t.Cleanup(srv.Close)
		return telephonytest.Env{
			Provider: plivo.New(srv.URL, srv.Client()),
			Cred:     telephony.Credentials{Account: authID, Secret: authToken},
			Bad:      telephony.Credentials{Account: authID, Secret: "wrong"},
			Number:   "+14155550101",
			Inbound:  inbound,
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
			SeedCall: func(c telephony.Call) {
				dir := "inbound"
				var answered any = c.At.UTC().Add(5 * time.Second).Format("2006-01-02 15:04:05-07:00")
				hangup := "Normal Hangup"
				if c.Direction == telephony.Out {
					dir, answered, hangup = "outbound", nil, "No Answer"
				}
				f.mu.Lock()
				f.calls = append(f.calls, map[string]any{
					"call_uuid": c.RemoteID, "from_number": strings.TrimPrefix(c.From, "+"), "to_number": strings.TrimPrefix(c.To, "+"), "call_direction": dir,
					"initiation_time": c.At.In(time.FixedZone("", 19800)).Format("2006-01-02 15:04:05-07:00"), "answer_time": answered,
					"call_duration": int(c.Duration.Seconds()), "hangup_cause_name": hangup,
				})
				f.mu.Unlock()
			},
			Now:     time.Unix(1_800_000_000, 0),
			Balance: 23_400_000,
		}
	})
}

func hmacB64(token, s string) string {
	m := hmac.New(sha256.New, []byte(token))
	m.Write([]byte(s))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

func TestBaseString(t *testing.T) {
	form := map[string]string{"To": "2", "From": "1"}
	cases := map[string]string{
		"https://popcan.example.com/hook":                 "https://popcan.example.com/hook?From1To2",
		"https://popcan.example.com/hook?b=2&a=1":         "https://popcan.example.com/hook?a=1&b=2.From1To2",
		"https://popcan.example.com:8443/api/v1/hooks/x/": "https://popcan.example.com:8443/api/v1/hooks/x/?From1To2",
	}
	for u, want := range cases {
		got, ok := plivo.BaseString(u, form)
		if !ok || got != want {
			t.Errorf("%s: %q", u, got)
		}
		if sig := plivo.Signature("tok", u, "n1", form); sig != hmacB64("tok", want+".n1") {
			t.Errorf("%s: signature %q", u, sig)
		}
	}
	if got, _ := plivo.BaseString("https://popcan.example.com/hook?b=2", nil); got != "https://popcan.example.com/hook?b=2" {
		t.Errorf("query only: %q", got)
	}
}

func TestSignatureList(t *testing.T) {
	req := inbound("+15550150", "+14155550101", "hi", time.Now())
	req.Header.Set("X-Plivo-Signature-V3", "bm90IGl0,"+req.Header.Get("X-Plivo-Signature-V3"))
	if evs, _, err := plivo.New("", nil).Webhook(t.Context(), telephony.Credentials{Account: authID, Secret: authToken}, req, time.Now()); err != nil || len(evs) != 1 {
		t.Fatalf("comma-separated signatures: %v", err)
	}
}

func TestWebhookAttacks(t *testing.T) {
	cred := telephony.Credentials{Account: authID, Secret: authToken}
	other := inbound("+15550150", "+14155550101", "hi", time.Now())
	other.URL = "https://attacker.example.net/api/v1/hooks/numbers/h5"
	nonce := inbound("+15550150", "+14155550101", "hi", time.Now())
	nonce.Header.Set("X-Plivo-Signature-V3-Nonce", "1")
	dup := inbound("+15550150", "+14155550101", "hi", time.Now())
	dup.Body = append(dup.Body, []byte("&Text=again")...)
	get := inbound("+15550150", "+14155550101", "hi", time.Now())
	get.Method = http.MethodGet
	for name, req := range map[string]telephony.Request{"other url": other, "other nonce": nonce, "duplicate field": dup, "get": get} {
		if evs, _, err := plivo.New("", nil).Webhook(t.Context(), cred, req, time.Now()); err == nil || len(evs) != 0 {
			t.Errorf("%s: accepted", name)
		}
	}
}

func FuzzWebhook(f *testing.F) {
	f.Add([]byte("From=1&To=2&Text=x&MessageUUID=u"), "sig", "nonce", hook)
	f.Fuzz(func(t *testing.T, body []byte, sig, nonce, u string) {
		h := http.Header{"X-Plivo-Signature-V3": {sig}, "X-Plivo-Signature-V3-Nonce": {nonce}}
		_, _, _ = plivo.New("", nil).Webhook(t.Context(), telephony.Credentials{Account: authID, Secret: authToken}, telephony.Request{Method: http.MethodPost, URL: u, Header: h, Body: body}, time.Unix(1_800_000_000, 0))
	})
}

func TestPriceLookup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/Account/" + authID + "/Message/0936ec98-7c4c-11e4-9bd8-22000afa12b9/":
			_, _ = io.WriteString(w, `{"message_uuid":"0936ec98-7c4c-11e4-9bd8-22000afa12b9","total_amount":"0.00650","total_rate":"0.00650"}`)
		case "/v1/Account/" + authID + "/Message/0936ec98-0000-11e4-9bd8-22000afa12b9/":
			_, _ = io.WriteString(w, `{"total_amount":"0.00000"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p := plivo.New(srv.URL, srv.Client())
	cred := telephony.Credentials{Account: authID, Secret: authToken}
	if m, ok, err := p.Price(t.Context(), cred, "0936ec98-7c4c-11e4-9bd8-22000afa12b9"); err != nil || !ok || m != (telephony.Money{Micros: 6_500, Currency: "USD"}) {
		t.Fatalf("priced: %+v %v %v", m, ok, err)
	}
	if _, ok, err := p.Price(t.Context(), cred, "0936ec98-0000-11e4-9bd8-22000afa12b9"); err != nil || ok {
		t.Fatalf("not rated yet: %v %v", ok, err)
	}
	for _, bad := range []string{"", "../../", "ABC", strings.Repeat("a", 65)} {
		if _, _, err := p.Price(t.Context(), cred, bad); !errors.Is(err, telephony.ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
