package agent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type mcpServers struct {
	mu     sync.Mutex
	offers []mcpclient.Offer
	calls  int
}

func (m *mcpServers) Offers() []mcpclient.Offer { return m.offers }

func (m *mcpServers) Call(context.Context, string, string, json.RawMessage) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	return "found 3 notes", nil
}

func (m *mcpServers) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

func withServers(t *testing.T, ask bool) (env, *mcpServers) {
	t.Helper()
	x := &mcpServers{offers: []mcpclient.Offer{{Server: "notes", Tool: "find", Schema: json.RawMessage(`{"type":"object","properties":{}}`), Mutates: true, Ask: ask}}}
	e := bareWith(t, false, func(d *agent.Deps) { d.Box.SetExternal(x) })
	conn, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key-main"})
	if err != nil {
		t.Fatal(err)
	}
	e.conn = conn
	e.change(func(s *agent.Settings) { s.Scopes = append(s.Scopes, toolbox.ExternalScope) })
	return e, x
}

func TestTheAgentCallsTheOwnersMCPServersAfterAsking(t *testing.T) {
	e, x := withServers(t, true)
	e.asks.always = true
	e.model.turns = []agent.Response{toolUse("tu_1", "ext__notes__find", `{}`)}
	c, v := run(t, e, "Find my notes")
	if c.Status != agent.StatusIdle || x.count() != 1 {
		t.Fatalf("%+v, %d calls", c, x.count())
	}
	if !slices.ContainsFunc(e.model.seen[0].Tools, func(d agent.ToolDef) bool { return d.Name == "ext__notes__find" }) {
		t.Fatal("the tool was not offered")
	}
	if len(e.asks.asked) != 1 || e.asks.asked[0].Tool != "ext__notes__find" {
		t.Fatalf("asked = %+v", e.asks.asked)
	}
	if !strings.Contains(v.Items[2].Tool.Output, "found 3 notes") {
		t.Fatalf("output = %q", v.Items[2].Tool.Output)
	}
}

func TestWithoutTheScopeTheServersAreHidden(t *testing.T) {
	e, x := withServers(t, false)
	e.change(func(s *agent.Settings) { s.Scopes = []string{"devices.read"} })
	e.model.turns = []agent.Response{toolUse("tu_1", "ext__notes__find", `{}`)}
	run(t, e, "Find my notes")
	if x.count() != 0 || slices.ContainsFunc(e.model.seen[0].Tools, func(d agent.ToolDef) bool { return strings.HasPrefix(d.Name, "ext__") }) {
		t.Fatal("an external tool reached an agent without the scope")
	}
}

func TestTheBudgetIsCheckedBeforeAnMCPCall(t *testing.T) {
	e, x := withServers(t, false)
	e.change(func(s *agent.Settings) { s.DailyBudget = 105 })
	e.model.turns = []agent.Response{toolUse("tu_1", "ext__notes__find", `{}`)}
	c, v := run(t, e, "Find my notes")
	if x.count() != 0 {
		t.Fatal("the server was called past the budget")
	}
	if c.Error != errtext.Of(agent.ErrBudget) || !strings.Contains(v.Items[2].Tool.Output, "budget") {
		t.Fatalf("%+v %q", c, v.Items[2].Tool.Output)
	}
}

func TestOneRunCallsTheServersAHundredTimesAtMost(t *testing.T) {
	e, x := withServers(t, false)
	e.change(func(s *agent.Settings) { s.DailyBudget = 0 })
	r := agent.Response{StopReason: agent.StopToolUse, Usage: agent.Usage{Input: 1, Output: 1}}
	for i := range agent.MaxExternalCalls + 3 {
		r.Content = append(r.Content, agent.Block{Type: agent.BlockToolUse, ID: fmt.Sprintf("tu_%d", i), Name: "ext__notes__find", Input: json.RawMessage(`{}`)})
	}
	e.model.turns = []agent.Response{r}
	run(t, e, "Find everything")
	if x.count() != agent.MaxExternalCalls {
		t.Fatalf("%d calls", x.count())
	}
}

func TestAToolTheOwnerWantsToBeAskedAboutIsRisky(t *testing.T) {
	c := toolbox.Caller{Kind: "agent", ID: agent.CallerID, Can: func(string) bool { return true }}
	if !agent.Risky(toolbox.Tool{Name: "ext__a__b", Scope: toolbox.ExternalScope, Asks: true}, c, nil) {
		t.Fatal("not risky")
	}
	if agent.Risky(toolbox.Tool{Name: "ext__a__b", Scope: toolbox.ExternalScope}, c, nil) {
		t.Fatal("risky without the owner's word")
	}
}

