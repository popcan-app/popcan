package webui

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFallbackAndHeaders(t *testing.T) {
	h := Handler(func(*http.Request) string { return "" })
	for _, p := range []string{"/", "/devices/abc", "/../../etc/passwd"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Security-Policy") == "" {
			t.Fatalf("%s: %d", p, rec.Code)
		}
	}
	for _, p := range []string{"/assets/missing.js", "/.well-known", "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp", "/x/../.well-known/openid-configuration"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}
}
