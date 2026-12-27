package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

type hungryAI struct {
	ai.Service
	calls   int
	notices int
}

func (h *hungryAI) Text(context.Context, ai.Caller, ai.TextCall) (string, int64, error) {
	h.calls++
	return "ok", skills.VisitorTokens/2 + 1, nil
}

// ownEngine fails the test when something of a visitor reaches the engine of the owner's skills.
type ownEngine struct {
	scripthost.Engine
	t *testing.T
}

func (o ownEngine) Call(context.Context, scripthost.Files, string, string, json.RawMessage, bool, scripthost.Env) (json.RawMessage, error) {
	o.t.Error("a visitor's call ran beside the owner's")
	return nil, scripthost.ErrUnavailable
}

type watched struct {
	scripthost.Engine
	modules []string
}

func (w *watched) Call(ctx context.Context, files scripthost.Files, entry, fn string, params json.RawMessage, mutates bool, env scripthost.Env) (json.RawMessage, error) {
	w.modules = w.modules[:0]
	for name := range env.Modules {
		w.modules = append(w.modules, name)
	}
	slices.Sort(w.modules)
	if env.Limits.Timeout > skills.VisitorTimeout || env.Run != nil {
		return nil, errors.New("a visitor's run has more than it may")
	}
	return w.Engine.Call(ctx, files, entry, fn, params, mutates, env)
}

const pageSource = `import { fn, ai, http, kv, notify, s, signin, agent } from "popcan"
export const ask = fn({ needs: ["ai"] }, () => ai.text({ prompt: "Hi" }))
export const big = fn({}, () => "x".repeat(70000))
export const quiet = fn({}, () => { kv.set("a", 1); return 1 })
export const key = fn({ needs: ["net"] }, () => http.fetch("https://api.example.com/", { key: { slot: "main" } }))
export const browser = fn({ needs: ["net"], mutates: true }, () => http.fetch("https://api.example.com/", { via: "browser" }))
export const enter = fn({ mutates: true }, () => signin.request({ app: "com.example.shop", fields: ["password"], reason: "x" }))
export const hand = fn({ mutates: true }, () => agent.handoff("help"))
export const tell = fn({ needs: ["notify"], mutates: true }, () => { for (let i = 0; i < 15; i++) notify.send("Booked"); return 1 })
export const slow = fn({ timeout: 600000 }, () => 1)
`

func pageService(t *testing.T) (*skills.Service, *hungryAI, *watched, *skills.Program) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	models, engine := &hungryAI{}, &watched{Engine: runnertest.New(t)}
	p := &skills.Program{Version: "v1", Source: pageSource, Hosts: []string{"api.example.com"}}
	for name, needs := range map[string][]string{"ask": {"ai"}, "big": nil, "quiet": nil, "key": {"net"}, "browser": {"net"}, "enter": nil, "hand": nil, "slow": nil, "tell": {"notify"}} {
		p.Functions = append(p.Functions, scripthost.FnSpec{Name: name, Needs: needs, Mutates: name == "enter" || name == "hand", Timeout: 600_000})
	}
	svc := skills.New(skills.MemoryRepo(clock), st.Q, ownEngine{engine, t}, skills.Deps{AI: models, Notify: func(context.Context, string, string, string) error { models.notices++; return nil }}, clock)
	svc.SetVisitors(skills.Visitors{Engine: engine, Program: func(_ context.Context, page string) (skills.Program, error) {
		if page != "poll" {
			return skills.Program{}, skills.ErrNotFound
		}
		return *p, nil
	}})
	return svc, models, engine, p
}

func visitorOf(p *skills.Program, page string) skills.Caller {
	c := skills.Caller{Kind: skills.CallerVisitor, ID: "v_1", List: map[string]skills.FunctionRights{}}
	for name, r := range p.Rights() {
		c.List["public/"+page+"#"+name] = r
	}
	return c
}

