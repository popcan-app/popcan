package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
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
