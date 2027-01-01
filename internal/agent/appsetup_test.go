package agent_test

import (
	"context"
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
	heard := 0
	e.svc.OnWrote(func(_ context.Context, w agent.Chat) {
		if w.App == "notes" {
			heard++
		}
	})
	if _, err := e.svc.Send(agent.AsOwner(t.Context()), c.ID, agent.SetupFirst("Notes", false, "With my photos")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Wait(t.Context(), c.ID, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if heard != 0 {
		t.Error("a word of Popcan counts as one of the owner")
	}
	if _, err := e.svc.Send(agent.OwnerWrote(t.Context()), c.ID, "Without mail"); err != nil || heard != 1 {
		t.Fatal(heard, err)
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
	for _, w := range []serverapps.SetupWord{serverapps.SayGoOn, serverapps.SayRuns, serverapps.SayFailed, serverapps.SayRefused, serverapps.SayCopied, serverapps.SayOpen, serverapps.SayProved, serverapps.SayPlan, serverapps.SayInstalled, serverapps.SayNotInstalled, serverapps.SaySignedIn, serverapps.SayReplaced, serverapps.SayByHand, serverapps.SayNoSignIn, serverapps.SayCopying, serverapps.SayTried, serverapps.SayNotTried, serverapps.SayReported} {
		if x := agent.SetupSays(w, "health"); w != serverapps.SayGoOn && x == agent.SetupSays(serverapps.SayGoOn, "") {
			t.Error(w)
		}
	}
}

func TestTheAgentHearsThatTheServerIsAtFault(t *testing.T) {
	t.Parallel()
	for _, w := range []serverapps.SetupWord{serverapps.SayFailed, serverapps.SayNotInstalled} {
		if x := agent.SetupSays(w, serverapps.CodeHost); !strings.Contains(x, serverapps.Troubles[serverapps.CodeHost]) || !strings.Contains(x, "server_app_report") {
			t.Errorf("%q", x)
		}
		if x := agent.SetupSays(w, serverapps.CodeUnhealthy); strings.Contains(x, "fault of the server") {
			t.Errorf("%q", x)
		}
	}
}
