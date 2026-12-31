package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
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
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.HasPrefix(csp, "default-src 'self'; ") || strings.Contains(csp, "-eval'") || strings.Contains(csp, "script-src") || strings.Contains(csp, "worker-src") {
		t.Fatal(csp)
	}
	for _, p := range []string{"/assets/missing.js", "/.well-known", "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp", "/x/../.well-known/openid-configuration"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}
}

func TestTheWorkerAndTheManifestAreNeverKeptOld(t *testing.T) {
	h := handler(fstest.MapFS{
		"push-worker.js":       {Data: []byte("self")},
		"manifest.webmanifest": {Data: []byte("{}")},
	}, func(*http.Request) string { return "" })
	for p, want := range map[string]string{"/push-worker.js": "text/javascript", "/manifest.webmanifest": "application/manifest+json"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if got := rec.Header().Get("Content-Type"); rec.Code != http.StatusOK || !strings.HasPrefix(got, want) || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %d %q %q", p, rec.Code, got, rec.Header().Get("Cache-Control"))
		}
	}
}
