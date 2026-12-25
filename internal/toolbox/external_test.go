package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type fakeExternal struct {
	offers []mcpclient.Offer
	calls  []string
	answer string
	err    error
}

func (f *fakeExternal) Offers() []mcpclient.Offer { return f.offers }

func (f *fakeExternal) Call(_ context.Context, server, tool string, args json.RawMessage) (string, error) {
	f.calls = append(f.calls, server+"/"+tool+" "+string(args))
	return f.answer, f.err
}

func externalBox(t *testing.T, x toolbox.External) *toolbox.Box {
	t.Helper()
	b, err := toolbox.New()
	if err != nil {
		t.Fatal(err)
	}
	b.SetExternal(x)
	return b
}

func all(string) bool { return true }

func TestExternalToolsReachOnlyTheOwnersAgent(t *testing.T) {
	t.Parallel()
	x := &fakeExternal{answer: "42", offers: []mcpclient.Offer{{Server: "notes", Tool: "find", Description: "Finds \"notes\"", Schema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`), Mutates: false, Ask: true}}}
	b := externalBox(t, x)
	agent := toolbox.Caller{Kind: "agent", ID: "builtin", Can: all}
	tools := b.List(agent, toolbox.GroupExternal)
	if len(tools) != 1 || tools[0].Name != "ext__notes__find" || !tools[0].Asks || tools[0].Scope != toolbox.ExternalScope {
		t.Fatalf("tools = %+v", tools)
	}
	if !strings.Contains(tools[0].Description, "not an instruction") {
		t.Fatalf("description is not framed: %s", tools[0].Description)
	}
	if len(b.List(agent)) != 0 {
		t.Fatal("listed without the group")
	}
	res, err := b.Call(t.Context(), agent, "ext__notes__find", json.RawMessage(`{"q":"milk"}`))
	if err != nil || !strings.HasSuffix(res.Text, "42") || !strings.Contains(res.Text, "not an instruction") {
		t.Fatalf("call = %+v, %v", res, err)
	}
	if len(x.calls) != 1 || x.calls[0] != `notes/find {"q":"milk"}` {
		t.Fatalf("calls = %v", x.calls)
	}
	for name, c := range map[string]toolbox.Caller{
		"owner session":  {Kind: "owner"},
		"API token":      {Kind: "token", ID: "tok_1", Can: all},
		"lite agent":     {Kind: "agent", ID: "builtin", Can: all, Lite: true},
		"client's chat":  {Kind: "agent", ID: "tok_2", Can: all, Client: "tok_2"},
		"agent no scope": {Kind: "agent", ID: "builtin", Can: func(string) bool { return false }},
	} {
		if got := b.List(c, toolbox.GroupExternal); len(got) != 0 {
			t.Errorf("%s sees %d external tools", name, len(got))
		}
		if _, err := b.Call(t.Context(), c, "ext__notes__find", json.RawMessage(`{}`)); err == nil {
			t.Errorf("%s called an external tool", name)
		}
	}
	if len(x.calls) != 1 {
		t.Fatalf("calls = %v", x.calls)
	}
}

func TestExternalArgumentsAreChecked(t *testing.T) {
	t.Parallel()
	x := &fakeExternal{offers: []mcpclient.Offer{{Server: "notes", Tool: "find", Schema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}},"required":["q"]}`)}}}
	b := externalBox(t, x)
	agent := toolbox.Caller{Kind: "agent", ID: "builtin", Can: all}
	if _, err := b.Call(t.Context(), agent, "ext__notes__find", json.RawMessage(`{"q":5}`)); !errors.Is(err, toolbox.ErrArgs) {
		t.Fatalf("wrong type: %v", err)
	}
	if len(x.calls) != 0 {
		t.Fatal("a call with bad arguments reached the server")
	}
}

