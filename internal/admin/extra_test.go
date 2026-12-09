package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"runtime/debug"
	"testing"
	"time"
)

func TestLicences(t *testing.T) {
	l := Licences(func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{Deps: []*debug.Module{
			{Path: "z.example/b", Version: "v1.0.0"},
			{Path: "a.example/a", Version: "v0.1.0", Replace: &debug.Module{Path: "a.example/fork", Version: "v0.1.1"}},
		}}, true
	})
	if l.License != "PolyForm Shield License 1.0.0" || len(l.Modules) != 2 || l.Modules[0].Path != "a.example/fork" || l.Modules[1].Version != "v1.0.0" {
		t.Fatalf("%+v", l)
	}
	if l := Licences(func() (*debug.BuildInfo, bool) { return nil, false }); l.Modules == nil {
		t.Fatal("nil modules")
	}
	e, _, _, _ := env(t)
	e.Owner()
	if code, body := e.Do(http.MethodGet, "/api/v1/system/licences", ""); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
}

func TestForgetAgents(t *testing.T) {
	e, svc, si, now := env(t)
	calls := 0
	svc.forget = func(context.Context) (Forgotten, error) { calls++; return Forgotten{Chats: 3, Stores: 1}, nil }
	e.Owner()
	code, body := e.Do(http.MethodPost, "/api/v1/system/forget-agents", "")
	var f Forgotten
	if code != 200 || json.Unmarshal([]byte(body), &f) != nil || f.Chats != 3 || calls != 1 {
		t.Fatalf("%d %s", code, body)
	}
	si.at = now.Add(-time.Hour)
	if code, _ := e.Do(http.MethodPost, "/api/v1/system/forget-agents", ""); code != http.StatusPreconditionRequired || calls != 1 {
		t.Fatalf("stale sign-in: %d", code)
	}
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "all", []string{"*"})
	e.Token = tok
	if code, _ := e.Do(http.MethodPost, "/api/v1/system/forget-agents", ""); code != http.StatusForbidden || calls != 1 {
		t.Fatalf("token: %d", code)
	}
}
