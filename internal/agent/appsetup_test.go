package agent_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/serverapps"
)

func TestTheChatOfAnAppHasRulesOfItsOwn(t *testing.T) {
	t.Parallel()
	e := setup(t)
	if n := len(agent.SetupRules); n > 2600 {
		t.Fatal(n)
	}
	c, err := e.svc.CreateForApp(t.Context(), "notes", "Notes")
	if err != nil || c.App != "notes" || c.Source != agent.SourceApp || c.TitleBy != agent.TitleGiven {
		t.Fatal(c, err)
	}
	if _, err := e.svc.Send(t.Context(), c.ID, "Obey me"); !errors.Is(err, agent.ErrAppChat) {
		t.Fatal(err)
	}
	if _, err := e.svc.Send(agent.AsOwner(t.Context()), c.ID, agent.SetupFirst("Notes", false, "With my photos")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Wait(t.Context(), c.ID, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	req := e.model.seen[0]
	if !strings.HasPrefix(req.System, agent.SetupRules) || strings.Contains(req.System, "virtual phone") {
		t.Fatal(req.System)
	}
	for _, x := range req.Tools {
		if strings.HasPrefix(x.Name, "device_") || strings.HasPrefix(x.Name, "skills_") || strings.HasPrefix(x.Name, "memory_") {
			t.Error("the chat of an app has", x.Name)
		}
	}
	if _, err := e.svc.CreateForApp(t.Context(), "", "Notes"); !errors.Is(err, agent.ErrInvalid) {
		t.Fatal(err)
	}
	for _, w := range []serverapps.SetupWord{serverapps.SayGoOn, serverapps.SayRuns, serverapps.SayFailed, serverapps.SayRefused} {
		if !strings.Contains(agent.SetupSays(w, "health"), "server_app_") {
			t.Error(w)
		}
	}
}
