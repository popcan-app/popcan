package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
)

func TestSetupFlowOverHTTP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var out bytes.Buffer
	if err := a.EnsureSetupLink(ctx, &out); err != nil {
		t.Fatal(err)
	}
	tok := regexp.MustCompile(`#(pcu_[A-Za-z0-9_-]+)`).FindStringSubmatch(out.String())
	if tok == nil {
		t.Fatalf("no token in %q", out.String())
	}
	srv := httptest.NewServer(a.Handler())
	defer srv.Close()
	c := srv.Client()

	res, _ := c.Get(srv.URL + "/api/v1/settings")
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated settings: %d", res.StatusCode)
	}
	body, _ := json.Marshal(map[string]string{"token": tok[1], "name": "Me", "password": "correct horse battery"})
	res, err = c.Post(srv.URL+"/api/v1/session/setup", "application/json", bytes.NewReader(body))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("setup: %v %d", err, res.StatusCode)
	}
	var cookie *http.Cookie
	for _, ck := range res.Cookies() {
		if ck.Name == "popcan_session" {
			cookie = ck
		}
	}
	if cookie == nil || !cookie.HttpOnly {
		t.Fatal("no session cookie")
	}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/settings", nil)
	req.AddCookie(cookie)
	res, _ = c.Do(req)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("settings: %d", res.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodPut, srv.URL+"/api/v1/settings/appearance.look", strings.NewReader(`{"value":"grape"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	res, _ = c.Do(req)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("cookie write without csrf header: %d", res.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodPut, srv.URL+"/api/v1/settings/appearance.look", strings.NewReader(`{"value":"grape"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Popcan", "1")
	req.AddCookie(cookie)
	res, _ = c.Do(req)
	if res.StatusCode != http.StatusNoContent && res.StatusCode != http.StatusOK {
		t.Fatalf("settings put: %d", res.StatusCode)
	}
	res, _ = c.Get(srv.URL + "/devices")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("spa: %d", res.StatusCode)
	}
}

func TestDDNSIsOffByDefault(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := Build(t.Context(), config.Config{DataDir: dir, Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if st := a.DDNS.Status(t.Context()); st.On || st.Listening {
		t.Fatalf("status: %+v", st)
	}
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/popcan/dns?nonce=x", nil))
	if rec.Code != http.StatusNotFound || rec.Body.Len() != 0 {
		t.Fatalf("probe path while off: %d", rec.Code)
	}
	if err := a.Settings.Set(t.Context(), "link.ddns", "true"); err != nil {
		t.Fatal(err)
	}
	if st := a.DDNS.Status(t.Context()); !st.On || st.Identity {
		t.Fatalf("switched on: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(dir, "ddns")); err == nil {
		t.Fatal("keys made before anything was asked for")
	}
}
