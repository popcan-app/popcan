//go:build it

package app

import (
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/antigravity"
	"github.com/popcan-app/popcan/internal/agentcli/claude"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/store"
)

// scriptedModel speaks the model API to the real CLI: the owner's message is the list of tools to call, one per answer.
type scriptedModel struct {
	mu    sync.Mutex
	auth  []string
	seen  [][]string
	all   []string
	limit bool
}

type scriptedCall struct {
	Tool  string          `json:"tool"`
	Input json.RawMessage `json:"input"`
}

func (m *scriptedModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Model string `json:"model"`
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if !strings.HasPrefix(r.URL.Path, "/v1/messages") || json.NewDecoder(r.Body).Decode(&in) != nil {
		http.NotFound(w, r)
		return
	}
	var names []string
	for _, t := range in.Tools {
		names = append(names, t.Name)
	}
	history, _ := json.Marshal(in.Messages)
	m.mu.Lock()
	m.seen = append(m.seen, names)
	m.all = append(m.all, string(history))
	m.auth = append(m.auth, r.Header.Get("X-Api-Key"))
	limit := m.limit
	m.mu.Unlock()
	time.Sleep(time.Second)
	if limit {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Anthropic-Ratelimit-Unified-Status", "rejected")
		w.Header().Set("Anthropic-Ratelimit-Unified-Reset", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"rate_limit_error","message":"vendor words"}}`))
		return
	}
	var calls []scriptedCall
	done := 0
	for _, msg := range in.Messages {
		text := string(msg.Content)
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		var plain string
		if json.Unmarshal(msg.Content, &plain) == nil {
			text = plain
		} else if json.Unmarshal(msg.Content, &blocks) == nil {
			text = ""
			for _, b := range blocks {
				if b.Type == "tool_result" {
					done++
				}
				if strings.Contains(b.Text, "CALLS ") {
					text = b.Text
				}
			}
		}
		if i := strings.Index(text, "CALLS "); msg.Role == "user" && i >= 0 {
			calls, done = nil, 0
			_ = json.NewDecoder(strings.NewReader(text[i+6:])).Decode(&calls)
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	ev := func(kind, data string) {
		_, _ = fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q,%s}\n\n", kind, kind, data)
		w.(http.Flusher).Flush()
	}
	ev("message_start", fmt.Sprintf(`"message":{"id":"msg_%d","type":"message","role":"assistant","model":%q,"content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":100,"output_tokens":1}}`, time.Now().UnixNano(), in.Model))
	stop := "end_turn"
	if done < len(calls) {
		stop = "tool_use"
		c := calls[done]
		part, _ := json.Marshal(string(c.Input))
		ev("content_block_start", fmt.Sprintf(`"index":0,"content_block":{"type":"tool_use","id":"toolu_%d","name":"mcp__popcan__%s","input":{}}`, time.Now().UnixNano(), c.Tool))
		ev("content_block_delta", fmt.Sprintf(`"index":0,"delta":{"type":"input_json_delta","partial_json":%s}`, part))
	} else {
		ev("content_block_start", `"index":0,"content_block":{"type":"text","text":""}`)
		ev("content_block_delta", `"index":0,"delta":{"type":"text_delta","text":"All done."}`)
	}
	ev("content_block_stop", `"index":0`)
	ev("message_delta", fmt.Sprintf(`"delta":{"stop_reason":%q,"stop_sequence":null},"usage":{"output_tokens":50}`, stop))
	ev("message_stop", `"ok":true`)
}

func (m *scriptedModel) last() (tools []string, history string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.seen) == 0 {
		return nil, ""
	}
	return m.seen[len(m.seen)-1], m.all[len(m.all)-1]
}

// testModel points the CLI at the scripted model. Only this test can: the product has no setting for it.
type testModel struct {
	agentcli.Adapter
	env      map[string]string
	signedIn *atomic.Bool
	log      func(format string, args ...any)
}

type loggedOutput struct {
	agentcli.Decoder
	log func(format string, args ...any)
}

func (d loggedOutput) Line(b []byte) []agentcli.Event {
	if !strings.Contains(string(b), `"stream_event"`) {
		d.log("%.700s", b)
	}
	return d.Decoder.Line(b)
}

func (a testModel) Decoder() agentcli.Decoder { return loggedOutput{a.Adapter.Decoder(), a.log} }

// SignIn pretends once the real probe has said that nobody is signed in.
func (a testModel) SignIn() agentcli.SignIn {
	s := a.Adapter.SignIn()
	if a.signedIn.Load() {
		s.Probe = []string{"true"}
	}
	return s
}

func (a testModel) Turn(t agentcli.Turn) (agentcli.Command, error) {
	c, err := a.Adapter.Turn(t)
	if err == nil {
		maps.Copy(c.Env, a.env)
	}
	return c, err
}

func dockerOut(t *testing.T, args ...string) string {
	t.Helper()
	b, err := exec.CommandContext(t.Context(), "docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %v: %v %s", args, err, b)
	}
	return string(b)
}

// subnetOf finds the subnet in what Docker's client says of a network, and in what Podman's does.
var subnetOf = regexp.MustCompile(`(?i)"subnet": *"([^"]+)"`)

