package api_test

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
)

func TestRaw(t *testing.T) {
	e := apitest.New(t)
	e.API.Mux.Handle("/api/raw", e.API.Raw("devices.read", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := api.PrincipalFrom(r.Context()); !ok {
			t.Error("no principal")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	e.Start()
	sess := e.Owner()
	host := strings.TrimPrefix(e.Server.URL, "http://")

	tests := []struct {
		name   string
		method string
		bearer string
		cookie string
		origin string
		csrf   bool
		want   int
	}{
		{"anonymous", http.MethodGet, "", "", "", false, http.StatusUnauthorized},
		{"forged bearer", http.MethodGet, "pcs_forged", "", "", false, http.StatusUnauthorized},
		{"bearer", http.MethodGet, sess, "", "", false, http.StatusNoContent},
		{"bearer ignores origin", http.MethodGet, sess, "", "https://evil.example", false, http.StatusNoContent},
		{"cookie same origin", http.MethodGet, "", sess, "http://" + host, false, http.StatusNoContent},
		{"cookie no origin", http.MethodGet, "", sess, "", false, http.StatusNoContent},
		{"cookie cross origin", http.MethodGet, "", sess, "https://evil.example", false, http.StatusForbidden},
		{"cookie scheme mismatch", http.MethodGet, "", sess, "https://" + host, false, http.StatusForbidden},
		{"cookie null origin", http.MethodGet, "", sess, "null", false, http.StatusForbidden},
		{"cookie post without csrf", http.MethodPost, "", sess, "http://" + host, false, http.StatusForbidden},
		{"cookie post with csrf", http.MethodPost, "", sess, "http://" + host, true, http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequestWithContext(t.Context(), tt.method, e.Server.URL+"/api/raw", nil)
			if tt.bearer != "" {
				req.Header.Set("Authorization", "Bearer "+tt.bearer)
			}
			if tt.cookie != "" {
				req.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: tt.cookie})
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.csrf {
				req.Header.Set(api.CSRFHeader, "1")
			}
			res, err := e.Server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != tt.want {
				t.Fatalf("got %d want %d", res.StatusCode, tt.want)
			}
		})
	}
}

func TestAnOpenStreamEndsWhenItsTokenIsLimited(t *testing.T) {
	e := apitest.New(t)
	open, ended := make(chan struct{}), make(chan struct{})
	e.API.Mux.Handle("/api/raw", e.API.Raw("devices.read", func(_ http.ResponseWriter, r *http.Request) {
		close(open)
		<-r.Context().Done()
		close(ended)
	}))
	var off atomic.Bool
	e.API.Limit(func(context.Context, auth.Principal, string, string, func() (string, bool)) (int, string) {
		if off.Load() {
			return http.StatusForbidden, "paused"
		}
		return 0, ""
	})
	e.Start()
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "reader", []string{"devices.read"})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.Server.URL+"/api/raw", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		if res, err := e.Server.Client().Do(req); err == nil {
			_ = res.Body.Close()
		}
	}()
	<-open
	e.API.Recheck(t.Context())
	select {
	case <-ended:
		t.Fatal("an allowed stream ended")
	default:
	}
	off.Store(true)
	e.API.Recheck(t.Context())
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream goes on")
	}
}