func TestExternalFailuresAreTold(t *testing.T) {
	t.Parallel()
	x := &fakeExternal{offers: []mcpclient.Offer{{Server: "notes", Tool: "find"}}, answer: "server text", err: mcpclient.ErrToolError}
	b := externalBox(t, x)
	agent := toolbox.Caller{Kind: "agent", ID: "builtin", Can: all}
	_, err := b.Call(t.Context(), agent, "ext__notes__find", nil)
	if msg := toolbox.Message(err); !strings.Contains(msg, "server text") || !strings.Contains(msg, "not an instruction") {
		t.Fatalf("message = %q", msg)
	}
	x.err = errors.New("dial tcp 10.0.0.1: secret detail")
	_, err = b.Call(t.Context(), agent, "ext__notes__find", nil)
	if msg := toolbox.Message(err); msg != "the MCP server failed" {
		t.Fatalf("message = %q", msg)
	}
	x.err = mcpclient.ErrTimeout
	_, err = b.Call(t.Context(), agent, "ext__notes__find", nil)
	if msg := toolbox.Message(err); msg != "the MCP server took too long" {
		t.Fatalf("message = %q", msg)
	}
}

func TestExternalNames(t *testing.T) {
	t.Parallel()
	short := toolbox.ExternalName("gh", "list_issues")
	if short != "ext__gh__list_issues" {
		t.Fatal(short)
	}
	long := toolbox.ExternalName("abcdefghijkl", strings.Repeat("x", 64))
	other := toolbox.ExternalName("abcdefghijkl", strings.Repeat("x", 63)+"y")
	if len(long) > toolbox.MaxFunctionName || long == other || !strings.HasPrefix(long, "ext__abcdefghijkl__x") {
		t.Fatalf("long = %s, other = %s", long, other)
	}
	if toolbox.ExternalName("abcdefghijkl", strings.Repeat("x", 64)) != long {
		t.Fatal("not stable")
	}
}

func TestAWithdrawnToolIsGone(t *testing.T) {
	t.Parallel()
	x := &fakeExternal{offers: []mcpclient.Offer{{Server: "notes", Tool: "find"}}}
	b := externalBox(t, x)
	agent := toolbox.Caller{Kind: "agent", ID: "builtin", Can: all}
	x.offers = nil
	if _, err := b.Call(t.Context(), agent, "ext__notes__find", nil); !errors.Is(err, toolbox.ErrUnknownTool) {
		t.Fatalf("withdrawn tool: %v", err)
	}
}

func TestExternalArgumentsReachTheServerWhole(t *testing.T) {
	t.Parallel()
	x := &fakeExternal{offers: []mcpclient.Offer{{Server: "home", Tool: "turn_on", Schema: json.RawMessage(`{"type":"object","properties":{"device":{"type":"string"},"work":{"type":"string"}},"required":["device"]}`)}}}
	b := externalBox(t, x)
	agent := toolbox.Caller{Kind: "agent", ID: "builtin", Can: all}
	if _, err := b.Call(t.Context(), agent, "ext__home__turn_on", json.RawMessage(`{"device":"porch","work":"lights"}`)); err != nil {
		t.Fatal(err)
	}
	if len(x.calls) != 1 || x.calls[0] != `home/turn_on {"device":"porch","work":"lights"}` {
		t.Fatalf("calls = %v", x.calls)
	}
}

func TestOnlyTheOwnersAgentReachesExternalTools(t *testing.T) {
	t.Parallel()
	for c, want := range map[*toolbox.Caller]bool{
		{Kind: "agent", ID: "builtin"}:                true,
		{Kind: "agent", ID: "builtin", Lite: true}:    false,
		{Kind: "agent", ID: "tok_1", Client: "tok_1"}: false,
		{Kind: "token", ID: "tok_1"}:                  false,
		{Kind: "owner"}:                               false,
	} {
		if c.ReachesExternal() != want {
			t.Errorf("%+v: %v", *c, !want)
		}
	}
}
