package agent_test

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
)

func TestAnAnswerGoesOnInAChatOfTheDefaultAgentApp(t *testing.T) {
	x := smallRuns(t, fake.New())
	x.change(func(s *agent.Settings) { s.Hints = false })
	x.script(func(c *fake.CLI) {
		if !c.Turn.Quick {
			c.Session("s1")
			c.Use("device_status", `{}`)
			c.Say("Which size?")
			c.Usage(30, 5)
		}
		c.End("done", 0)
	})
	id := x.fresh(t, agent.SourceChat)
	x.say(t, id, "Buy a shirt")
	c := x.view(t, id).Chat
	if c.Connection != "" || !c.OnAgentApp() {
		t.Fatalf("%+v", c)
	}
	if _, err := x.svc.GoOnAnswer(t.Context(), id, "The owner answered: M.", "Which size?", "M"); !errors.Is(err, agent.ErrOwnerOnly) {
		t.Fatal(err)
	}
	if _, err := x.svc.GoOnAnswer(agent.AsOwner(t.Context()), id, "The owner answered: M.", "Which size?", "M"); err != nil {
		t.Fatal(err)
	}
}