func TestAVisitorsRunHasOnlyWhatItsPageMayHave(t *testing.T) {
	t.Parallel()
	svc, _, engine, p := pageService(t)
	c := visitorOf(p, "poll")
	for fn, ok := range map[string]bool{"slow": true, "big": false, "quiet": false, "key": false, "browser": false, "enter": false, "hand": false} {
		out, err := svc.Call(t.Context(), c, "public/poll#"+fn, nil, skills.Hooks{})
		if (err == nil) != ok || errors.Is(err, skills.ErrHandoff) || errors.Is(err, skills.ErrWaiting) {
			t.Errorf("%s: %.40s %v", fn, out, err)
		}
	}
	if want := []string{"ai", "calendar", "http", "image", "mail", "notify", "sms"}; !slices.Equal(engine.modules, want) {
		t.Errorf("%v", engine.modules)
	}
	for _, ref := range []string{"public/other#slow", "public/poll#nope", "public/../poll#slow", "public/#slow", "poll#slow", "public/poll"} {
		if _, err := svc.Call(t.Context(), visitorOf(p, "other"), ref, nil, skills.Hooks{}); err == nil {
			t.Errorf("%s ran", ref)
		}
	}
	p.Functions = append(slices.Clone(p.Functions), scripthost.FnSpec{Name: "added"})
	p.Hosts = append(p.Hosts, "evil.example.com")
	if _, err := svc.Call(t.Context(), c, "public/poll#key", nil, skills.Hooks{}); !errors.Is(err, skills.ErrNewRights) {
		t.Errorf("a site that is not on the list: %v", err)
	}
	if _, err := svc.Call(t.Context(), c, "public/poll#added", nil, skills.Hooks{}); !errors.Is(err, skills.ErrDenied) {
		t.Errorf("a function that is not on the list: %v", err)
	}
}

func TestVisitorsShareOneBudgetForModels(t *testing.T) {
	t.Parallel()
	svc, models, _, p := pageService(t)
	for i, ok := range []bool{true, true, false, false} {
		c := visitorOf(p, "poll")
		c.ID = strings.Repeat("v", i+1)
		if _, err := svc.Call(t.Context(), c, "public/poll#ask", nil, skills.Hooks{}); (err == nil) != ok {
			t.Errorf("call %d: %v", i, err)
		}
	}
	if models.calls != 2 {
		t.Errorf("%d calls reached the models", models.calls)
	}
}

func TestWhatNoPageMayHave(t *testing.T) {
	t.Parallel()
	for _, need := range []string{"mail", "sms", "db:read:shop", "codes", "notifications", "devices", "devices.shell", "devices.control", "web", "apps:com.example.shop", "appdata:com.example.shop", "stash.otp:shop", "traffic", "calls", "wallet", "mcp:notes"} {
		if skills.NotForVisitors(scripthost.FnSpec{Needs: []string{need}}) == "" {
			t.Errorf("a page may have %s", need)
		}
	}
	for _, risk := range []string{"pays", "deletes", "signsIn"} {
		if skills.NotForVisitors(scripthost.FnSpec{Risk: []string{risk}}) == "" {
			t.Errorf("a page may be marked %s", risk)
		}
	}
	if skills.NotForVisitors(scripthost.FnSpec{Source: &scripthost.SourceSpec{}}) == "" {
		t.Error("a source passes as a server function")
	}
	for _, f := range []scripthost.FnSpec{{}, {Needs: []string{"db", "net", "mail.send"}, Risk: []string{"sends"}}} {
		if why := skills.NotForVisitors(f); why != "" {
			t.Error(why)
		}
	}
}

func TestAPageCannotFloodTheOwnerWithNotices(t *testing.T) {
	t.Parallel()
	svc, owner, _, p := pageService(t)
	for range 3 {
		if _, err := svc.Call(t.Context(), visitorOf(p, "poll"), "public/poll#tell", nil, skills.Hooks{}); err != nil {
			t.Fatal(err)
		}
	}
	if owner.notices != skills.VisitorNotices {
		t.Errorf("%d notices", owner.notices)
	}
}
