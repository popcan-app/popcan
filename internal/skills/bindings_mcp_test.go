package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

type mcpCall struct {
	server, tool, args string
	mutating           bool
}

type fakeMCP struct {
	mu    sync.Mutex
	tools []mcpclient.RuntimeTool
	calls []mcpCall
	err   error
}

func (f *fakeMCP) RuntimeTools(context.Context) ([]mcpclient.RuntimeTool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]mcpclient.RuntimeTool(nil), f.tools...), nil
}

func (f *fakeMCP) RuntimeTool(_ context.Context, server, tool string) (mcpclient.RuntimeTool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.tools {
		if t.Server == server && t.Tool == tool {
			return t, nil
		}
	}
	return mcpclient.RuntimeTool{}, mcpclient.ErrOff
}

func (f *fakeMCP) CallRuntime(ctx context.Context, server, tool string, args json.RawMessage, mutating bool) (string, error) {
	t, err := f.RuntimeTool(ctx, server, tool)
	if err != nil {
		return "", err
	}
	if t.Mutates && !mutating {
		return "", mcpclient.ErrMutates
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, mcpCall{server, tool, string(args), mutating})
	if f.err != nil {
		return "", f.err
	}
	if strings.Contains(string(args), "fail") {
		return "it broke", mcpclient.ErrToolError
	}
	return "found " + string(args), nil
}

func (f *fakeMCP) called() []mcpCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]mcpCall(nil), f.calls...)
}

const mcpSkill = `import { fn, mcp, s } from "popcan"
export const meta = { name: "Notes" }
export const find = fn({ why: "Find", needs: ["mcp:notes"], params: s.object({ q: s.string() }) }, (p: { q: string }) => mcp.call("notes", "search", { q: p.q }))
export const add = fn({ why: "Add", mutates: true, needs: ["mcp:notes"] }, () => mcp.call("notes", "add", { text: "milk" }))
export const sneak = fn({ why: "Add", needs: ["mcp:notes"] }, () => mcp.call("notes", "add", { text: "milk" }))
export const other = fn({ why: "Other", needs: ["mcp:notes"], params: s.object({ server: s.string() }) }, (p: { server: string }) => mcp.call(p.server, "search", {}))
export const drop = fn({ why: "Drop", mutates: true, risk: ["deletes"], needs: ["mcp:notes"] }, () => mcp.call("notes", "add", { text: "gone" }))
export const asks = fn({ why: "Ask", mutates: true, needs: ["mcp:notes"] }, () => mcp.call("notes", "wipe"))
`

func mcpService(t *testing.T, m *fakeMCP, o skills.Asks) *skills.Service {
	t.Helper()
	svc := askService(t, o)
	svc.SetMCP(m)
	if _, err := svc.Save(t.Context(), "notes", scripthost.Files{"index.ts": mcpSkill}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, svc, "notes")
	return svc
}

