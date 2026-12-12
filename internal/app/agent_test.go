package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/tasks"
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
	if st.Enabled || st.Consent || st.Ask != agent.AskNever {
		t.Fatalf("agent defaults: %+v", st)
	}
	for _, sc := range []string{"devices.control", "net.fetch", "codes.read"} {
		if !slices.Contains(st.Scopes, sc) {
			t.Errorf("the agent lacks %s by default: %v", sc, st.Scopes)
		}
	}
	caller := a.Agents.Agent.Caller(st)
	for _, tool := range []string{"wallet_list", "wallet_upsert", "wallet_offers_set", "wallet_remove", "tasks_list", "tasks_schedule", "tasks_remove", "skills_dryrun"} {
		if !slices.ContainsFunc(a.Agents.Box.List(caller), func(t toolbox.Tool) bool { return t.Name == tool }) {
			t.Errorf("the agent cannot use %s without extra permissions", tool)
		}
	}
	for _, name := range regexp.MustCompile(`\b[a-z]+_[a-z_]+\b`).FindAllString(agent.PopcanRules, -1) {
		if _, ok := a.Agents.Box.Find(name); !ok {
			t.Errorf("the agent's rules name %s, which is not a tool", name)
		}
	}
	_ = a.Settings.Set(ctx, "agent.deviceControl", "false")
	if st := a.agentSettings(ctx); slices.Contains(st.Scopes, "devices.control") {
		t.Fatal(st.Scopes)
	}
	if _, _, err := a.Agents.Agent.Ready(ctx, ""); err == nil {
		t.Fatal("agent ready without being enabled")
	}
	if got := splitList("a.example, b.example\n*.c.example"); len(got) != 3 {
		t.Fatal(got)
	}
}

func TestAgentScheduleTellsTheOwner(t *testing.T) {
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	caller := a.Agents.Agent.Caller(a.agentSettings(ctx))
	cctx := chatref.With(ctx, chatref.Ref{Chat: "chat_1", Agent: "Claude Code"})
	res, err := a.Agents.Box.Call(cctx, caller, "tasks_schedule", json.RawMessage(`{"name":"Morning offers","prompt":"Refresh the offers of my cards","cron":"0 8 * * *"}`))
	if err == nil {
		t.Fatalf("an agent that is off scheduled a run: %s", res.Text)
	}
	_ = a.Settings.Set(ctx, "agent.enabled", "true")
	res, err = a.Agents.Box.Call(cctx, caller, "tasks_schedule", json.RawMessage(`{"name":"Morning offers","prompt":"Refresh the offers of my cards","cron":"0 8 * * *"}`))
	if err != nil {
		t.Fatal(err)
	}
	var made tasks.Task
	_ = json.Unmarshal([]byte(res.Text), &made)
	items, _, err := a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("%v %+v", err, items)
	}
	if it := items[0]; it.TaskID != made.ID || it.Chat != "chat_1" || it.Sender != "Claude Code" || !strings.Contains(it.Body, "0 8 * * *") {
		t.Errorf("notice: %+v", it)
	}
	other := chatref.With(ctx, chatref.Ref{Chat: "chat_2", Agent: "Codex"})
	if _, err := a.Agents.Box.Call(other, caller, "tasks_remove", json.RawMessage(`{"id":"`+made.ID+`"}`)); err != nil {
		t.Fatal(err)
	}
	items, _, _ = a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 10)
	removed := false
	for _, it := range items {
		if strings.Contains(it.Title, "removed") {
			removed = true
			if it.Sender != "Codex" || !strings.HasPrefix(it.Body, "Codex removed") || it.Chat != "chat_2" {
				t.Errorf("the removal names the wrong agent: %+v", it)
			}
		}
	}
	if !removed {
		t.Fatalf("no removal notice: %+v", items)
	}
}
