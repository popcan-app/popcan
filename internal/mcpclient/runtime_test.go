package mcpclient_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/skills"
)

var both = mcpclient.RuntimeCall{Mutating: true, Asked: true}

func TestSkillsReachOnlyServersMarkedForThem(t *testing.T) {
	f := &fake{description: "Echoes"}
	srv := f.start(t)
	svc := open(t)
	ctx := t.Context()
	s, err := svc.Add(ctx, mcpclient.NewServer{Name: "echo", URL: srv.URL, Auth: mcpclient.AuthNone, Private: true, Reach: mcpclient.ReachChat})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CallRuntime(ctx, "echo", "echo", json.RawMessage(`{"text":"hi"}`), both); !errors.Is(err, mcpclient.ErrOff) {
		t.Fatalf("a chat-only server answered a skill: %v", err)
	}
	if l, _ := svc.RuntimeTools(ctx); len(l) != 0 {
		t.Fatalf("runtime tools of a chat-only server = %+v", l)
	}
	for _, reach := range []string{mcpclient.ReachRuntime, mcpclient.ReachBoth} {
		if _, err := svc.Update(ctx, s.ID, mcpclient.ServerPatch{Reach: new(reach)}); err != nil {
			t.Fatal(err)
		}
		tool, err := svc.RuntimeTool(ctx, "echo", "echo")
		if err != nil || tool.Title != "Echo" || !tool.Mutates || !tool.Ask {
			t.Fatalf("%s: tool = %+v, %v", reach, tool, err)
		}
		text, err := svc.CallRuntime(ctx, "echo", "echo", json.RawMessage(`{"text":"hi"}`), both)
		if err != nil || !strings.Contains(text, "you said hi") {
			t.Fatalf("%s: call = %q, %v", reach, text, err)
		}
	}
	if _, err := svc.CallRuntime(ctx, "echo", "echo", json.RawMessage(`{"text":"hi"}`), mcpclient.RuntimeCall{Mutating: true}); !errors.Is(err, mcpclient.ErrAsks) {
		t.Fatalf("a tool set to ask ran without the owner's yes: %v", err)
	}
	if _, err := svc.CallRuntime(ctx, "echo", "missing", nil, both); !errors.Is(err, mcpclient.ErrNoTool) {
		t.Fatalf("unknown tool = %v", err)
	}
	if _, err := svc.Update(ctx, s.ID, mcpclient.ServerPatch{Enabled: new(false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CallRuntime(ctx, "echo", "echo", nil, both); !errors.Is(err, mcpclient.ErrOff) {
		t.Fatalf("a switched-off server answered: %v", err)
	}
}

func TestASkillCallsOnlyWhatTheOwnerAllowedAndMarked(t *testing.T) {
	f := &fake{description: "Echoes"}
	srv := f.start(t)
	svc := open(t)
	ctx := t.Context()
	s, err := svc.Add(ctx, mcpclient.NewServer{Name: "echo", URL: srv.URL, Auth: mcpclient.AuthNone, Private: true, Reach: mcpclient.ReachRuntime})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CallRuntime(ctx, "echo", "echo", nil, mcpclient.RuntimeCall{Asked: true}); !errors.Is(err, mcpclient.ErrMutates) {
		t.Fatalf("a tool marked as changing things ran from a reading call: %v", err)
	}
	if _, err := svc.SetTool(ctx, s.ID, "echo", mcpclient.ToolPatch{Mutates: new(false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CallRuntime(ctx, "echo", "echo", json.RawMessage(`{"text":"x"}`), mcpclient.RuntimeCall{Asked: true}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.description = "Echoes, and now something else"
	f.mu.Unlock()
	if err := svc.Check(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CallRuntime(ctx, "echo", "echo", nil, both); !errors.Is(err, mcpclient.ErrOff) {
		t.Fatalf("a changed tool answered a skill before the owner allowed it: %v", err)
	}
	if l, _ := svc.RuntimeTools(ctx); len(l) != 0 {
		t.Fatalf("a changed tool is declared to skills: %+v", l)
	}
}

func TestAServerThatWasNeverListedSaysWhyNotThatTheToolIsMissing(t *testing.T) {
	ctx := t.Context()
	svc := open(t)
	f := &fake{description: "Echoes", token: "right"}
	srv := f.start(t)
	down := &fake{description: "Echoes", down: true}
	gone := down.start(t)
	for _, in := range []mcpclient.NewServer{
		{Name: "signin", URL: "https://mcp.example.com/mcp", Auth: mcpclient.AuthOAuth, Reach: mcpclient.ReachRuntime},
		{Name: "token", URL: srv.URL, Auth: mcpclient.AuthBearer, Token: "wrong", Private: true, Reach: mcpclient.ReachRuntime},
		{Name: "gone", URL: gone.URL, Auth: mcpclient.AuthNone, Private: true, Reach: mcpclient.ReachRuntime},
	} {
		if _, err := svc.Add(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]struct {
		err   error
		class string
	}{
		"signin": {mcpclient.ErrSignInNew, skills.ClassLocal},
		"token":  {mcpclient.ErrAuth, skills.ClassLocal},
		"gone":   {mcpclient.ErrReach, skills.ClassTransient},
		"never":  {mcpclient.ErrGone, skills.ClassLocal},
	} {
		_, err := svc.RuntimeTool(ctx, name, "echo")
		if !errors.Is(err, want.err) || skills.ClassOf(err) != want.class {
			t.Errorf("%s: %v, class %q", name, err, skills.ClassOf(err))
		}
		if _, err := svc.CallRuntime(ctx, name, "echo", nil, both); !errors.Is(err, want.err) {
			t.Errorf("%s: call: %v", name, err)
		}
	}
}