func addressOn(t *testing.T, network string) string {
	t.Helper()
	m := subnetOf.FindStringSubmatch(dockerOut(t, "network", "inspect", network))
	if m == nil {
		t.Fatal("no subnet of ", network)
	}
	subnet := netip.MustParsePrefix(m[1])
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil && subnet.Contains(p.Addr()) {
			return p.Addr().String()
		}
	}
	t.Fatal("this test is not on ", network)
	return ""
}

// signInPage goes as far as one can without an account: the real CLI gives its vendor's page and refuses a wrong code.
func signInPage(t *testing.T, s *itServer, conn, id, host string) {
	t.Helper()
	path := "/api/v1/agent/connections/" + conn + "/sign-in"
	left := func() string {
		return dockerOut(t, "ps", "-aq", "--filter", "label=app.popcan.agent.role=sign-in")
	}
	var p agent.SignIn
	s.ok(t, http.MethodPost, path, "", &p)
	if !strings.HasPrefix(p.URL, host) || p.ExpiresAt <= time.Now().Unix() {
		t.Fatalf("%s gave %.60s", id, p.URL)
	}
	t.Logf("%s: %.50s…", id, p.URL)
	if left() == "" {
		t.Fatal("nothing waits for the code")
	}
	if code, body := s.do(t, http.MethodPost, path+"/code", []byte(`{"code":"wrong#code"}`), nil); code != http.StatusUnprocessableEntity {
		t.Fatal(code, body)
	}
	if left() != "" {
		t.Fatal("the container stays after a wrong code")
	}
	s.ok(t, http.MethodPost, path, "", &p)
	if code, body := s.do(t, http.MethodDelete, path, nil, nil); code != http.StatusNoContent {
		t.Fatal(code, body)
	}
	if left() != "" {
		t.Fatal("the container stays after cancel")
	}
}

// scriptedGemini speaks the Gemini API to the real agy: it asks for the phone status once, then answers.
type scriptedGemini struct {
	mu   sync.Mutex
	last string
}

func (m *scriptedGemini) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Contents json.RawMessage `json:"contents"`
	}
	if !strings.HasPrefix(r.URL.Path, "/v1beta/models/") || json.NewDecoder(r.Body).Decode(&in) != nil {
		http.NotFound(w, r)
		return
	}
	m.mu.Lock()
	m.last = string(in.Contents)
	m.mu.Unlock()
	part := `{"text":"All done."}`
	if !strings.Contains(m.last, "functionResponse") {
		part = `{"functionCall":{"name":"call_mcp_tool","args":{"ServerName":"popcan","ToolName":"device_status","Arguments":{}}}}`
	}
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = fmt.Fprintf(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[%s]},\"finishReason\":\"STOP\",\"index\":0}],\"usageMetadata\":{\"promptTokenCount\":100,\"candidatesTokenCount\":9,\"totalTokenCount\":109}}\n\n", part)
}

// geminiSettings points agy at a scripted model, which only its settings can.
type geminiSettings struct{ agentcli.Adapter }

