package agent_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func TestRiskyDependsOnArguments(t *testing.T) {
	caller := func(scopes ...string) toolbox.Caller {
		return toolbox.Caller{Kind: "agent", ID: agent.CallerID, Can: func(s string) bool { return slices.Contains(scopes, s) }}
	}
	save := toolbox.Tool{Name: "assets_save", Scope: "widgets.write"}
	schedule := toolbox.Tool{Name: "tasks_schedule", Scope: "tasks.write"}
	for _, tc := range []struct {
		tool   toolbox.Tool
		caller toolbox.Caller
		args   string
		want   bool
	}{
		{save, caller("widgets.write", "net.fetch"), `{"url":"https://example.com/a.png"}`, true},
		{save, caller("widgets.write"), `{"url":"https://example.com/a.png"}`, false},
		{save, caller("widgets.write", "net.fetch"), `{"urls":["https://example.com/a.png","https://example.com/b.png"]}`, true},
		{save, caller("widgets.write"), `{"urls":["https://example.com/a.png"]}`, false},
		{save, caller("widgets.write", "net.fetch"), `{"data":"iVBORw0KGgo=","urls":[]}`, false},
		{save, caller("widgets.write", "net.fetch"), `{"screen":true}`, false},
		{save, caller("widgets.write", "net.fetch"), `{"data":"iVBORw0KGgo=","url":""}`, false},
		{schedule, caller("tasks.write"), `{"name":"IKI","cron":"0 8 * * *","prompt":"Refresh the IKI card"}`, true},
		{schedule, caller("tasks.write"), `{"name":"IKI","cron":"0 8 * * *","skill":"iki#refresh"}`, false},
		{toolbox.Tool{Name: "http_fetch", Scope: "net.fetch"}, caller("net.fetch"), `{}`, true},
		{toolbox.Tool{Name: "http_fetch", Scope: "net.fetch"}, caller("net.fetch", "devices.control"), `{"url":"https://shop.example/","via":"browser"}`, true},
	} {
		if got := agent.Risky(tc.tool, tc.caller, json.RawMessage(tc.args)); got != tc.want {
			t.Errorf("%s %s: %v, want %v", tc.tool.Name, tc.args, got, tc.want)
		}
	}
}

func TestAssistAsksBeforeWhatSendsPaysOrDeletes(t *testing.T) {
	for _, tc := range []struct {
		tool, args, name, pkg string
		want                  bool
	}{
		{"device_tap", `{"x":1,"y":2}`, "Send", "com.whatsapp", true},
		{"device_tap", `{"x":1,"y":2}`, "Chats", "com.whatsapp", false},
		{"device_tap", `{"x":1,"y":2}`, "", "com.example.game", false},
		{"device_act", `{"selector":{"text":"Buy now"},"action":{"kind":"click"}}`, "", "", true},
		{"device_act", `{"selector":{"name":"Buy now"},"action":{"kind":"click"}}`, "", "", true},
		{"device_act", `{"selector":{"role":"button","index":2},"action":{"kind":"click"}}`, "Send", "", true},
		{"device_act", `{"selector":{"resource":"com.mail:id/delete_button"},"action":{"kind":"click"}}`, "", "", true},
		{"device_act", `{"selector":{"text":"Send"},"action":{"kind":"setText","text":"hi"}}`, "", "", false},
		{"device_act", `{"selector":{"text":"Message"},"action":{"kind":"click"}}`, "", "", false},
		{"device_tap", `{"x":1,"y":2}`, "Screen lock", "com.android.settings", true},
		{"device_tap", `{"x":1,"y":2}`, "Screen lock", "com.example.notes", false},
		{"device_key", `{"key":"enter"}`, "", "", true},
		{"device_key", `{"key":"back"}`, "", "", false},
		{"store_install", `{"package":"org.example"}`, "", "", true},
		{"skills_call", `{}`, "", "", true},
		{"device_ui_tree", `{}`, "", "", false},
		{"device_launch_app", `{"package":"com.whatsapp"}`, "", "", false},
	} {
		if _, got := agent.AssistRisky(tc.tool, json.RawMessage(tc.args), tc.name, tc.pkg); got != tc.want {
			t.Errorf("%s %s %q: %v, want %v", tc.tool, tc.args, tc.name, got, tc.want)
		}
	}
}

func TestAssistStepsWaitForTheOwnerWhateverIsAutomatic(t *testing.T) {
	e := bareWith(t, false, func(d *agent.Deps) {
		d.Target = func(context.Context, string, json.RawMessage) (string, string, bool) {
			return "Send", "com.whatsapp", true
		}
	})
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "k"}); err != nil {
		t.Fatal(err)
	}
	e.change(func(s *agent.Settings) { s.Scopes, s.Ask = []string{"devices.read", "devices.control"}, agent.AskNever })
	e.asks.always = true
	e.model.turns = []agent.Response{toolUse("tu_1", "device_tap", `{"x":3,"y":4}`), toolUse("tu_2", "device_ui_tree", `{}`)}
	ctx := t.Context()
	c, err := e.svc.Create(ctx, "Reply to mom", agent.SourceAssist, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Send(ctx, c.ID, "Reply to mom that I'm late"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Wait(ctx, c.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if len(e.asks.asked) != 1 || len(e.asks.passed) != 0 {
		t.Fatalf("asked %+v passed %+v", e.asks.asked, e.asks.passed)
	}
	if a := e.asks.asked[0]; !a.OnlyOwner || a.GrantKey != "" || !strings.Contains(a.Title, "Send") {
		t.Fatalf("%+v", a)
	}
	if !strings.Contains(e.model.seen[0].System, "assist mode") {
		t.Fatal("no assist rules")
	}
}
