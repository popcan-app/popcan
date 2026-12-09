package portal

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/contracts/relay"

	"github.com/popcan-app/popcan/internal/link"
)

func seedKey(b byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{b}, ed25519.SeedSize))
}

func TestRelayTicket(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	me, other, edge := seedKey(1), seedKey(2), seedKey(3)
	issue := func(subject ed25519.PrivateKey) []byte {
		tk, err := relay.Issue(edge, relay.Claims{
			EndpointID: relay.EndpointID(subject.Public().(ed25519.PublicKey)),
			IssuedAt:   now, ExpiresAt: now.Add(relay.Lifetime),
		})
		if err != nil {
			t.Fatal(err)
		}
		resp, _ := relay.NewTicketResponse(tk)
		raw, _ := relay.EncodeTicketResponse(resp)
		return raw
	}
	tests := []struct {
		name    string
		handler func(w http.ResponseWriter, body []byte)
		want    error
	}{
		{"issued", func(w http.ResponseWriter, _ []byte) { _, _ = w.Write(issue(me)) }, nil},
		{"ticket for another endpoint", func(w http.ResponseWriter, _ []byte) { _, _ = w.Write(issue(other)) }, ErrStatus},
		{"malformed", func(w http.ResponseWriter, _ []byte) { _, _ = w.Write([]byte(`{"ticket":"x"}`)) }, ErrStatus},
		{"oversized", func(w http.ResponseWriter, _ []byte) { _, _ = w.Write(bytes.Repeat([]byte("a"), relay.MaxBody+1)) }, ErrTooLarge},
		{"rate limited", func(w http.ResponseWriter, _ []byte) {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
		}, &link.Busy{}},
		{"refused", func(w http.ResponseWriter, _ []byte) { w.WriteHeader(http.StatusUnauthorized) }, ErrStatus},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				if r.Method != http.MethodPost || r.URL.Path != relay.PathTickets {
					t.Errorf("%s %s", r.Method, r.URL.Path)
				}
				text, err := relay.DecodeTicketRequest(body)
				if err != nil {
					t.Errorf("request body: %v", err)
				}
				req, err := relay.VerifyRequest(text, now, time.Minute)
				if err != nil || req.EndpointID != relay.EndpointID(me.Public().(ed25519.PublicKey)) {
					t.Errorf("request: %v", err)
				}
				tc.handler(w, body)
			}))
			defer srv.Close()
			c := New(func() time.Time { return now })
			resp, err := c.RelayTicket(t.Context(), srv.URL, me)
			var busy *link.Busy
			switch {
			case tc.want == nil:
				if err != nil || !resp.RenewAt.Equal(now.Add(20*24*time.Hour)) || resp.Ticket == "" {
					t.Fatalf("%+v %v", resp, err)
				}
			case errors.As(tc.want, &busy):
				if !errors.As(err, &busy) || busy.After != 2*time.Minute {
					t.Fatalf("got %v", err)
				}
			case !errors.Is(err, tc.want):
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err != nil && resp.Ticket != "" {
				t.Fatal("ticket returned with an error")
			}
		})
	}
}

func TestRelayTicketRefusesBadInput(t *testing.T) {
	c := New(time.Now)
	if _, err := c.RelayTicket(t.Context(), "https://popcan.app", nil); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
	if _, err := c.RelayTicket(t.Context(), "http://popcan.app", seedKey(1)); err == nil || strings.Contains(err.Error(), "popcan.app") {
		t.Fatal(err)
	}
}
