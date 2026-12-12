package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func TestAgentPlatformWired(t *testing.T) {
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	srv := httptest.NewServer(a.Handler())
	defer srv.Close()
	res, err := srv.Client().Post(srv.URL+"/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("mcp without a token: %v %d", err, res.StatusCode)
	}
	_ = res.Body.Close()
	list, err := a.Agents.Skills.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("example skills not seeded: %v %d", err, len(list))
	}
	st := a.agentSettings(ctx)
	if st.Enabled || st.Consent || len(st.Scopes) != len(agentBaseScopes) {
		t.Fatalf("agent defaults: %+v", st)
	}
	caller := a.Agents.Agent.Caller(st)
	for _, tool := range []string{"wallet_list", "wallet_upsert", "wallet_offers_set", "wallet_remove"} {
		if !slices.ContainsFunc(a.Agents.Box.List(caller), func(t toolbox.Tool) bool { return t.Name == tool }) {
			t.Errorf("the agent cannot use %s without extra permissions", tool)
		}
	}
	_ = a.Settings.Set(ctx, "agent.deviceControl", "true")
	if st := a.agentSettings(ctx); st.Scopes[len(st.Scopes)-1] != "devices.control" {
		t.Fatal(st.Scopes)
	}
	if _, _, err := a.Agents.Agent.Ready(ctx, ""); err == nil {
		t.Fatal("agent ready without being enabled")
	}
	if got := splitList("a.example, b.example\n*.c.example"); len(got) != 3 {
		t.Fatal(got)
	}
}
