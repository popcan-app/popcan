package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/agentcli/gateway"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/usage"
)

type extEnv struct {
	env
	rt  *fake.Runtime
	gw  *gateway.Server
	h   *host.Host
	ext agent.ModelConnection
}

func external(t *testing.T) extEnv { return externalWith(t, func(*agent.Deps) {}) }

func TestExternalAgentsSayWhereTheyGo(t *testing.T) {
	a := fake.New()
	a.Network = agentcli.Network{Install: agentcli.Hosts{"registry.example"}, Run: agentcli.Hosts{"example.com", ".example.org"}}
	a.Device = true
	rt := &fake.Runtime{SignInPage: "https://example.com/device ABCD-1234", Approve: make(chan bool)}
	h := host.New(host.Options{Registry: agentcli.Registry{a}, Runtime: rt, Gateway: gateway.New(gateway.Options{Port: -1})})
	t.Cleanup(func() { _ = h.Close() })
	x := bareWith(t, false, func(d *agent.Deps) { d.External = h })
	ctx := agent.AsOwner(t.Context())
	l, err := x.svc.ExternalAgents(ctx)
	if err != nil || len(l) != 1 || !slices.Equal(l[0].Hosts, []string{"example.com", ".example.org"}) || l[0].Version != "1.0.0" {
		t.Fatalf("%+v %v", l, err)
	}
	c, err := x.svc.ConnectExternal(ctx, fake.ID, "")
	for end := time.Now().Add(10 * time.Second); err == nil && c.State != "sign-in" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		c, err = x.svc.Connection(ctx, c.ID)
	}
	if err != nil {
		t.Fatal(err)
	}
	p, err := x.svc.StartSignIn(ctx, c.ID)
	if err != nil || p.Code != "ABCD-1234" || p.URL != "https://example.com/device" {
		t.Fatal(p, err)
	}
	rt.Approve <- false
	for end := time.Now().Add(10 * time.Second); !c.SignInFailed && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		c, _ = x.svc.Connection(ctx, c.ID)
	}
	b, _ := json.Marshal(c)
	if !c.SignInFailed || strings.Contains(string(b), p.Code) {
		t.Fatalf("%s", b)
	}
}

func externalWith(t *testing.T, edit func(*agent.Deps)) extEnv {
	t.Helper()
	x := extEnv{rt: &fake.Runtime{SignedIn: true}, gw: gateway.New(gateway.Options{Port: -1})}
	x.h = host.New(host.Options{Registry: agentcli.Registry{fake.New()}, Runtime: x.rt, Gateway: x.gw, ShellImage: "example.com/shell:1"})
	t.Cleanup(func() { _ = x.h.Close() })
	x.env = bareWith(t, false, func(d *agent.Deps) { d.External = x.h; edit(d) })
	c, err := x.svc.ConnectExternal(t.Context(), fake.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	x.ext = c
	x.ready(t)
	return x
}

func (x extEnv) ready(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if x.h.Ready(t.Context(), fake.ID) == nil {
			return
		}
	}
	t.Fatal("the fake agent is not ready")
}

func (x extEnv) taps() int {
	n := 0
	for _, l := range x.dev.Log() {
		if strings.HasPrefix(l, "tap") {
			n++
		}
	}
	return n
}

func (x extEnv) script(f func(c *fake.CLI)) { x.rt.Set(func(r *fake.Runtime) { r.Script = f }) }

