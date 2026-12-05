package telnyx_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/telephonytest"
	"github.com/popcan-app/popcan/internal/telephony/telnyx"
)

const apiKey = "KEYtelnyx"

var (
	seed    = make([]byte, ed25519.SeedSize)
	priv    = ed25519.NewKeyFromSeed(seed)
	pubB64  = base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))
	otherPK = base64.StdEncoding.EncodeToString(ed25519.NewKeyFromSeed(append(make([]byte, ed25519.SeedSize-1), 1)).Public().(ed25519.PublicKey))
)

type fake struct {
	mu       sync.Mutex
	sent     []telephonytest.Sent
	released []string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+apiKey {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"errors":[{"code":"10009","title":"Authentication failed"}]}`)
		return
	}
	switch {
	case r.URL.Path == "/v2/phone_numbers":
		_, _ = io.WriteString(w, `{"data":[{"id":"1293384261075731499","phone_number":"+447700900456","status":"active","messaging_profile_id":"mp1","connection_id":""}],"meta":{"total_pages":1}}`)
	case r.URL.Path == "/v2/messages" && r.Method == http.MethodPost:
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		f.sent = append(f.sent, telephonytest.Sent{From: in["from"], To: in["to"], Text: in["text"]})
		f.mu.Unlock()
		_, _ = io.WriteString(w, `{"data":{"id":"40385f64-5717-4562-b3fc-2c963f66afa6","record_type":"message","cost":{"amount":"0.0040","currency":"USD"}}}`)
	case r.URL.Path == "/v2/balance":
		_, _ = io.WriteString(w, `{"data":{"balance":"300.00","currency":"USD","credit_limit":"100.00"}}`)
	case r.URL.Path == "/v2/phone_numbers/1293384261075731499" && r.Method == http.MethodDelete:
		f.mu.Lock()
		f.released = append(f.released, "+447700900456")
		f.mu.Unlock()
		_, _ = io.WriteString(w, `{"data":{"id":"1293384261075731499","phone_number":"+447700900456"}}`)
	default:
		http.NotFound(w, r)
	}
}

func inbound(from, to, text string, at time.Time) telephony.Request {
	ev := map[string]any{"data": map[string]any{
		"event_type": "message.received", "id": "ev1",
		"payload": map[string]any{
			"id": "msg-" + strconv.Itoa(len(text)), "text": text, "direction": "inbound",
			"from": map[string]string{"phone_number": from}, "to": []map[string]string{{"phone_number": to}},
			"received_at": at.UTC().Format(time.RFC3339),
		},
	}, "meta": map[string]int{"attempt": 1}}
	body, _ := json.Marshal(ev)
	ts := strconv.FormatInt(at.Unix(), 10)
	sig := ed25519.Sign(priv, append([]byte(ts+"|"), body...))
	return telephony.Request{
		Method: http.MethodPost, URL: "https://popcan.example.com/api/v1/hooks/numbers/h3",
		Header: http.Header{"Content-Type": {"application/json"}, "Telnyx-Signature-Ed25519": {base64.StdEncoding.EncodeToString(sig)}, "Telnyx-Timestamp": {ts}},
		Body:   body,
	}
}

func TestConformance(t *testing.T) {
	telephonytest.Run(t, func(t *testing.T) telephonytest.Env {
		f := &fake{}
		srv := httptest.NewServer(f)
		t.Cleanup(srv.Close)
		return telephonytest.Env{
			Provider: telnyx.New(srv.URL, srv.Client()),
			Cred:     telephony.Credentials{Secret: apiKey, Key: pubB64},
			Bad:      telephony.Credentials{Secret: "wrong", Key: otherPK},
			Number:   "+447700900456",
			Inbound:  inbound,
			Sent: func() []telephonytest.Sent {
				f.mu.Lock()
				defer f.mu.Unlock()
				return append([]telephonytest.Sent(nil), f.sent...)
			},
			Now:         time.Unix(1_800_000_000, 0),
			Timestamped: true,
			Balance:     300_000_000,
			SendCost:    4_000,
			Released: func() []string {
				f.mu.Lock()
				defer f.mu.Unlock()
				return append([]string(nil), f.released...)
			},
		}
	})
}

func TestOtherEventsAcknowledged(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"data":{"event_type":"message.finalized","payload":{}}}`)
	ts := strconv.FormatInt(now.Unix(), 10)
	h := http.Header{"Telnyx-Signature-Ed25519": {base64.StdEncoding.EncodeToString(ed25519.Sign(priv, append([]byte(ts+"|"), body...)))}, "Telnyx-Timestamp": {ts}}
	evs, reply, err := telnyx.New("", nil).Webhook(t.Context(), telephony.Credentials{Key: pubB64}, telephony.Request{Method: http.MethodPost, Header: h, Body: body}, now)
	if err != nil || len(evs) != 0 || reply.Status != 200 {
		t.Fatalf("%v %d %d", err, len(evs), reply.Status)
	}
}

func FuzzWebhook(f *testing.F) {
	f.Add([]byte(`{"data":{"event_type":"message.received"}}`), "1800000000", "AA==")
	f.Fuzz(func(t *testing.T, body []byte, ts, sig string) {
		h := http.Header{"Telnyx-Signature-Ed25519": {sig}, "Telnyx-Timestamp": {ts}}
		_, _, _ = telnyx.New("", nil).Webhook(t.Context(), telephony.Credentials{Key: pubB64}, telephony.Request{Method: http.MethodPost, Header: h, Body: body}, time.Unix(1_800_000_000, 0))
	})
}

func TestPriceLookup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/messages/msg-1":
			_, _ = io.WriteString(w, `{"data":{"id":"msg-1","cost":{"amount":"0.0040","currency":"USD"}}}`)
		case "/v2/messages/msg-2":
			_, _ = io.WriteString(w, `{"data":{"id":"msg-2","cost":null}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p := telnyx.New(srv.URL, srv.Client())
	cred := telephony.Credentials{Secret: apiKey}
	if m, ok, err := p.Price(t.Context(), cred, "msg-1"); err != nil || !ok || m != (telephony.Money{Micros: 4_000, Currency: "USD"}) {
		t.Fatalf("priced: %+v %v %v", m, ok, err)
	}
	if _, ok, err := p.Price(t.Context(), cred, "msg-2"); err != nil || ok {
		t.Fatalf("not priced: %v %v", ok, err)
	}
	if _, _, err := p.Price(t.Context(), cred, "../balance"); !errors.Is(err, telephony.ErrInvalid) {
		t.Fatal(err)
	}
}
