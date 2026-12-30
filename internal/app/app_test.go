package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"

	"github.com/popcan-app/contracts/ingest"
)

func TestSetupFlowOverHTTP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir(), Listen: ":0"}
	a, err := Build(ctx, cfg, cfg.DatabasePath(), store.NopLogger())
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
	if id, err := a.Surfaces.Link.Words(ctx); err != nil || len(strings.Fields(id.Phrase)) != 12 || a.Surfaces.Link.Status(ctx).WordsKept {
		t.Fatalf("the owner has no popcan.app ID: %v", err)
	}
	if err := a.Stats.Flush(ctx); err != nil || totalsOf(t, a)[ingest.KeyLookChanged] != 1 {
		t.Fatalf("the new look was not counted: %v", err)
	}
	res, _ = c.Get(srv.URL + "/devices")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("spa: %d", res.StatusCode)
	}
}
