package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
)

func TestAnAssistTouchOnAScreenNobodyCanReadWaits(t *testing.T) {
	e := bareWith(t, false, func(d *agent.Deps) {
		d.Target = func(context.Context, string, json.RawMessage) (string, string, bool) { return "", "", false }
	})
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "k"}); err != nil {
		t.Fatal(err)
	}
	e.change(func(s *agent.Settings) { s.Scopes, s.Ask = []string{"devices.read", "devices.control"}, agent.AskNever })
	e.asks.always = true
	e.model.turns = []agent.Response{toolUse("tu_1", "device_tap", `{"x":3,"y":4}`), toolUse("tu_2", "device_swipe", `{"x1":3,"y1":4,"x2":3,"y2":4}`)}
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
	if len(e.asks.asked) != 2 {
		t.Fatalf("asked %+v", e.asks.asked)
	}
	for _, a := range e.asks.asked {
		if !a.OnlyOwner || !strings.Contains(a.Title, "cannot read") {
			t.Errorf("asked %+v", a)
		}
	}
}