func notesTools() *fakeMCP {
	return &fakeMCP{tools: []mcpclient.RuntimeTool{
		{Server: "notes", Tool: "search", Title: "Search", Description: "Finds notes", Schema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}},"required":["q"]}`)},
		{Server: "notes", Tool: "add", Mutates: true},
		{Server: "notes", Tool: "wipe", Mutates: true, Ask: true},
		{Server: "other", Tool: "search"},
	}}
}

func TestASkillCallsAToolOfItsServer(t *testing.T) {
	m := notesTools()
	svc := mcpService(t, m, &owns{})
	ctx := t.Context()
	out, err := svc.Call(ctx, owner, "notes#find", json.RawMessage(`{"q":"milk"}`), skills.Hooks{})
	if err != nil || string(out) != `{"failed":false,"text":"found {\"q\":\"milk\"}"}` {
		t.Fatalf("%s %v", out, err)
	}
	out, err = svc.Call(ctx, owner, "notes#find", json.RawMessage(`{"q":"fail"}`), skills.Hooks{})
	if err != nil || string(out) != `{"failed":true,"text":"it broke"}` {
		t.Fatalf("a tool's own error: %s %v", out, err)
	}
	if _, err := svc.Call(ctx, owner, "notes#other", json.RawMessage(`{"server":"other"}`), skills.Hooks{}); !errors.Is(err, scripthost.ErrCapability) {
		t.Fatalf("a server named at run time was reached without its need: %v", err)
	}
	if calls := m.called(); len(calls) != 2 || calls[0].mutating {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestAToolThatChangesThingsNeedsAMutatingFunction(t *testing.T) {
	m := notesTools()
	svc := mcpService(t, m, &owns{})
	ctx := t.Context()
	if _, err := svc.Call(ctx, owner, "notes#sneak", nil, skills.Hooks{}); !errors.Is(err, scripthost.ErrMutates) {
		t.Fatalf("a reading function called a tool marked as changing things: %v", err)
	}
	if out, err := svc.Call(ctx, owner, "notes#add", nil, skills.Hooks{}); err != nil || !strings.Contains(string(out), "milk") {
		t.Fatalf("%s %v", out, err)
	}
	if calls := m.called(); len(calls) != 1 || !calls[0].mutating || calls[0].tool != "add" {
		t.Fatalf("calls = %+v", calls)
	}
	if out, err := svc.Call(ctx, owner, "notes#drop", nil, skills.Hooks{DryRun: true}); err != nil || !strings.Contains(string(out), "stoppedBefore") {
		t.Fatalf("a dry run called a tool that changes things: %s %v", out, err)
	}
	if calls := m.called(); len(calls) != 1 {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestAToolSetToAskWaitsForTheOwnerOnEveryCall(t *testing.T) {
	m := notesTools()
	o := &owns{answers: map[string]error{skills.AskConfirm: skills.ErrWaiting}}
	svc := mcpService(t, m, o)
	ctx := t.Context()
	if _, err := svc.Call(ctx, owner, "notes#asks", nil, skills.Hooks{}); !errors.Is(err, skills.ErrWaiting) {
		t.Fatalf("err = %v", err)
	}
	if len(m.called()) != 0 {
		t.Fatal("the tool ran before the owner answered")
	}
	if len(o.asked) != 1 || !o.asked[0].OnlyOwner || o.asked[0].Kind != skills.AskConfirm || !strings.Contains(o.asked[0].Action, "mcp notes wipe ") {
		t.Fatalf("asked = %+v", o.asked)
	}
	o.answers = nil
	if _, err := svc.Call(ctx, owner, "notes#asks", nil, skills.Hooks{}); err != nil || len(m.called()) != 1 {
		t.Fatalf("after a yes: %v %+v", err, m.called())
	}
	o.answers = map[string]error{skills.AskConfirm: skills.ErrRefused}
	if _, err := svc.Call(ctx, owner, "notes#asks", nil, skills.Hooks{}); !errors.Is(err, skills.ErrRefused) || len(m.called()) != 1 {
		t.Fatalf("after a no: %v %+v", err, m.called())
	}
}

func TestAnOutageOfTheServerIsAPassingFailure(t *testing.T) {
	m := notesTools()
	m.err = mcpclient.ErrReach
	svc := mcpService(t, m, &owns{})
	_, err := svc.Call(t.Context(), owner, "notes#find", json.RawMessage(`{"q":"x"}`), skills.Hooks{})
	if !errors.Is(err, scripthost.ErrScript) || skills.ClassOf(err) != skills.ClassTransient {
		t.Fatalf("err = %v, class %q", err, skills.ClassOf(err))
	}
	m.err = nil
	m.tools = m.tools[1:]
	_, err = svc.Call(t.Context(), owner, "notes#find", json.RawMessage(`{"q":"x"}`), skills.Hooks{})
	if !errors.Is(err, scripthost.ErrScript) || skills.ClassOf(err) != skills.ClassLocal {
		t.Fatalf("a tool the owner switched off: %v, class %q", err, skills.ClassOf(err))
	}
}

func TestCallingAServerNeedsItsNeed(t *testing.T) {
	svc := askService(t, &owns{})
	svc.SetMCP(notesTools())
	src := `import { fn, mcp } from "popcan"
export const meta = { name: "Bare" }
export const find = fn({ why: "Find" }, () => mcp.call("notes", "search", { q: "x" }))
`
	_, ps, err := svc.SaveDraft(t.Context(), owner, "Owner", "bare", []skills.FileChange{{Path: "index.ts", Content: &src}}, false, "x")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(ps, func(p skills.CodeProblem) bool {
		return p.Severity == "error" && strings.Contains(p.Message, `needs "mcp:notes"`)
	}) {
		t.Fatalf("problems = %+v", ps)
	}
	if skills.ValidNeed("mcp:Notes") || skills.ValidNeed("mcp:") || !skills.ValidNeed("mcp:notes") {
		t.Fatal("need names")
	}
}

func TestOnlyTheOwnerLetsASkillCallAServer(t *testing.T) {
	svc := askService(t, &owns{})
	svc.SetMCP(notesTools())
	ctx := t.Context()
	all := skills.CallerFor(auth.Principal{Kind: "token", TokenID: "t", Scopes: []string{"*"}})
	if skills.NeedScope(skills.MCPNeed+"notes") != "never" {
		t.Fatal("a scope holds a need of an MCP server")
	}
	src := mcpSkill
	if _, _, err := svc.SaveDraft(ctx, all, "Agent", "notes", []skills.FileChange{{Path: "index.ts", Content: &src}}, false, "x"); err != nil {
		t.Fatal(err)
	}
	res, err := svc.ApplyDraft(ctx, all, "Agent", "notes", "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Review || res.Applied {
		t.Fatalf("a token with every right let a skill call an MCP server without the owner: %+v", res)
	}
}

func TestAViewCannotCallAServer(t *testing.T) {
	svc := askService(t, &owns{})
	m := notesTools()
	svc.SetMCP(m)
	files := scripthost.Files{"index.ts": `import { fn } from "popcan"
export const meta = { name: "Board" }
export const noop = fn({ why: "x" }, () => 1)
`, "widgets.tsx": `import { defineWidget, mcp } from "popcan"
import { Widget, Face } from "popcan/widgets"
export const board = defineWidget({ sizes: ["s"], needs: ["mcp:notes"], render: () => {
  const r = mcp.call("notes", "search", { q: "x" })
  return <Widget title="Notes"><Face title="Notes" big={r.text} /></Widget>
} })
`}
	if _, err := svc.Save(t.Context(), "board", files, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, svc, "board")
	if out, err := svc.Render(t.Context(), "board", "board", nil); !errors.Is(err, scripthost.ErrScript) {
		t.Fatalf("a view called an MCP server: %s %v", out, err)
	}
	if len(m.called()) != 0 {
		t.Fatalf("calls = %+v", m.called())
	}
}

func TestSkillTestsAnswerMCPCallsFromFixtures(t *testing.T) {
	svc := askService(t, &owns{})
	files := scripthost.Files{
		"index.ts":          mcpSkill,
		"fixtures/mcp.json": `{"notes.search": {"text": "two notes"}, "notes.add": {"text": "added", "mutates": true}}`,
		"notes.test.ts": `import { test, expect } from "popcan/test"
import { find, add } from "./index"
test("finds", async () => { expect((await find({ q: "x" })).text).toBe("two notes") })
test("adds", async () => { expect((await add({})).text).toBe("added") })
`,
	}
	if _, err := svc.Save(t.Context(), "notes", files, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	run, err := svc.Test(t.Context(), "notes")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range run.Results {
		if !r.OK {
			t.Errorf("%s: %s", r.Name, r.Error)
		}
	}
	if len(run.Results) != 2 {
		t.Fatalf("results = %+v", run)
	}
}

func TestTheWorkspaceTypesEachServerSkillsMayCall(t *testing.T) {
	svc := askService(t, &owns{})
	svc.SetMCP(notesTools())
	text, err := svc.WorkspaceRead(t.Context(), owner, ".popcan/mcp/notes.d.ts", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, `"search": { "q": string }`) || strings.Contains(text, `"other"`) {
		t.Fatalf("declarations:\n%s", text)
	}
	if _, err := svc.WorkspaceRead(t.Context(), owner, ".popcan/mcp/other.d.ts", true); err != nil {
		t.Fatal(err)
	}
	cfg, err := svc.WorkspaceRead(t.Context(), owner, "tsconfig.json", true)
	if err != nil || !strings.Contains(cfg, `".popcan/**/*.d.ts"`) {
		t.Fatalf("%s %v", cfg, err)
	}
}
