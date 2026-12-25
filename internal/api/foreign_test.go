package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAWrongAddressIsExplainedToABrowser(t *testing.T) {
	t.Parallel()
	s := &Server{}
	h := s.Guard(Guard{
		Own:     func(*http.Request, string) bool { return false },
		Pages:   func(_ *http.Request, name string) bool { return name == "pages.example" },
		Machine: func(string) bool { return false },
	}, http.NotFoundHandler())
	for name, tt := range map[string]struct {
		host, accept, kind string
		has, not           []string
	}{
		"browser": {"home.example:8080", "text/html,*/*", "text/html", []string{"does not know this address", "home.example", "Sign in with your password", "prefers-color-scheme", "max-width"}, []string{"8081"}},
		"pages":   {"pages.example", "text/html", "text/html", []string{"only for shared pages", "8081"}, []string{"Settings"}},
		"program": {"home.example", "application/json", "text/plain", []string{"does not answer under this name"}, []string{"<"}},
		"hostile": {"<script>alert(1)</script>.example", "text/html", "text/html", []string{"&lt;script&gt;"}, []string{"<script"}},
		"giant":   {strings.Repeat("a", 5000) + ".example", "text/html", "text/html", []string{"Set this address as your address"}, []string{"aaaa"}},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		r.Host = tt.host
		r.Header.Set("Accept", tt.accept)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		body := w.Body.String()
		if w.Code != http.StatusMisdirectedRequest || !strings.HasPrefix(w.Header().Get("Content-Type"), tt.kind) {
			t.Errorf("%s: %d %s", name, w.Code, w.Header().Get("Content-Type"))
		}
		if strings.Contains(body, "ZgotmplZ") || tt.kind == "text/html" && (strings.Contains(body, "<script") || strings.Contains(body, "href=") || strings.Contains(body, "url(")) {
			t.Errorf("%s: a script, a link or something to load", name)
		}
		if tt.kind == "text/html" && !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
			t.Errorf("%s: no policy", name)
		}
		for _, s := range tt.has {
			if !strings.Contains(body, s) {
				t.Errorf("%s lacks %q", name, s)
			}
		}
		for _, s := range tt.not {
			if strings.Contains(body, s) {
				t.Errorf("%s has %q", name, s)
			}
		}
	}
}
