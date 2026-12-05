package twilio_test

import (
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
	"github.com/popcan-app/popcan/internal/telephony/twilio"
)

var (
	sid = "AC" + strings.Repeat("e", 32)
	pn  = "PN" + strings.Repeat("1", 32)
)

const (
	token = "tw-token"
	hook  = "https://popcan.example.com/api/v1/hooks/numbers/h2"
)

type fake struct {
	mu       sync.Mutex
	sent     []telephonytest.Sent
	msgs     []map[string]string
	calls    []map[string]string
	released []string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u, p, ok := r.BasicAuth()
	if !ok || u != sid || p != token {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"code":20003,"message":"Authenticate","status":401}`)
		return
	}
	base := "/2010-04-01/Accounts/" + sid
	switch {
	case r.URL.Path == base+"/IncomingPhoneNumbers.json":
		_, _ = io.WriteString(w, `{"incoming_phone_numbers":[{"sid":"`+pn+`","phone_number":"+15550101","capabilities":{"sms":true,"voice":true,"mms":false}}]}`)
	case r.URL.Path == base+"/IncomingPhoneNumbers/"+pn+".json" && r.Method == http.MethodDelete:
		f.mu.Lock()
		f.released = append(f.released, "+15550101")
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == base+"/Calls.json":
		f.mu.Lock()
		calls := append([]map[string]string(nil), f.calls...)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"calls": calls, "next_page_uri": nil})
	case r.URL.Path == base+"/Balance.json":
		_, _ = io.WriteString(w, `{"account_sid":"`+sid+`","balance":"12.5","currency":"USD"}`)
	case r.URL.Path == base+"/Usage/Records/ThisMonth.json":
		_, _ = io.WriteString(w, `{"usage_records":[{"category":"totalprice","price":"7.42","price_unit":"usd"}]}`)
	case r.URL.Path == base+"/Messages.json" && r.Method == http.MethodPost:
		_ = r.ParseForm()
		f.mu.Lock()
		f.sent = append(f.sent, telephonytest.Sent{From: r.Form.Get("From"), To: r.Form.Get("To"), Text: r.Form.Get("Body")})
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"sid": "SM1", "from": r.Form.Get("From"), "to": r.Form.Get("To"), "body": r.Form.Get("Body"), "price": "-0.00790", "price_unit": "USD"})
	case r.URL.Path == base+"/Messages.json":
		to := r.URL.Query().Get("To")
		f.mu.Lock()
		var out []map[string]string
		for _, m := range f.msgs {
			if m["to"] == to {
				out = append(out, m)
			}
		}
		f.mu.Unlock()
		page := r.URL.Query().Get("Page")
		resp := map[string]any{"messages": []any{}, "next_page_uri": nil}
		if page == "" {
			if len(out) > 1 {
				resp["messages"] = out[:1]
				resp["next_page_uri"] = base + "/Messages.json?Page=1&To=" + url.QueryEscape(to)
			} else {
				resp["messages"] = out
			}
		} else if len(out) > 1 {
			resp["messages"] = out[1:]
		}
		_ = json.NewEncoder(w).Encode(resp)
	default:
		http.NotFound(w, r)
	}
}

func inbound(from, to, text string, _ time.Time) telephony.Request {
	form := url.Values{"MessageSid": {"SM" + url.QueryEscape(text)[:4]}, "AccountSid": {sid}, "From": {from}, "To": {to}, "Body": {text}, "NumMedia": {"0"}}
	return telephony.Request{
		Method: http.MethodPost, URL: hook,
		Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "X-Twilio-Signature": {twilio.Signature(token, hook, form)}},
		Body:   []byte(form.Encode()),
	}
}

func TestConformance(t *testing.T) {
	telephonytest.Run(t, func(t *testing.T) telephonytest.Env {
		f := &fake{}
		srv := httptest.NewServer(f)
		t.Cleanup(srv.Close)
		return telephonytest.Env{
			Provider: twilio.New(srv.URL, srv.Client()),
			Cred:     telephony.Credentials{Account: sid, Secret: token},
			Bad:      telephony.Credentials{Account: sid, Secret: "wrong"},
			Number:   "+15550101",
			Inbound:  inbound,
			Sent: func() []telephonytest.Sent {
				f.mu.Lock()
				defer f.mu.Unlock()
				return append([]telephonytest.Sent(nil), f.sent...)
			},
			Now:      time.Unix(1_800_000_000, 0),
			Balance:  12_500_000,
			SendCost: 7_900,
			Released: func() []string {
				f.mu.Lock()
				defer f.mu.Unlock()
				return append([]string(nil), f.released...)
			},
			SeedCall: func(c telephony.Call) {
				dir, status := "inbound", "completed"
				if c.Direction == telephony.Out {
					dir, status = "outbound-api", "no-answer"
				}
				f.mu.Lock()
				f.calls = append(f.calls, map[string]string{"sid": c.RemoteID, "from": c.From, "to": c.To, "status": status, "direction": dir, "start_time": c.At.UTC().Format(time.RFC1123Z), "duration": strconv.Itoa(int(c.Duration.Seconds()))})
				f.mu.Unlock()
			},
			Seed: func(m telephony.Message) {
				dir := "inbound"
				if m.Direction == telephony.Out {
					dir = "outbound-api"
				}
				f.mu.Lock()
				f.msgs = append(f.msgs, map[string]string{"sid": m.RemoteID, "from": m.From, "to": "+15550101", "body": m.Text, "direction": dir, "date_sent": m.At.UTC().Format(time.RFC1123Z)})
				f.mu.Unlock()
			},
		}
	})
}

func TestKnownSignature(t *testing.T) {
	form := url.Values{"CallSid": {"CA1234567890ABCDE"}, "Caller": {"+12349013030"}, "Digits": {"1234"}, "From": {"+12349013030"}, "To": {"+18005551212"}}
	got := twilio.Signature("12345", "https://mycompany.com/myapp.php?foo=1&bar=2", form)
	if got != "0/KCTR6DLpKmkAf8muzZqo1nDgQ=" {
		t.Fatalf("signature %q", got)
	}
}

func TestWrongAccountRejected(t *testing.T) {
	form := url.Values{"MessageSid": {"SM1"}, "AccountSid": {"AC" + "ffffffffffffffffffffffffffffffff"}, "From": {"+15550150"}, "To": {"+15550101"}, "Body": {"x"}}
	req := telephony.Request{Method: http.MethodPost, URL: hook, Header: http.Header{"X-Twilio-Signature": {twilio.Signature(token, hook, form)}}, Body: []byte(form.Encode())}
	if _, _, err := twilio.New("", nil).Webhook(t.Context(), telephony.Credentials{Account: sid, Secret: token}, req, time.Now()); err == nil {
		t.Fatal("accepted a request for another account")
	}
}

func FuzzWebhook(f *testing.F) {
	f.Add([]byte("MessageSid=SM1&From=%2B1&To=%2B2&Body=x"), "sig")
	f.Fuzz(func(t *testing.T, body []byte, sig string) {
		_, _, _ = twilio.New("", nil).Webhook(t.Context(), telephony.Credentials{Account: sid, Secret: token}, telephony.Request{Method: http.MethodPost, URL: hook, Header: http.Header{"X-Twilio-Signature": {sig}}, Body: body}, time.Now())
	})
}

func TestPriceLookup(t *testing.T) {
	msg := "SM" + strings.Repeat("a", 32)
	pending := "SM" + strings.Repeat("b", 32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != sid || p != token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/2010-04-01/Accounts/" + sid + "/Messages/" + msg + ".json":
			_, _ = io.WriteString(w, `{"sid":"`+msg+`","price":"-0.00790","price_unit":"USD"}`)
		case "/2010-04-01/Accounts/" + sid + "/Messages/" + pending + ".json":
			_, _ = io.WriteString(w, `{"sid":"`+pending+`","price":null,"price_unit":"USD"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p := twilio.New(srv.URL, srv.Client())
	cred := telephony.Credentials{Account: sid, Secret: token}
	if m, ok, err := p.Price(t.Context(), cred, msg); err != nil || !ok || m != (telephony.Money{Micros: 7_900, Currency: "USD"}) {
		t.Fatalf("priced: %+v %v %v", m, ok, err)
	}
	if _, ok, err := p.Price(t.Context(), cred, pending); err != nil || ok {
		t.Fatalf("not priced yet: %v %v", ok, err)
	}
	for _, bad := range []string{"", "../Balance", "SM123", "XX" + strings.Repeat("a", 32)} {
		if _, _, err := p.Price(t.Context(), cred, bad); !errors.Is(err, telephony.ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, _, err := p.Price(t.Context(), telephony.Credentials{Account: sid, Secret: "wrong"}, msg); !errors.Is(err, telephony.ErrAuth) {
		t.Fatal(err)
	}
}
