//go:build it && network

package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/trace"
)

func TestITAgentProfilesTraffic(t *testing.T) {
	b := newAutoBench(t)
	const marker = "PROFILE the browser"
	b.model.scripts = []script{func(first string, turn int, _ []string) (string, string, bool) {
		if !strings.Contains(first, marker) {
			return "", "", false
		}
		steps := [][2]string{
			{"device_launch_app", `{"device":"` + b.dev + `","package":"` + agenttools.Browser + `"}`},
			{"web_navigate", `{"device":"` + b.dev + `","url":"https://example.com/"}`},
			{"traffic_grep", `{"pattern":"Example Domain","in":"resp"}`},
		}
		if turn >= len(steps) {
			return "", "", false
		}
		return steps[turn][0], steps[turn][1], true
	}}
	b.s.ok(t, http.MethodPut, "/api/v1/devices/"+b.dev+"/traffic/policies/"+agenttools.Browser, `{"mode":"always","consent":true}`, nil)
	var created agent.Chat
	b.s.ok(t, http.MethodPost, "/api/v1/agent/chats", `{"text":"`+marker+`","device":"`+b.dev+`"}`, &created)
	var view agent.ChatView
	eventually(t, "the chat finished", 5*time.Minute, func() bool {
		var page struct {
			Items []inbox.InboxItem `json:"items"`
		}
		b.s.ok(t, http.MethodGet, "/api/v1/inbox", "", &page)
		for _, it := range page.Items {
			if it.Kind == inbox.KindApproval && it.Status == inbox.StatusPending {
				b.s.ok(t, http.MethodPost, "/api/v1/inbox/"+it.ID+"/decision", `{"decision":"allow-once","nonce":"`+it.Nonce+`"}`, nil)
			}
		}
		b.s.ok(t, http.MethodGet, "/api/v1/agent/chats/"+created.ID, "", &view)
		return view.Chat.Status != agent.StatusRunning
	})
	got := b.model.results(marker)
	if view.Chat.Status != agent.StatusIdle || len(got) != 3 {
		t.Fatalf("chat %+v, tool results %q", view.Chat, got)
	}
	if !strings.Contains(got[1], "example.com") {
		t.Errorf("the navigation's digest names no example.com flow: %q", got[1])
	}
	if !strings.Contains(got[2], "Example Domain") {
		t.Errorf("traffic_grep found nothing: %q", got[2])
	}
	var traces []trace.TraceSummary
	b.s.ok(t, http.MethodGet, "/api/v1/traces", "", &traces)
	sketched := false
	for _, ts := range traces {
		for _, r := range b.trace(t, ts.Work) {
			var f struct {
				Endpoint string `json:"endpoint"`
				Resp     string `json:"resp"`
			}
			if r.Kind == "flow" && json.Unmarshal(r.Data, &f) == nil && strings.HasPrefix(f.Endpoint, "GET example.com/") && strings.Contains(f.Resp, "Example Domain") {
				sketched = true
			}
		}
	}
	if !sketched {
		t.Fatal("no trace flow with the endpoint and its response sketch")
	}
}
