package agent_test

import (
	"encoding/json"
	"slices"
	"testing"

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
		{save, caller("widgets.write", "net.fetch"), `{"device":"pixel-1"}`, false},
		{save, caller("widgets.write", "net.fetch"), `{"data":"iVBORw0KGgo=","url":""}`, false},
		{schedule, caller("tasks.write"), `{"name":"IKI","cron":"0 8 * * *","prompt":"Refresh the IKI card"}`, true},
		{schedule, caller("tasks.write"), `{"name":"IKI","cron":"0 8 * * *","skill":"iki#refresh"}`, false},
		{toolbox.Tool{Name: "http_fetch", Scope: "net.fetch"}, caller("net.fetch"), `{}`, true},
	} {
		if got := agent.Risky(tc.tool, tc.caller, json.RawMessage(tc.args)); got != tc.want {
			t.Errorf("%s %s: %v, want %v", tc.tool.Name, tc.args, got, tc.want)
		}
	}
}
