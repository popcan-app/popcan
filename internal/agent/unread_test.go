package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
)

func TestAnAssistTapOnAScreenNobodyCanReadWaits(t *testing.T) {
	e := bareWith(t, false, func(d *agent.Deps) {
		d.Target = func(context.Context, string, json.RawMessage) (string, string, bool) { return "", "", false }
	})
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "k"}); err != nil {
		t.Fatal(err)
	}
	e.set.Scopes, e.set.Ask = []string{"devices.read", "devices.control"}, agent.AskNever
	e.asks.always = true
	e.model.turns = []agent.Response{toolUse("tu_1", "device_tap", `{"x":3,"y":4}`)}
	c, err := e.svc.Create(t.Context(), "Pay", agent.SourceAssist, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Send(t.Context(), c.ID, "Go on"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Wait(t.Context(), c.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if len(e.asks.asked) != 1 || !e.asks.asked[0].OnlyOwner || !strings.Contains(e.asks.asked[0].Title, "cannot read") {
		t.Fatalf("asked %+v", e.asks.asked)
	}
}
