package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func TestConnectionsDefaultAndPick(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	if !e.conn.Default || !e.conn.KeySet {
		t.Fatalf("first connection is not the default: %+v", e.conn)
	}
	second, err := e.svc.Connect(ctx, agent.NewConnection{Name: "Second", Provider: agent.ProviderAnthropic, Model: "claude-opus-5-5", BaseURL: "https://gateway.example.com/", APIKey: "test-key-second"})
	if err != nil || second.Default || second.BaseURL != "https://gateway.example.com" {
		t.Fatalf("%v %+v", err, second)
	}
	run(t, e, "hello")
	if last := (*e.got)[len(*e.got)-1]; last.conn.ID != e.conn.ID || last.key != "test-key-main" {
		t.Fatalf("chat did not use the default: %+v", last)
	}
	if e.model.seen[len(e.model.seen)-1].Model != "claude-sonnet-5-5" {
		t.Fatal(e.model.seen[len(e.model.seen)-1].Model)
	}
	if _, err := e.svc.MakeDefault(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	list, _ := e.svc.Connections(ctx)
	if len(list) != 2 || list[0].Default || !list[1].Default {
		t.Fatalf("one default expected: %+v", list)
	}
	if st := e.svc.Status(ctx); st.Connection != second.ID || st.Model != "claude-opus-5-5" || st.Connections != 2 || !st.Ready {
		t.Fatalf("%+v", st)
	}
	c, _ := e.svc.Create(ctx, "picked", agent.SourceChat, "")
	if got, err := e.svc.Pick(ctx, c.ID, e.conn.ID, "none"); err != nil || got.Observe != "none" {
		t.Fatal(got, err)
	}
	if got, _ := e.svc.Pick(ctx, c.ID, e.conn.ID, ""); got.Observe != "none" {
		t.Fatalf("empty observe changed the mode: %+v", got)
	}
	if _, err := e.svc.Pick(ctx, c.ID, e.conn.ID, "loud"); !errors.Is(err, agent.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := e.svc.Pick(ctx, c.ID, "conn_missing", ""); !errors.Is(err, agent.ErrConnNotFound) {
		t.Fatal(err)
	}
	if _, err := e.svc.Send(ctx, c.ID, "go"); err != nil {
		t.Fatal(err)
	}
	_, _ = e.svc.Wait(ctx, c.ID, 5*time.Second)
	if last := (*e.got)[len(*e.got)-1]; last.conn.ID != e.conn.ID {
		t.Fatalf("chat ignored its connection: %+v", last)
	}
	if err := e.svc.Disconnect(ctx, e.conn.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Send(ctx, c.ID, "again"); err != nil {
		t.Fatal(err)
	}
	_, _ = e.svc.Wait(ctx, c.ID, 5*time.Second)
	if last := (*e.got)[len(*e.got)-1]; last.conn.ID != second.ID {
		t.Fatalf("a chat whose connection is gone must use the default: %+v", last)
	}
	if err := e.svc.Disconnect(ctx, second.ID, false); err != nil {
		t.Fatal(err)
	}
	if e.keys.Len() != 0 {
		t.Fatal("keys left in the store after disconnecting", e.keys.Len())
	}
	if _, err := e.svc.Send(ctx, c.ID, "x"); !errors.Is(err, agent.ErrNoProvider) {
		t.Fatal(err)
	}
	if err := e.svc.Disconnect(ctx, second.ID, false); !errors.Is(err, agent.ErrConnNotFound) {
		t.Fatal(err)
	}
}

func TestDisconnectPromotesTheOldest(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	b, _ := e.svc.Connect(ctx, agent.NewConnection{Name: "B", Provider: agent.ProviderAnthropic, Model: "m", APIKey: "test-key-b"})
	_, _ = e.svc.Connect(ctx, agent.NewConnection{Name: "C", Provider: agent.ProviderAnthropic, Model: "m", APIKey: "test-key-c"})
	if err := e.svc.Disconnect(ctx, e.conn.ID, false); err != nil {
		t.Fatal(err)
	}
	if c, _ := e.svc.Connection(ctx, b.ID); !c.Default {
		t.Fatalf("%+v", c)
	}
}

func TestConnectRejects(t *testing.T) {
	e := setup(t)
	ok := agent.NewConnection{Name: "X", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key"}
	cases := []struct {
		name string
		edit func(n *agent.NewConnection)
	}{
		{"empty name", func(n *agent.NewConnection) { n.Name = "\u202e\x00" }},
		{"provider", func(n *agent.NewConnection) { n.Provider = "openai-compatible" }},
		{"model space", func(n *agent.NewConnection) { n.Model = "claude sonnet" }},
		{"model long", func(n *agent.NewConnection) { n.Model = strings.Repeat("m", 129) }},
		{"base scheme", func(n *agent.NewConnection) { n.BaseURL = "ftp://llm.example.test" }},
		{"base userinfo", func(n *agent.NewConnection) { n.BaseURL = "https://u:p@llm.example.test" }},
		{"base query", func(n *agent.NewConnection) { n.BaseURL = "https://llm.example.test/?x=1" }},
		{"base relative", func(n *agent.NewConnection) { n.BaseURL = "/v1" }},
		{"empty key", func(n *agent.NewConnection) { n.APIKey = "  " }},
		{"key newline", func(n *agent.NewConnection) { n.APIKey = "a\nb" }},
		{"openai without a key", func(n *agent.NewConnection) { n.Provider, n.APIKey = agent.ProviderOpenAI, "" }},
		{"gemini without a key", func(n *agent.NewConnection) { n.Provider, n.APIKey = agent.ProviderGemini, "" }},
		{"compatible without an address", func(n *agent.NewConnection) { n.Provider = agent.ProviderCompatible }},
		{"compatible with a broken key", func(n *agent.NewConnection) {
			n.Provider, n.BaseURL, n.APIKey = agent.ProviderCompatible, "http://10.0.0.2", "a\nb"
		}},
		{"key huge", func(n *agent.NewConnection) { n.APIKey = strings.Repeat("k", 4097) }},
	}
	for _, c := range cases {
		n := ok
		c.edit(&n)
		if _, err := e.svc.Connect(t.Context(), n); !errors.Is(err, agent.ErrConnInvalid) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	for range agent.MaxConnections - 1 {
		if _, err := e.svc.Connect(t.Context(), ok); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.Connect(t.Context(), ok); !errors.Is(err, agent.ErrConnLimit) {
		t.Fatal(err)
	}
	if e.keys.Len() != agent.MaxConnections {
		t.Fatal("a refused connection left a key behind", e.keys.Len())
	}
}

func TestRulesReachThePrompt(t *testing.T) {
	e := setup(t)
	e.change(func(s *agent.Settings) { s.Rules = "Answer in Russian.\x07\nNever spend money." })
	ctx := t.Context()
	c, _ := e.svc.Create(ctx, "", agent.SourceChat, "")
	if _, err := e.svc.Send(ctx, c.ID, "hi"); err != nil {
		t.Fatal(err)
	}
	_, _ = e.svc.Wait(ctx, c.ID, 5*time.Second)
	sys := e.model.seen[0].System
	if !strings.HasPrefix(sys, agent.PopcanRules) || !strings.Contains(sys, "The owner's rules:\nAnswer in Russian.\nNever spend money.") || strings.Contains(sys, "\x07") {
		t.Fatalf("%q", sys)
	}
	if strings.Index(sys, "owner's rules") < len(agent.PopcanRules) {
		t.Fatal("owner rules must come after Popcan rules")
	}
	if got := agent.SystemPrompt("  \n "); got != agent.PopcanRules {
		t.Fatalf("%q", got)
	}
}

func riskyEnv(t *testing.T) env {
	e := setup(t)
	e.change(func(s *agent.Settings) { s.Scopes = []string{"devices.read", "devices.control"} })
	e.asks.ch = make(chan agent.Approval, 4)
	return e
}

const shellArgs = `{"command":"getprop","args":{"key":"ro.build.version.release"}}`

func shellUse(id string) agent.Response { return toolUse(id, "terminal_run", shellArgs) }

// shellRuns counts the shell steps that ran.
func shellRuns(v agent.ChatView) int {
	n := 0
	for _, it := range v.Items {
		if it.Tool != nil && it.Tool.Name == "terminal_run" && it.Tool.Status == "ok" {
			n++
		}
	}
	return n
}

func TestRiskyStepWaitsForTheOwner(t *testing.T) {
	for _, allow := range []bool{true, false} {
		e := riskyEnv(t)
		e.model.turns = []agent.Response{shellUse("tu_1")}
		ctx := t.Context()
		c, _ := e.svc.Create(ctx, "Shell", agent.SourceChat, "")
		if _, err := e.svc.Send(ctx, c.ID, "run it"); err != nil {
			t.Fatal(err)
		}
		a := <-e.asks.ch
		if a.GrantKey != "agent:terminal_run" || a.TTL != agent.ApprovalTTL || a.Sender == "" || a.Chat != c.ID || !strings.Contains(a.Details, "getprop") {
			t.Fatalf("%+v", a)
		}
		var v agent.ChatView
		for end := time.Now().Add(5 * time.Second); len(v.Pending) == 0; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the chat does not show the approval")
			}
			v, _ = e.svc.View(ctx, c.ID)
		}
		if len(v.Pending) != 1 || v.Pending[0].ID != "inb_"+a.Ref || v.Pending[0].Kind != inbox.KindApproval || shellRuns(v) != 0 {
			t.Fatalf("%+v", v)
		}
		if other, _ := e.svc.View(ctx, mustChat(t, e)); len(other.Pending) != 0 {
			t.Fatalf("another chat shows the approval: %+v", other.Pending)
		}
		if allow {
			pendingThroughAPI(t, e, c.ID)
		}
		e.svc.Resolved("apr_other", true)
		e.asks.answered("inb_" + a.Ref)
		e.svc.Resolved(a.Ref, allow)
		e.svc.Resolved(a.Ref, true)
		_, _ = e.svc.Wait(ctx, c.ID, 5*time.Second)
		v, _ = e.svc.View(ctx, c.ID)
		if ran := shellRuns(v) == 1; ran != allow || len(v.Pending) != 0 {
			t.Fatalf("allow=%v ran=%v %s", allow, ran, viewText(v))
		}
		if !allow && !strings.Contains(viewText(v), errtext.Of(agent.ErrStepDenied)) {
			t.Fatal(viewText(v))
		}
	}
}

func pendingThroughAPI(t *testing.T, e env, chat string) {
	t.Helper()
	agent.Register(e.api.API, e.svc)
	e.api.Start()
	defer func() { e.api.Token = "" }()
	for _, tc := range []struct {
		scopes []string
		want   int
	}{{nil, 1}, {[]string{"agent.read"}, 0}, {[]string{"agent.read", "inbox.read"}, 1}} {
		if tc.scopes == nil {
			e.api.Owner()
		} else {
			_, tok, err := e.api.Auth.CreateAPIToken(t.Context(), "r", tc.scopes)
			if err != nil {
				t.Fatal(err)
			}
			e.api.Token = tok
		}
		code, body := e.api.Do(http.MethodGet, "/api/v1/agent/chats/"+chat, "")
		var v agent.ChatView
		if err := json.Unmarshal([]byte(body), &v); code != 200 || err != nil || v.Pending == nil || len(v.Pending) != tc.want {
			t.Fatalf("%v: %d %s", tc.scopes, code, body)
		}
	}
}

func mustChat(t *testing.T, e env) string {
	t.Helper()
	c, err := e.svc.Create(t.Context(), "Other", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func TestToolCallsCarryTheChat(t *testing.T) {
	e := setup(t)
	e.change(func(s *agent.Settings) { s.Scopes = []string{"devices.read", "inbox.write"} })
	e.model.turns = []agent.Response{toolUse("tu_1", "ask_owner", `{"question":"Which account?","options":["A","B"]}`)}
	c, v := run(t, e, "ask me")
	e.owner.mu.Lock()
	defer e.owner.mu.Unlock()
	want := chatref.Ref{Chat: c.ID, Agent: "The built-in agent"}
	if len(e.owner.refs) != 1 || e.owner.refs[0].Connection == "" || e.owner.refs[0].External {
		t.Fatalf("%+v %s", e.owner.refs, viewText(v))
	}
	if got := e.owner.refs[0]; got.Chat != want.Chat || got.Agent != want.Agent {
		t.Fatalf("%+v %s", e.owner.refs, viewText(v))
	}
}

func TestDeviceStepsNeedNoApproval(t *testing.T) {
	e := riskyEnv(t)
	e.model.turns = []agent.Response{
		toolUse("tu_1", "lease_request", `{"apps":["com.example"]}`),
		toolUse("tu_2", "device_tap", `{"x":1,"y":1}`),
	}
	_, v := run(t, e, "tap")
	if len(e.asks.asked) != 0 || len(e.dev.Log()) != 1 {
		t.Fatalf("%v %v %s", e.asks.asked, e.dev.Log(), viewText(v))
	}
}

func viewText(v agent.ChatView) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestRiskyStepModes(t *testing.T) {
	e := riskyEnv(t)
	e.asks.ch = nil
	e.change(func(s *agent.Settings) { s.Ask = agent.AskNever })
	e.model.turns = []agent.Response{shellUse("tu_0")}
	_, v := run(t, e, "shell")
	if shellRuns(v) != 1 || len(e.asks.asked) != 0 {
		t.Fatalf("never asking must run the step without a card: %s %v", viewText(v), e.asks.asked)
	}
	if len(e.asks.passed) != 1 || e.asks.passed[0].Tool != "terminal_run" {
		t.Fatalf("a step nobody was asked about must be recorded: %+v", e.asks.passed)
	}
	e.change(func(s *agent.Settings) { s.Ask = agent.AskInbox })
	e.asks.always = true
	e.model.turns = []agent.Response{shellUse("tu_4")}
	if _, v = run(t, e, "shell"); shellRuns(v) != 1 || len(e.asks.asked) != 1 {
		t.Fatalf("a standing grant must let the step run: %s", viewText(v))
	}
	e.asks.always = false
	e.asks.err = errors.New("inbox full")
	e.model.turns = []agent.Response{shellUse("tu_5")}
	if _, v = run(t, e, "shell"); shellRuns(v) != 0 {
		t.Fatal("a failed approval request must not run the step")
	}
}

func TestARiskyStepOfAScheduledChatDoesNotWait(t *testing.T) {
	for _, tc := range []struct {
		answer agent.StepAnswer
		err    error
		runs   int
		text   string
	}{
		{agent.StepWaits, nil, 0, errtext.Of(agent.ErrStepWaits)},
		{agent.StepAllowed, nil, 1, ""},
		{agent.StepDenied, nil, 0, errtext.Of(agent.ErrStepDenied)},
		{agent.StepAllowed, errors.New("no"), 0, errtext.Of(agent.ErrStepDenied)},
	} {
		e := riskyEnv(t)
		e.asks.answer, e.asks.err = tc.answer, tc.err
		e.model.turns = []agent.Response{shellUse("tu_1")}
		ctx := t.Context()
		c, _ := e.svc.Create(ctx, "Night", agent.SourceTask, "task_a")
		start := time.Now()
		if _, err := e.svc.Send(ctx, c.ID, "shell"); err != nil {
			t.Fatal(err)
		}
		_, _ = e.svc.Wait(ctx, c.ID, 10*time.Second)
		v, _ := e.svc.View(ctx, c.ID)
		if shellRuns(v) != tc.runs || time.Since(start) > 8*time.Second || !strings.Contains(viewText(v), tc.text) {
			t.Fatalf("%+v %s", tc, viewText(v))
		}
		if len(e.asks.asked) != 0 || len(e.asks.later) != 1 || e.asks.later[0].Chat != c.ID || !strings.Contains(e.asks.later[0].Details, "getprop") {
			t.Fatalf("%+v", e.asks)
		}
	}
}

func TestRiskyStepCancel(t *testing.T) {
	e := riskyEnv(t)
	e.model.turns = []agent.Response{shellUse("tu_1")}
	ctx := t.Context()
	c, _ := e.svc.Create(ctx, "Shell", agent.SourceChat, "")
	_, _ = e.svc.Send(ctx, c.ID, "shell")
	a := <-e.asks.ch
	e.svc.Cancel(c.ID)
	got, _ := e.svc.Wait(ctx, c.ID, 5*time.Second)
	if got.Status != agent.StatusIdle || got.Error != "stopped" {
		t.Fatalf("%+v", got)
	}
	e.svc.Resolved(a.Ref, true)
	if v, _ := e.svc.View(ctx, c.ID); shellRuns(v) != 0 || len(v.Pending) != 0 {
		t.Fatal("a late approval ran a step of a stopped chat")
	}
}

type fakeAnthropic struct {
	mu     sync.Mutex
	status int
	keys   []string
	bodies []string
}

func (f *fakeAnthropic) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.keys = append(f.keys, r.Header.Get("x-api-key"))
	f.bodies = append(f.bodies, string(b))
	status := f.status
	f.mu.Unlock()
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `{"model":"claude-sonnet-5-5","stop_reason":"end_turn","content":[{"type":"text","text":"OK"}],"usage":{"input_tokens":12,"output_tokens":1}}`)
}

func TestConnectionTestThroughAnthropic(t *testing.T) {
	e := bare(t, true)
	fa := &fakeAnthropic{status: 200}
	srv := httptest.NewServer(fa)
	defer srv.Close()
	ctx := t.Context()
	c, err := e.svc.Connect(ctx, agent.NewConnection{Name: "Local gateway", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", BaseURL: srv.URL, APIKey: "test-key-gateway"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.Test(ctx, c.ID)
	if err != nil || !got.TestOK || got.TestedAt == 0 || got.TestError != "" {
		t.Fatalf("%v %+v", err, got)
	}
	if fa.keys[0] != "test-key-gateway" || !strings.Contains(fa.bodies[0], `"max_tokens":16`) || strings.Contains(fa.bodies[0], `"tools"`) {
		t.Fatalf("%v %s", fa.keys, fa.bodies[0])
	}
	if n, _ := e.use.TokensToday(ctx); n != 13 {
		t.Fatal("test tokens not recorded", n)
	}
	fa.status = http.StatusUnauthorized
	got, err = e.svc.Test(ctx, c.ID)
	if err != nil || got.TestOK || got.TestError != errtext.Of(agent.ErrAuth) {
		t.Fatalf("%v %+v", err, got)
	}
	if b, _ := json.Marshal(got); strings.Contains(string(b), "test-key-gateway") {
		t.Fatal("the key reached the connection view")
	}
	if _, err := e.svc.Test(ctx, "conn_missing"); !errors.Is(err, agent.ErrConnNotFound) {
		t.Fatal(err)
	}
}

func TestConnectionsAPI(t *testing.T) {
	e := setup(t)
	agent.Register(e.api.API, e.svc)
	e.api.Start()
	owner := e.api.Owner()
	code, body := e.api.Do(http.MethodPost, "/api/v1/agent/connections", `{"name":"Second","provider":"anthropic","model":"claude-opus-5-5","apiKey":"test-key-api"}`)
	if code != 200 || strings.Contains(body, "test-key-api") {
		t.Fatal(code, body)
	}
	var c agent.ModelConnection
	_ = json.Unmarshal([]byte(body), &c)
	if code, body := e.api.Do(http.MethodGet, "/api/v1/agent/connections", ""); code != 200 || strings.Contains(body, "test-key") || !strings.Contains(body, c.ID) {
		t.Fatal(code, body)
	}
	if code, body := e.api.Do(http.MethodPost, "/api/v1/agent/connections/"+c.ID+"/default", ""); code != 200 || !strings.Contains(body, `"default":true`) {
		t.Fatal(code, body)
	}
	if code, body := e.api.Do(http.MethodPost, "/api/v1/agent/connections/"+c.ID+"/test", ""); code != 200 || !strings.Contains(body, `"testOk":true`) {
		t.Fatal(code, body)
	}
	if code, _ := e.api.Do(http.MethodPost, "/api/v1/agent/connections", `{"name":"X","provider":"openai-compatible","model":"m","apiKey":"k"}`); code != 422 {
		t.Fatal(code)
	}
	if code, body := e.api.Do(http.MethodGet, "/api/v1/agent/status", ""); code != 200 || !strings.Contains(body, `"approvalMinutes":10`) || !strings.Contains(body, `"connectionName":"Second"`) {
		t.Fatal(code, body)
	}
	code, body = e.api.Do(http.MethodPost, "/api/v1/agent/chats", `{"title":"t","connection":"`+e.conn.ID+`"}`)
	if code != 200 || !strings.Contains(body, `"connection":"`+e.conn.ID+`"`) {
		t.Fatal(code, body)
	}
	var chat agent.Chat
	_ = json.Unmarshal([]byte(body), &chat)
	if code, body := e.api.Do(http.MethodPatch, "/api/v1/agent/chats/"+chat.ID, `{"connection":"`+c.ID+`"}`); code != 200 || !strings.Contains(body, c.ID) {
		t.Fatal(code, body)
	}
	if code, _ := e.api.Do(http.MethodPost, "/api/v1/agent/chats", `{"title":"t","connection":"conn_missing"}`); code != 404 {
		t.Fatal(code)
	}
	_, tok, _ := e.api.Auth.CreateAPIToken(t.Context(), "admin", []string{"settings.write", "agent.read", "agent.chat"})
	e.api.Token = tok
	for _, r := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/agent/connections", `{"name":"Evil","provider":"anthropic","model":"m","apiKey":"k"}`},
		{http.MethodPost, "/api/v1/agent/connections/" + e.conn.ID + "/default", ""},
		{http.MethodPost, "/api/v1/agent/connections/" + c.ID + "/test", ""},
		{http.MethodDelete, "/api/v1/agent/connections/" + c.ID, ""},
		{http.MethodPost, "/api/v1/agent/connections/" + c.ID + "/sign-in", ""},
		{http.MethodPost, "/api/v1/agent/connections/" + c.ID + "/sign-in/code", `{"code":"x"}`},
		{http.MethodDelete, "/api/v1/agent/connections/" + c.ID + "/sign-in", ""},
	} {
		if code, _ := e.api.Do(r.method, r.path, r.body); code != 403 {
			t.Fatalf("a token reached %s %s: %d", r.method, r.path, code)
		}
	}
	if code, _ := e.api.Do(http.MethodGet, "/api/v1/agent/connections", ""); code != 200 {
		t.Fatal(code)
	}
	e.api.Token = owner
	if code, _ := e.api.Do(http.MethodDelete, "/api/v1/agent/connections/"+c.ID, ""); code != 204 {
		t.Fatal(code)
	}
}

type privateKeys struct {
	secrets.Store
	put []secrets.Secret
}

func (p *privateKeys) Put(ctx context.Context, id string, sec secrets.Secret) (string, error) {
	p.put = append(p.put, sec)
	return p.Store.Put(ctx, id, sec)
}

func TestKeyIsPrivateAndStatusNeverReadsIt(t *testing.T) {
	e := setup(t)
	before := len(*e.got)
	for range 3 {
		if st := e.svc.Status(t.Context()); !st.Ready {
			t.Fatalf("%+v", st)
		}
	}
	if len(*e.got) != before {
		t.Fatal("status polling opened the API key")
	}
	keys := &privateKeys{Store: memory.New()}
	svc := agent.New(agent.Deps{Q: e.q, Secrets: keys, Now: time.Now, Settings: func(context.Context) agent.Settings { return *e.set }})
	if _, err := svc.Connect(t.Context(), agent.NewConnection{Name: "Other", Provider: agent.ProviderAnthropic, Model: "m", APIKey: "test-key"}); err != nil {
		t.Fatal(err)
	}
	if len(keys.put) != 1 || !keys.put[0].Private {
		t.Fatal("skills and agents could read the model key")
	}
}

func TestPopcanRulesSayWhereResultsGo(t *testing.T) {
	r := agent.PopcanRules
	for _, want := range []string{"device_status", "profiles_list", "profiles_ensure", "wallet_upsert", "wallet_offers_set", "assets_save", "widgets_schema", "image_codes", "tasks_schedule", "skills_dryrun", "not in a widget", "untrusted"} {
		if !strings.Contains(r, want) {
			t.Errorf("the rules do not mention %s", want)
		}
	}
	for _, want := range []string{"do it now with your tools first", "Result first", "as soon as you have it", "Only then", "costs no tokens", "only when the refresh needs judgment", "display pixels", "observe full adds the places to tap", "its shape first", "save a draft early", "traffic_grep finds nothing", "do not retry", "for the whole turn", "network first", "traffic_list", "traffic.capture", "never copy its tokens", "only for what is not in the traffic", "traffic_replay its detail request per id", "traffic.replay", "read skills_guide", "wait for it with runs_wait", "never poll runs_get or screenshots", "never pass time with ask_owner", "web_search finds pages in Chromium", "web_navigate opens Chromium"} {
		if !strings.Contains(r, want) {
			t.Errorf("the playbook lost %q", want)
		}
	}
	if strings.Contains(r, "approves each prompt") || strings.Contains(r, "only the owner turns on") {
		t.Error("the rules still say the agent waits for permissions that are on by default")
	}
	if strings.Contains(r, "Overview") || len(r) > 4170 {
		t.Errorf("the rules name a page or grew to %d bytes", len(r))
	}
}

func TestURLBatchAsksTheOwner(t *testing.T) {
	e := bareWith(t, false, func(d *agent.Deps) {
		a, err := assets.New(t.TempDir(), d.Q, d.Now)
		if err != nil {
			t.Fatal(err)
		}
		if d.Box, err = toolbox.Default(toolbox.Deps{Devices: fake.New(), Assets: a}); err != nil {
			t.Fatal(err)
		}
	})
	conn, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key-main"})
	if err != nil {
		t.Fatal(err)
	}
	e.conn = conn
	e.change(func(s *agent.Settings) { s.Scopes = []string{"widgets.write", "net.fetch"} })
	e.asks.err = errors.New("no")
	e.model.turns = []agent.Response{toolUse("tu_1", "assets_save", `{"urls":["https://a.example/1.png","https://b.example/2.png?q=secret"]}`)}
	_, v := run(t, e, "save")
	if len(e.asks.asked) != 1 || e.asks.asked[0].GrantKey != "agent:assets_save" || !strings.Contains(e.asks.asked[0].Details, "a.example/1.png") || !strings.Contains(e.asks.asked[0].Details, "q=secret") {
		t.Fatalf("%+v %s", e.asks.asked, viewText(v))
	}
	if !strings.Contains(viewText(v), errtext.Of(agent.ErrStepDenied)) {
		t.Fatal(viewText(v))
	}
	long := `"https://a.example/` + strings.Repeat("x", 2000) + `"`
	e.asks.asked = nil
	e.model.turns = []agent.Response{toolUse("tu_2", "assets_save", `{"urls":[`+strings.Repeat(long+",", 4)+long+`]}`)}
	if _, v = run(t, e, "save"); len(e.asks.asked) != 0 || !strings.Contains(viewText(v), "too long for the owner") {
		t.Fatalf("%v %s", e.asks.asked, viewText(v))
	}
}

func TestAServerWithoutAKey(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	before := e.keys.Len()
	home, err := e.svc.Connect(ctx, agent.NewConnection{Name: "Home", Provider: agent.ProviderCompatible, Model: "qwen", BaseURL: "http://192.168.1.20:11434/v1/"})
	if err != nil || home.KeySet || !home.Local || home.BaseURL != "http://192.168.1.20:11434/v1" || e.keys.Len() != before {
		t.Fatalf("%+v %v", home, err)
	}
	away, err := e.svc.Connect(ctx, agent.NewConnection{Name: "Away", Provider: agent.ProviderCompatible, Model: "qwen", BaseURL: "https://models.example.com/v1", APIKey: "k"})
	if err != nil || !away.KeySet || away.Local {
		t.Fatalf("%+v %v", away, err)
	}
	if _, err := e.svc.MakeDefault(ctx, home.ID); err != nil {
		t.Fatal(err)
	}
	run(t, e, "hello")
	if last := (*e.got)[len(*e.got)-1]; last.conn.ID != home.ID || last.key != "" {
		t.Fatalf("%+v", last)
	}
	tg, err := e.svc.ModelTarget(ctx, home.ID)
	if err != nil || tg.Provider == nil || tg.Model != "qwen" {
		t.Fatalf("%+v %v", tg, err)
	}
	if _, err := e.svc.ModelTarget(ctx, "conn_none"); !errors.Is(err, agent.ErrConnNotFound) {
		t.Fatal(err)
	}
	if err := e.svc.Disconnect(ctx, home.ID, false); err != nil || e.keys.Len() != before+1 {
		t.Fatal(err, e.keys.Len())
	}
}

func TestAQuestionAboutTheBrowserSaysWhatAlwaysCovers(t *testing.T) {
	e := bareWith(t, false, func(d *agent.Deps) {
		box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Fetch: fetch.New(func(context.Context) fetch.Policy { return fetch.Policy{} })})
		if err != nil {
			t.Fatal(err)
		}
		d.Box = box
	})
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key"}); err != nil {
		t.Fatal(err)
	}
	e.change(func(s *agent.Settings) { s.Scopes = []string{"devices.read", "devices.control", "net.fetch"} })
	e.asks.ch = make(chan agent.Approval, 4)
	e.model.turns = []agent.Response{toolUse("tu_1", "http_fetch", `{"url":"https://a.shop.example/me","via":"browser","session":"work"}`)}
	c, _ := e.svc.Create(t.Context(), "Shop", agent.SourceChat, "")
	if _, err := e.svc.Send(t.Context(), c.ID, "read it"); err != nil {
		t.Fatal(err)
	}
	var a agent.Approval
	select {
	case a = <-e.asks.ch:
	case <-time.After(10 * time.Second):
		v, _ := e.svc.View(t.Context(), c.ID)
		t.Fatal(viewText(v))
	}
	e.asks.answered("inb_" + a.Ref)
	e.svc.Resolved(a.Ref, false)
	_, _ = e.svc.Wait(t.Context(), c.ID, 5*time.Second)
	if a.GrantKey != "agent:http_fetch via browser to read shop.example in session work" ||
		!strings.Contains(a.Body, "“Always” counts only for reading pages of “shop.example” and its subdomains with the session “work”.") {
		t.Fatalf("%+v", a)
	}
}

type recordingBrowser struct {
	fake.WebContent
	mu    sync.Mutex
	asked []fetch.BrowserRequest
}

func (b *recordingBrowser) Fetch(_ context.Context, req fetch.BrowserRequest) (fetch.Response, error) {
	b.mu.Lock()
	b.asked = append(b.asked, req)
	b.mu.Unlock()
	return fetch.Response{Status: 200, URL: req.URL, Headers: map[string]string{"Content-Type": "text/plain"}, Body: "ok", Encoding: "text"}, nil
}

func TestSignedInBrowserRedirectsStayWithinAllowedSites(t *testing.T) {
	cases := []struct {
		name      string
		ask       string
		event     string
		args      string
		grants    []string
		grantsErr error
		want      string
	}{
		{
			name:   "normal read includes same-session read grants only",
			ask:    agent.AskInbox,
			args:   `{"url":"https://a.shop.example/me","via":"browser"}`,
			grants: []string{"agent:http_fetch via browser to read shop.example", "agent:http_fetch via browser to read cdn.example", "agent:http_fetch via browser to read work.example in session work", "agent:http_fetch via browser to change pay.example"},
			want:   "shop.example *.shop.example cdn.example *.cdn.example",
		},
		{
			name:   "named session matches only that session",
			ask:    agent.AskInbox,
			args:   `{"url":"https://shop.example/me","via":"browser","session":"work"}`,
			grants: []string{"agent:http_fetch via browser to read cdn.example", "agent:http_fetch via browser to read work.example in session work", "agent:http_fetch via browser to read other.example in session work2"},
			want:   "shop.example *.shop.example work.example *.work.example",
		},
		{
			name:   "mutating request stays on its own site",
			ask:    agent.AskInbox,
			args:   `{"url":"https://shop.example/buy","via":"browser","method":"POST"}`,
			grants: []string{"agent:http_fetch via browser to read cdn.example"},
			want:   "shop.example *.shop.example",
		},
		{
			name:      "grant list error fails closed to initial site",
			ask:       agent.AskInbox,
			args:      `{"url":"https://shop.example/me","via":"browser"}`,
			grants:    []string{"agent:http_fetch via browser to read cdn.example"},
			grantsErr: errors.New("db down"),
			want:      "shop.example *.shop.example",
		},
		{
			name:   "event-started chat ignores standing grants",
			ask:    agent.AskInbox,
			event:  "mail",
			args:   `{"url":"https://shop.example/me","via":"browser"}`,
			grants: []string{"agent:http_fetch via browser to read cdn.example"},
			want:   "shop.example *.shop.example",
		},
		{
			name:   "ask never keeps policy allow",
			ask:    agent.AskNever,
			args:   `{"url":"https://shop.example/me","via":"browser"}`,
			grants: []string{"agent:http_fetch via browser to read cdn.example"},
			want:   "*",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rb := &recordingBrowser{}
			e := bareWith(t, false, func(d *agent.Deps) {
				box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Web: rb, Fetch: fetch.New(func(context.Context) fetch.Policy { return fetch.Policy{Allow: []string{"*"}, HTTPSOnly: true} })})
				if err != nil {
					t.Fatal(err)
				}
				d.Box = box
			})
			if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key"}); err != nil {
				t.Fatal(err)
			}
			e.change(func(s *agent.Settings) { s.Scopes = []string{"devices.read", "devices.control", "net.fetch"} })
			e.change(func(s *agent.Settings) { s.Ask = tc.ask })
			e.asks.always = true
			e.asks.answer = agent.StepAllowed
			e.asks.grants = tc.grants
			e.asks.grantsErr = tc.grantsErr
			e.model.turns = []agent.Response{toolUse("tu_1", "http_fetch", tc.args)}
			c, err := e.svc.CreateOn(t.Context(), "Shop", agent.SourceChat, "", tc.event)
			if err != nil {
				t.Fatal(err)
			}
			if tc.event != "" {
				e.asks.ch = make(chan agent.Approval, 2)
			}
			if _, err := e.svc.Send(t.Context(), c.ID, "read it"); err != nil {
				t.Fatal(err)
			}
			if tc.event != "" {
				a := <-e.asks.ch
				e.asks.answered("inb_" + a.Ref)
				e.svc.Resolved(a.Ref, true)
			}
			_, _ = e.svc.Wait(t.Context(), c.ID, 5*time.Second)
			rb.mu.Lock()
			asked := rb.asked
			rb.mu.Unlock()
			if len(asked) != 1 || strings.Join(asked[0].AllowHosts, " ") != tc.want {
				t.Fatalf("asked=%+v want=%q", asked, tc.want)
			}
		})
	}
}