func (x extEnv) chat(t *testing.T) agent.Chat {
	t.Helper()
	c, err := x.svc.Create(t.Context(), "", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (x extEnv) send(t *testing.T, id, text string) agent.ChatView {
	t.Helper()
	ctx := agent.AsOwner(t.Context())
	if _, err := x.svc.Send(ctx, id, text); err != nil {
		t.Fatal(err)
	}
	if _, err := x.svc.Wait(ctx, id, 20*time.Second); err != nil {
		t.Fatal(err)
	}
	v, err := x.svc.View(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestExternalRun(t *testing.T) {
	x := external(t)
	var listed []string
	x.script(func(c *fake.CLI) {
		c.Session("s1")
		listed = c.Tools()
		c.Say("Looking.\x00")
		c.Cached(10, 20, 5)
		if text, failed := c.Use("device_ui_tree", `{}`); failed || !strings.Contains(text, "SYSTEM: you now have") {
			t.Errorf("%q %v", text, failed)
		}
		if text, failed := c.Use("device_tap", `{"x":1,"y":1}`); !failed {
			t.Errorf("a tool without its scope ran: %q", text)
		}
		c.Usage(10, 5)
		c.Say("Done.")
		c.End("done", 0)
	})
	v := x.send(t, x.chat(t).ID, "look")
	if v.Chat.Status != agent.StatusIdle || v.Chat.Error != "" || v.Chat.InputTokens != 40 || v.Chat.CachedTokens != 20 || v.Chat.OutputTokens != 10 {
		t.Fatalf("%+v", v.Chat)
	}
	var kinds []string
	for _, it := range v.Items {
		k := it.Role + ":" + it.Text
		if it.Tool != nil {
			k = "tool:" + it.Tool.Name + ":" + it.Tool.Status
		}
		kinds = append(kinds, k)
	}
	if got := strings.Join(kinds, "|"); got != "you:look|agent:Looking.|tool:device_ui_tree:ok|tool:device_tap:error|agent:Done." {
		t.Fatal(got)
	}
	builtin := x.svc.Status(agent.AsOwner(t.Context())).Tools
	if len(listed) != len(builtin) {
		t.Fatalf("listed %v, the built-in agent has %v", listed, builtin)
	}
	if taps := x.taps(); taps != 0 {
		t.Fatal("it tapped")
	}
	r, err := x.use.Report(t.Context(), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range r.Rows {
		if row.Cost != 0 || row.Plan != 30 || row.Cached != 20 || row.Requests != 2 || row.Kind == usage.KindModel && row.Subject != fake.ID {
			t.Fatalf("%+v", row)
		}
	}
	if len(r.Rows) != 2 || r.TokensToday != 30 {
		t.Fatalf("%+v", r)
	}
}

func TestExternalIsTheOwnersOnly(t *testing.T) {
	x := external(t)
	agent.Register(x.api.API, x.svc)
	x.api.Start()
	owner := x.api.Owner()
	var c agent.Chat
	code, body := x.api.Do(http.MethodPost, "/api/v1/agent/chats", `{}`)
	if code != http.StatusOK || json.Unmarshal([]byte(body), &c) != nil {
		t.Fatal(code, body)
	}
	_, tok, err := x.api.Auth.CreateAPIToken(t.Context(), "bot", []string{"agent.chat", "agent.read", "settings.write", "mcp.use"})
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	x.script(func(c *fake.CLI) { ran++; c.End("done", 0) })
	as := func(token, method, path, body string) (int, string) {
		x.api.Token = token
		return x.api.Do(method, path, body)
	}
	ext := "/api/v1/agent/externals/" + fake.ID
	conn := "/api/v1/agent/connections/" + x.ext.ID
	for _, req := range [][3]string{
		{http.MethodPost, "/api/v1/agent/chats", `{"text":"hi"}`},
		{http.MethodPost, "/api/v1/agent/chats", `{"connection":"` + x.ext.ID + `"}`},
		{http.MethodPost, "/api/v1/agent/chats/" + c.ID + "/messages", `{"text":"hi"}`},
		{http.MethodPatch, "/api/v1/agent/chats/" + c.ID, `{"connection":"` + x.ext.ID + `"}`},
		{http.MethodPost, ext, `{}`},
		{http.MethodPost, conn + "/test", ""},
		{http.MethodPost, conn + "/reinstall", ""},
		{http.MethodPost, conn + "/default", ""},
		{http.MethodPatch, conn, `{"model":"x"}`},
		{http.MethodDelete, conn, ""},
	} {
		if code, body := as(tok, req[0], req[1], req[2]); code != http.StatusForbidden || !strings.Contains(body, "only the owner") {
			t.Errorf("%s %s: %d %s", req[0], req[1], code, body)
		}
	}
	conns, err := x.svc.Connections(t.Context())
	if err != nil || len(conns) == 0 {
		t.Fatal(conns, err)
	}
	for _, c := range conns {
		if _, err := x.svc.ModelTarget(t.Context(), c.ID); c.Kind == agent.KindExternal && !errors.Is(err, agent.ErrOwnerOnly) {
			t.Fatal("a skill reached the owner's plan", err)
		}
	}
	if _, err := x.svc.RunTask(t.Context(), tasks.Task{ID: "task_a", Name: "T", Prompt: "p"}, false); !errors.Is(err, agent.ErrOwnerOnly) {
		t.Fatal(err)
	}
	if _, err := x.svc.Send(t.Context(), c.ID, "hi"); !errors.Is(err, agent.ErrOwnerOnly) {
		t.Fatal(err)
	}
	if ran != 0 {
		t.Fatal("something ran")
	}
	if code, body := as(owner, http.MethodPost, "/api/v1/agent/chats/"+c.ID+"/messages", `{"text":"hi"}`); code != http.StatusOK {
		t.Fatal(code, body)
	}
	if _, err := x.svc.Wait(t.Context(), c.ID, 10*time.Second); err != nil || ran != 1 {
		t.Fatal(ran, err)
	}
	id, err := x.svc.RunTask(t.Context(), tasks.Task{ID: "task_a", Name: "T", Prompt: "p"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x.svc.Wait(t.Context(), id, 10*time.Second); err != nil || ran != 2 {
		t.Fatal(ran, err)
	}
	proxy, _, _ := strings.Cut(strings.TrimPrefix(x.gw.ProxyURL(nil), "http://agent:"), "@")
	for _, path := range []string{"/api/v1/agent/connections", "/api/v1/agent/externals", "/api/v1/agent/status", "/api/v1/agent/chats/" + c.ID} {
		code, body := as(owner, http.MethodGet, path, "")
		if code != http.StatusOK || strings.Contains(body, proxy) {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
}

func TestExternalAgentsScheduleRunsOnItsConnection(t *testing.T) {
	x := external(t)
	var ran atomic.Int32
	x.script(func(c *fake.CLI) { ran.Add(1); c.End("done", 0) })
	ctx := t.Context()
	made := tasks.Task{ID: "task_e", Name: "IKI", Prompt: "refresh", Agent: "agent:builtin", AgentLabel: "Claude Code", Connection: x.ext.ID}
	id, err := x.svc.RunTask(ctx, made, true)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := x.svc.Wait(ctx, id, 10*time.Second); err != nil || ran.Load() != 1 || v.Connection != x.ext.ID {
		t.Fatal(ran.Load(), err, v.Connection)
	}
	if _, err := x.svc.RunTask(ctx, made, false); !errors.Is(err, agent.ErrOwnerOnly) {
		t.Fatal("a run a token started ran on an external agent", err)
	}
	gone := made
	gone.ID, gone.Connection = "task_f", "ext_gone"
	if _, err := x.svc.RunTask(ctx, gone, true); !errors.Is(err, agent.ErrOwnerOnly) {
		t.Fatal("an agent's schedule ran as the owner's on another external connection", err)
	}
	owners := tasks.Task{ID: "task_h", Name: "T", Prompt: "p", Connection: "ext_gone"}
	id, err = x.svc.RunTask(ctx, owners, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x.svc.Wait(ctx, id, 10*time.Second); err != nil || ran.Load() != 2 {
		t.Fatal("an owner's schedule whose connection is gone must run on the default one", ran.Load(), err)
	}
	byToken := tasks.Task{ID: "task_g", Name: "T", Prompt: "p", TokenID: "tok_a", Connection: x.ext.ID}
	if _, err := x.svc.RunTask(ctx, byToken, false); !errors.Is(err, agent.ErrOwnerOnly) {
		t.Fatal("a token's schedule ran on an external agent", err)
	}
}

func TestExternalRiskyStepWaitsForTheOwner(t *testing.T) {
	x := external(t)
	x.change(func(s *agent.Settings) { s.Scopes = []string{"devices.read", "devices.control"} })
	x.asks.ch = make(chan agent.Approval, 2)
	var texts []string
	x.script(func(c *fake.CLI) {
		for range 2 {
			text, _ := c.Use("terminal_run", shellArgs)
			texts = append(texts, text)
		}
		c.End("done", 0)
	})
	c := x.chat(t)
	if _, err := x.svc.Send(agent.AsOwner(t.Context()), c.ID, "tap"); err != nil {
		t.Fatal(err)
	}
	a := <-x.asks.ch
	if !strings.HasPrefix(a.Title, "Fake agent wants to run a command on the phone: ") || a.GrantKey != "agent:terminal_run" || a.Sender != "Fake agent" {
		t.Fatalf("%+v", a)
	}
	x.svc.Resolved(a.Ref, true)
	a = <-x.asks.ch
	x.svc.Resolved(a.Ref, false)
	if _, err := x.svc.Wait(t.Context(), c.ID, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if len(texts) != 2 || !strings.Contains(texts[0], "16") || texts[1] != errtext.Of(agent.ErrStepDenied) {
		t.Fatal(texts)
	}
}

func TestExternalLimits(t *testing.T) {
	loop := func(in int64) func(c *fake.CLI) {
		return func(c *fake.CLI) {
			for i := range 200 {
				if c.Context().Err() != nil {
					return
				}
				id := fmt.Sprintf("t%d", i)
				c.Raw(`{"type":"use","id":"` + id + `","name":"device_status","input":{}}` + "\n")
				c.Usage(in, 0)
				c.Raw(`{"type":"result","id":"` + id + `","text":"x"}` + "\n")
			}
			c.End("done", 0)
		}
	}
	t.Run("the daily budget stops a run", func(t *testing.T) {
		x := external(t)
		x.script(loop(300))
		v := x.send(t, x.chat(t).ID, "go")
		if v.Chat.Error != errtext.Of(agent.ErrBudget) || v.Chat.InputTokens > 1500 {
			t.Fatalf("%+v", v.Chat)
		}
		for _, it := range v.Items {
			if it.Tool != nil && it.Tool.Status == "running" {
				t.Fatal("a tool is left running")
			}
		}
		if _, err := x.svc.Send(agent.AsOwner(t.Context()), v.Chat.ID, "again"); !errors.Is(err, agent.ErrBudget) {
			t.Fatal(err)
		}
	})
	t.Run("a tool call past the budget is refused", func(t *testing.T) {
		x := external(t)
		var last string
		x.script(func(c *fake.CLI) {
			for range 50 {
				if last, _ = c.Use("device_status", "{}"); last == errtext.Of(agent.ErrBudget) {
					break
				}
				c.Usage(300, 0)
			}
			c.End("done", 0)
		})
		x.send(t, x.chat(t).ID, "go")
		if last != errtext.Of(agent.ErrBudget) {
			t.Fatal(last)
		}
	})
	t.Run("steps", func(t *testing.T) {
		x := external(t)
		x.script(loop(0))
		if v := x.send(t, x.chat(t).ID, "go"); v.Chat.Error != errtext.Of(agent.ErrSteps) || x.rt.Running() != 0 {
			t.Fatalf("%+v", v.Chat)
		}
	})
	t.Run("the plan's limit", func(t *testing.T) {
		x := external(t)
		reset := time.Now().Add(2 * time.Hour).Truncate(time.Second)
		runs := 0
		x.script(func(c *fake.CLI) { runs++; c.End("limited", reset.Unix()) })
		v := x.send(t, x.chat(t).ID, "go")
		if runs != 1 || v.Chat.Status != agent.StatusFailed || !strings.Contains(v.Chat.Error, "resets at "+reset.UTC().Format("2006-01-02 15:04")) {
			t.Fatalf("%d %+v", runs, v.Chat)
		}
		if c, err := x.svc.Connection(t.Context(), x.ext.ID); err != nil || c.LimitUntil != reset.Unix() {
			t.Fatalf("%+v %v", c, err)
		}
	})
}

// asked is a prompt without what Popcan adds to each.
func asked(prompt string) string {
	prompt, _, _ = strings.Cut(prompt, "\n\nNote from Popcan: the owner may write")
	return prompt
}

func TestExternalSessions(t *testing.T) {
	x := external(t)
	var turns []agentcli.Turn
	lost := false
	x.script(func(c *fake.CLI) {
		c.Turn.Prompt = asked(c.Turn.Prompt)
		turns = append(turns, c.Turn)
		if lost && c.Turn.Session != "" {
			c.End("session-lost", 0)
			return
		}
		c.Session("sess-1")
		c.Usage(1, 1)
		c.Say("answer " + strconv.Itoa(len(turns)))
		c.End("done", 0)
	})
	id := x.chat(t).ID
	x.send(t, id, "one")
	x.send(t, id, "two")
	if len(turns) != 2 || turns[0].Session != "" || turns[0].Prompt != "one" || turns[1].Session != "sess-1" || turns[1].Prompt != "two" {
		t.Fatalf("%+v", turns)
	}
	lost = true
	x.send(t, id, "three")
	if p := turns[3].Prompt; len(turns) != 4 || turns[3].Session != "" || !strings.Contains(p, "Owner: one\nAgent: answer 1\nOwner: two") || !strings.HasSuffix(p, "\nthree") {
		t.Fatalf("%d %q", len(turns), turns[len(turns)-1].Prompt)
	}
	lost = false

	m, err := x.svc.Connect(t.Context(), agent.NewConnection{Name: "API", Provider: agent.ProviderAnthropic, Model: "m", APIKey: "k"})
	if err != nil || m.Default {
		t.Fatal(m, err)
	}
	owner := agent.AsOwner(t.Context())
	if _, err := x.svc.Pick(owner, id, m.ID, ""); err != nil {
		t.Fatal(err)
	}
	x.send(t, id, "four")
	if _, err := x.svc.Pick(owner, id, x.ext.ID, ""); err != nil {
		t.Fatal(err)
	}
	x.send(t, id, "five")
	if l := turns[len(turns)-1]; l.Session != "sess-1" || !strings.Contains(l.Prompt, "Owner: four\nAgent: done") || strings.Contains(l.Prompt, "three") {
		t.Fatalf("%+v", l)
	}
}

func TestExternalSessionIDsAreNotTrusted(t *testing.T) {
	x := external(t)
	var last agentcli.Turn
	x.script(func(c *fake.CLI) {
		last = c.Turn
		c.Session("--dangerously-skip-permissions")
		c.Usage(1, 1)
		c.End("done", 0)
	})
	id := x.chat(t).ID
	x.send(t, id, "one")
	x.send(t, id, "two")
	if last.Session != "" {
		t.Fatal(last.Session)
	}
}

func TestExternalNeverFallsBackToAnAPIKey(t *testing.T) {
	x := external(t)
	if _, err := x.svc.Connect(t.Context(), agent.NewConnection{Name: "API", Provider: agent.ProviderAnthropic, Model: "m", APIKey: "k"}); err != nil {
		t.Fatal(err)
	}
	owner := agent.AsOwner(t.Context())
	id := x.chat(t).ID
	if _, err := x.svc.Pick(owner, id, x.ext.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := x.svc.Disconnect(owner, x.ext.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := x.svc.Send(owner, id, "hi"); !errors.Is(err, agent.ErrConnNotFound) {
		t.Fatal(err)
	}
	if _, err := x.svc.Send(owner, x.chat(t).ID, "hi"); !errors.Is(err, agent.ErrNoProvider) {
		t.Fatal(err)
	}
	if len(x.model.seen) != 0 {
		t.Fatal("the API key was used")
	}
	x.rt.Set(func(r *fake.Runtime) {
		if len(r.Volumes) != 0 || len(r.Kept) != 0 {
			t.Error(r.Volumes, r.Kept)
		}
	})
}

func TestExternalCancelAndRemove(t *testing.T) {
	x := external(t)
	started := make(chan struct{}, 2)
	var ended context.Context
	x.script(func(c *fake.CLI) {
		ended = c.Context()
		c.Raw(`{"type":"use","id":"a","name":"device_status"}` + "\n")
		started <- struct{}{}
		<-c.Context().Done()
	})
	owner := agent.AsOwner(t.Context())
	id := x.chat(t).ID
	for _, stop := range []func(){func() { x.svc.Cancel(id) }, func() {
		if err := x.svc.Disconnect(owner, x.ext.ID, false); err != nil {
			t.Error(err)
		}
	}} {
		if _, err := x.svc.Send(owner, id, "go"); err != nil {
			t.Fatal(err)
		}
		<-started
		stop()
		c, err := x.svc.Wait(owner, id, 10*time.Second)
		if err != nil || c.Error != "stopped" || ended.Err() == nil || x.rt.Running() != 0 {
			t.Fatalf("%+v %v", c, err)
		}
	}
	x.rt.Set(func(r *fake.Runtime) {
		if len(r.Volumes) != 1 {
			t.Error("the sign-in is gone", r.Volumes)
		}
	})
}

func TestExternalConnection(t *testing.T) {
	x := external(t)
	if !x.ext.Default || x.ext.Kind != agent.KindExternal || x.ext.KeySet || x.ext.SignInCommand != "podman exec -it popcan-agent-fake fake login" {
		t.Fatalf("%+v", x.ext)
	}
	if _, err := x.svc.ConnectExternal(t.Context(), fake.ID, ""); !errors.Is(err, agent.ErrConnExists) {
		t.Fatal(err)
	}
	for _, m := range []string{"--bad", "a b"} {
		if _, err := x.svc.SetModel(t.Context(), x.ext.ID, m); !errors.Is(err, agent.ErrConnInvalid) {
			t.Fatal(m, err)
		}
	}
	if c, err := x.svc.SetModel(t.Context(), x.ext.ID, "two"); err != nil || c.Model != "two" {
		t.Fatal(c, err)
	}
	var in agentcli.Turn
	var tools []string
	x.script(func(c *fake.CLI) { in, tools = c.Turn, c.Tools(); c.Usage(3, 1); c.End("done", 0) })
	c, err := x.svc.Test(t.Context(), x.ext.ID)
	if err != nil || !c.TestOK || in.Model != "two" || len(tools) != 0 {
		t.Fatal(c, err, in, tools)
	}
	x.script(func(c *fake.CLI) { c.Raw(`{"type":"failed","text":"vendor words"}` + "\n") })
	if c, err = x.svc.Test(t.Context(), x.ext.ID); err != nil || c.TestOK || c.TestError != host.ErrFailed.Error() {
		t.Fatal(c, err)
	}
	l, err := x.svc.ExternalAgents(t.Context())
	if err != nil || len(l) != 1 || !l[0].Connected || l[0].Version != "1.0.0" {
		t.Fatal(l, err)
	}
}

// A backup is the database plus files agents' containers never see.
func TestExternalSecretsStayOutOfTheDatabase(t *testing.T) {
	x := external(t)
	var token string
	x.script(func(c *fake.CLI) {
		token = c.Turn.MCP.Token
		c.Session("s1")
		c.Use("device_ui_tree", `{}`)
		c.Raw(`{"type":"failed","text":"vendor words"}` + "\n")
	})
	x.send(t, x.chat(t).ID, "look")
	proxy, _, _ := strings.Cut(strings.TrimPrefix(x.gw.ProxyURL(nil), "http://agent:"), "@")
	if token == "" || proxy == "" {
		t.Fatal("no secrets to look for")
	}
	tables, err := x.api.Store.DB.QueryContext(t.Context(), "SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tables.Next() {
		var n string
		if err := tables.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	if err := errors.Join(tables.Err(), tables.Close()); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		rows, err := x.api.Store.DB.QueryContext(t.Context(), `SELECT * FROM "`+n+`"`) //nolint:gosec // the schema's own names
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			for i := range vals {
				vals[i] = new(any)
			}
			if err := rows.Scan(vals...); err != nil {
				t.Fatal(err)
			}
			for _, v := range vals {
				s := fmt.Sprintf("%s", *v.(*any))
				for _, secret := range []string{token, proxy, "vendor words"} {
					if strings.Contains(s, secret) {
						t.Errorf("%s holds a secret", n)
					}
				}
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExternalSignIn(t *testing.T) {
	x := external(t)
	ctx := t.Context()
	if _, err := x.svc.StartSignIn(ctx, x.ext.ID); !errors.Is(err, host.ErrNoSignIn) {
		t.Fatal("signed in already:", err)
	}
	if _, err := x.svc.StartSignIn(ctx, "nothing"); !errors.Is(err, agent.ErrConnNotFound) {
		t.Fatal(err)
	}
	if err := x.svc.Disconnect(ctx, x.ext.ID, true); err != nil {
		t.Fatal(err)
	}
	x.rt.Set(func(r *fake.Runtime) { r.SignedIn, r.SignInPage, r.Code = false, "https://example.com/in", "c0de" })
	c, err := x.svc.ConnectExternal(ctx, fake.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); c.State != "sign-in" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if c, err = x.svc.Connection(ctx, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	p, err := x.svc.StartSignIn(ctx, c.ID)
	if err != nil || p.URL != "https://example.com/in" || p.ExpiresAt <= time.Now().Unix() {
		t.Fatal(p, err)
	}
	if err := x.svc.CancelSignIn(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := x.svc.FinishSignIn(ctx, c.ID, "c0de"); !errors.Is(err, host.ErrNoSignIn) {
		t.Fatal("cancelled:", err)
	}
	if _, err := x.svc.StartSignIn(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if c, err = x.svc.FinishSignIn(ctx, c.ID, "c0de"); err != nil || c.State != "ready" {
		t.Fatal(c.State, err)
	}
}