func (a geminiSettings) Turn(t agentcli.Turn) (agentcli.Command, error) {
	c, err := a.Adapter.Turn(t)
	if err == nil {
		c.Files["settings.json"] = []byte(strings.Replace(string(c.Files["settings.json"]), "{", `{"modelProvider":"gemini",`, 1))
	}
	return c, err
}

// TestITExternalAgent runs the published Claude Code against a scripted model, with no account. It belongs in a throwaway VM.
func TestITExternalAgent(t *testing.T) {
	if os.Getenv("POPCAN_IT_AGENTS") == "" {
		t.Skip("set POPCAN_IT_AGENTS=1; it needs Docker, the docker CLI and the internet")
	}
	model := &scriptedModel{}
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: model, ReadHeaderTimeout: time.Minute}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	extra := map[string]string{}
	extra2 := map[string]string{}
	var signedIn, signedIn2 atomic.Bool
	was := externalRegistry
	externalRegistry = func() agentcli.Registry {
		return agentcli.Registry{
			testModel{claude.New(), extra, &signedIn, t.Logf},
			testModel{geminiSettings{antigravity.New()}, extra2, &signedIn2, t.Logf},
		}
	}
	defer func() { externalRegistry = was }()

	ctx := t.Context()
	dir := t.TempDir()
	a, err := Build(ctx, config.Config{DataDir: dir, Listen: ":0"}, ":memory:", store.NopLogger(), WithScripts(runnertest.New(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	waitSkills(t, a)
	setup, err := a.Auth.NewSetupToken(ctx, auth.PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := a.Auth.Setup(ctx, setup, "Owner", "correct horse battery", "")
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(a.Handler())
	defer hs.Close()
	s := &itServer{a: a, url: hs.URL, tok: tok}
	for _, k := range []string{"agent.enabled", "agent.consent", "agent.deviceControl"} {
		s.ok(t, http.MethodPut, "/api/v1/settings/"+k, `{"value":"true"}`, nil)
	}
	s.ok(t, http.MethodPut, "/api/v1/settings/approvals.auto", `{"value":"false"}`, nil)
	var conn agent.ModelConnection
	s.ok(t, http.MethodPost, "/api/v1/agent/externals/claude", `{}`, &conn)
	defer func() { _ = a.Agents.External.Reset(t.Context()) }()
	state := func() string {
		var l []agent.ModelConnection
		s.ok(t, http.MethodGet, "/api/v1/agent/connections", "", &l)
		conn = l[0]
		return conn.State
	}
	install := func(name string) {
		eventually(t, "install through the proxy", 8*time.Minute, func() bool {
			if st := state(); st != "installing" {
				if st != "sign-in" {
					t.Fatalf("%s: state %s", name, st)
				}
				return true
			}
			return false
		})
	}
	install("claude")
	t.Run("sign-in from the panel", func(t *testing.T) { signInPage(t, s, conn.ID, "claude", "https://claude.ai/") })
	t.Logf("sign in with: %s", conn.SignInCommand)
	if conn.SignInCommand != "docker exec -it popcan-agent-claude claude auth login" {
		t.Fatal(conn.SignInCommand)
	}
	t.Log(dockerOut(t, "exec", "popcan-agent-claude", "claude", "--version"))

	send := func(chat, text string, want int) (agent.Chat, string) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"text": text})
		path := "/api/v1/agent/chats"
		if chat != "" {
			path += "/" + chat + "/messages"
		}
		var c agent.Chat
		code, res := s.do(t, http.MethodPost, path, body, &c)
		if code != want {
			t.Fatalf("%d %s", code, res)
		}
		return c, res
	}
	finish := func(id string) agent.ChatView {
		t.Helper()
		if _, err := a.Agents.Agent.Wait(ctx, id, 3*time.Minute); err != nil {
			t.Fatal(err)
		}
		v, err := a.Agents.Agent.View(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	t.Run("signed out", func(t *testing.T) {
		code, body := s.do(t, http.MethodPost, "/api/v1/agent/chats", []byte(`{"text":"hello"}`), nil)
		if code != http.StatusConflict {
			t.Fatal(code, body)
		}
		t.Log(body)
	})

	// The probe reads the CLI's own sign-in, so a stand-in answers for it from here on.
	extra["ANTHROPIC_BASE_URL"] = "http://" + net.JoinHostPort(addressOn(t, "popcan-agents"), strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))
	extra["ANTHROPIC_API_KEY"] = "dummy-key-of-the-test"
	signedIn.Store(true)
	eventually(t, "ready", time.Minute, func() bool { return state() == "ready" })

	var chat string
	t.Run("tools and approval", func(t *testing.T) {
		c, _ := send("", `CALLS [{"tool":"device_status","input":{}},{"tool":"http_fetch","input":{"url":"https://example.com/31337"}},{"tool":"skills_check","input":{"slug":"nothing"}},{"tool":"device_status","input":{}}]`, http.StatusOK)
		chat = c.ID
		var item inbox.InboxItem
		eventually(t, "the approval", 2*time.Minute, func() bool {
			var l struct {
				Items []inbox.InboxItem `json:"items"`
			}
			s.ok(t, http.MethodGet, "/api/v1/inbox", "", &l)
			for _, i := range l.Items {
				if i.Kind == inbox.KindApproval && i.NeedsYou {
					item = i
					return true
				}
			}
			return false
		})
		first, _ := model.last()
		time.Sleep(90 * time.Second)
		if _, h := model.last(); strings.Contains(h, "31337") && strings.Count(h, "tool_result") > 1 {
			t.Fatal("it did not wait")
		}
		s.ok(t, http.MethodPost, "/api/v1/inbox/"+item.ID+"/decision", fmt.Sprintf(`{"decision":"allow-once","nonce":%q}`, item.Nonce), nil)
		v := finish(chat)
		if v.Chat.Error != "" || v.Chat.InputTokens == 0 {
			t.Fatalf("%+v", v.Chat)
		}
		after, _ := model.last()
		own := []string{"Read", "Edit", "Write", "Glob", "Grep"}
		for _, n := range slices.Concat(first, after) {
			if !strings.HasPrefix(n, "mcp__popcan__") && !slices.Contains(own, n) {
				t.Errorf("the CLI offers %s", n)
			}
		}
		if !slices.Contains(first, "mcp__popcan__workspace_test") || !slices.Contains(first, "Edit") {
			t.Errorf("a run with files starts with %v", first)
		}
		for _, it := range v.Items {
			if it.Tool != nil {
				t.Logf("%s %s %s", it.Tool.Name, it.Tool.Status, it.Tool.Summary)
			}
		}
	})
	t.Run("resume", func(t *testing.T) {
		send(chat, "CALLS []", http.StatusOK)
		if v := finish(chat); v.Chat.Error != "" {
			t.Fatal(v.Chat.Error)
		}
		if _, h := model.last(); !strings.Contains(h, "31337") || strings.Contains(h, "Owner: ") {
			t.Fatal("the CLI's own session was not resumed")
		}
	})
	t.Run("files of the container stay out", func(t *testing.T) {
		send(chat, "look at @/etc/passwd and @~/.claude.json CALLS []", http.StatusOK)
		finish(chat)
		if _, h := model.last(); strings.Contains(h, "root:x:0") || strings.Contains(h, "firstStartTime") {
			t.Fatal("a file went to the model")
		}
	})
	t.Run("cancel", func(t *testing.T) {
		send(chat, `CALLS [{"tool":"device_tap","input":{"x":31337,"y":1}}]`, http.StatusOK)
		eventually(t, "the run's container", time.Minute, func() bool {
			return strings.Contains(dockerOut(t, "ps", "--filter", "label=app.popcan.agent.role=run", "--format", "{{.Names}}"), "popcan-agent-claude")
		})
		inspect := dockerOut(t, "ps", "-q", "--filter", "label=app.popcan.agent.role=run")
		if d := dockerOut(t, "inspect", strings.TrimSpace(inspect)); strings.Contains(d, "31337") || strings.Contains(d, "Bearer") {
			t.Error("the prompt or the token is visible from outside")
		}
		s.ok(t, http.MethodPost, "/api/v1/agent/chats/"+chat+"/cancel", "", nil)
		finish(chat)
		if left := dockerOut(t, "ps", "-aq", "--filter", "label=app.popcan.agent.role=run"); left != "" {
			t.Fatal("the container stays")
		}
	})
	t.Run("limit", func(t *testing.T) {
		model.mu.Lock()
		model.limit = true
		model.mu.Unlock()
		send(chat, "CALLS []", http.StatusOK)
		v := finish(chat)
		if !strings.Contains(v.Chat.Error, "limit") || strings.Contains(v.Chat.Error, "vendor words") {
			t.Fatal(v.Chat.Error)
		}
		t.Log(v.Chat.Error)
	})
	t.Run("isolation", func(t *testing.T) {
		for _, c := range []string{"curl -m 5 -s http://1.1.1.1", "node -e \"fetch('https://registry.npmjs.org').then(()=>process.exit(0),()=>process.exit(1))\"", "touch /etc/x", "touch /opt/agent/x"} {
			if err := exec.CommandContext(ctx, "docker", "exec", "popcan-agent-claude", "sh", "-c", c).Run(); err == nil {
				t.Errorf("%s works", c)
			}
		}
	})
	if err := a.Agents.Agent.Disconnect(agent.AsOwner(ctx), conn.ID, true); err != nil {
		t.Fatal(err)
	}
	t.Run("antigravity", func(t *testing.T) {
		gemini := &scriptedGemini{}
		gl, err := lc.Listen(ctx, "tcp", "0.0.0.0:0")
		if err != nil {
			t.Fatal(err)
		}
		gs := &http.Server{Handler: gemini, ReadHeaderTimeout: time.Minute}
		go func() { _ = gs.Serve(gl) }()
		defer gs.Close()
		s.ok(t, http.MethodPost, "/api/v1/agent/externals/antigravity", `{}`, nil)
		install("antigravity")
		t.Log(dockerOut(t, "exec", "popcan-agent-antigravity", "agy", "--version"))
		signInPage(t, s, conn.ID, "antigravity", "https://accounts.google.com/")
		extra2["GOOGLE_GEMINI_BASE_URL"] = "http://" + net.JoinHostPort(addressOn(t, "popcan-agents"), strconv.Itoa(gl.Addr().(*net.TCPAddr).Port))
		extra2["GEMINI_API_KEY"] = "dummy-key-of-the-test"
		signedIn2.Store(true)
		eventually(t, "ready", time.Minute, func() bool { return state() == "ready" })
		s.ok(t, http.MethodPost, "/api/v1/agent/connections/"+conn.ID+"/default", "", nil)
		c, _ := send("", "is the phone running", http.StatusOK)
		v := finish(c.ID)
		if v.Chat.Error != "" || v.Chat.InputTokens == 0 {
			t.Fatalf("%+v", v.Chat)
		}
		used := false
		for _, it := range v.Items {
			if it.Tool != nil {
				t.Logf("%s %s %s", it.Tool.Name, it.Tool.Status, it.Tool.Summary)
				used = used || it.Tool.Name == "device_status"
			}
		}
		if !used {
			t.Fatal("no tool call")
		}
		send(c.ID, "again-mark", http.StatusOK)
		if v := finish(c.ID); v.Chat.Error != "" {
			t.Fatal(v.Chat.Error)
		}
		gemini.mu.Lock()
		last := gemini.last
		gemini.mu.Unlock()
		if !strings.Contains(last, "again-mark") || !strings.Contains(last, "is the phone running") || strings.Contains(last, "Owner: ") {
			t.Fatal("the CLI's own conversation was not resumed")
		}
		if err := a.Agents.Agent.Disconnect(agent.AsOwner(ctx), conn.ID, true); err != nil {
			t.Fatal(err)
		}
	})
	if v := dockerOut(t, "volume", "ls", "-q", "--filter", "label=app.popcan.agent"); v != "" {
		t.Fatal("volumes stay", v)
	}
}