func TestAnAgentCLIReachesTheServersThroughPopcanAlone(t *testing.T) {
	servers := &mcpServers{offers: []mcpclient.Offer{{Server: "notes", Tool: "find", Schema: json.RawMessage(`{"type":"object","properties":{}}`)}}}
	x := externalWith(t, func(d *agent.Deps) { d.Box.SetExternal(servers) })
	x.change(func(s *agent.Settings) { s.Scopes = append(s.Scopes, toolbox.ExternalScope) })
	var listed []string
	var text string
	x.script(func(c *fake.CLI) {
		listed = c.Tools()
		text, _ = c.Use("ext__notes__find", `{}`)
		c.End("done", 0)
	})
	x.send(t, x.chat(t).ID, "find")
	if !slices.Contains(listed, "ext__notes__find") || !strings.Contains(text, "found 3 notes") || servers.count() != 1 {
		t.Fatalf("listed %v, text %q, %d calls", listed, text, servers.count())
	}
}

func TestAskMeansEveryCallEvenWithAutoApproval(t *testing.T) {
	e, x := withServers(t, true)
	e.change(func(s *agent.Settings) { s.Ask = agent.AskNever })
	e.asks.always = true
	e.model.turns = []agent.Response{toolUse("tu_1", "ext__notes__find", `{}`)}
	run(t, e, "Find my notes")
	if len(e.asks.asked) != 1 || len(e.asks.passed) != 0 {
		t.Fatalf("auto-approval passed an ask tool: asked %+v, passed %+v", e.asks.asked, e.asks.passed)
	}
	if a := e.asks.asked[0]; !a.OnlyOwner || a.GrantKey != "" {
		t.Fatalf("a standing grant could cover it: %+v", a)
	}
	if x.count() != 1 {
		t.Fatalf("%d calls", x.count())
	}
}

func TestWithoutAskAutoApprovalStillWorks(t *testing.T) {
	e, x := withServers(t, false)
	e.change(func(s *agent.Settings) { s.Ask = agent.AskNever })
	e.model.turns = []agent.Response{toolUse("tu_1", "ext__notes__find", `{}`)}
	run(t, e, "Find my notes")
	if len(e.asks.asked) != 0 || x.count() != 1 {
		t.Fatalf("asked %+v, %d calls", e.asks.asked, x.count())
	}
}

func TestAClientChatGuessingAnMCPToolAsksNobody(t *testing.T) {
	x := &mcpServers{offers: []mcpclient.Offer{{Server: "notes", Tool: "find", Schema: json.RawMessage(`{"type":"object","properties":{}}`), Mutates: true, Ask: true}}}
	tok := &tokens{live: map[string]auth.Principal{"tok_a": {Kind: "token", TokenID: "tok_a", Name: "Client", Mode: auth.ModeLite, ChatRights: auth.ChatAgent, Scopes: []string{"agent.chat"}}}}
	e := bareWith(t, false, func(d *agent.Deps) { d.Token = tok.get; d.Box.SetExternal(x) })
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key-main"}); err != nil {
		t.Fatal(err)
	}
	e.change(func(s *agent.Settings) { s.Scopes = append(s.Scopes, toolbox.ExternalScope) })
	e.model.turns = []agent.Response{toolUse("tu_1", "ext__notes__find", `{}`)}
	cl := agent.Clients{S: e.svc}
	c := toolbox.Caller{Kind: "token", ID: "tok_a", Lite: true, Can: tok.live["tok_a"].Can, Holds: tok.live["tok_a"].Holds}
	v, err := cl.Send(t.Context(), c, "", "Find my notes")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Status(t.Context(), c, v.Chat, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if len(e.asks.asked)+len(e.asks.later) != 0 || x.count() != 0 {
		t.Fatalf("asked %+v %+v, %d calls", e.asks.asked, e.asks.later, x.count())
	}
	if slices.ContainsFunc(e.model.seen[0].Tools, func(d agent.ToolDef) bool { return strings.HasPrefix(d.Name, "ext__") }) {
		t.Fatal("offered to a client's chat")
	}
}
