//go:build it

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/antigravity"
	"github.com/popcan-app/popcan/internal/agentcli/claude"
	"github.com/popcan-app/popcan/internal/agentcli/codex"
	"github.com/popcan-app/popcan/internal/agentcli/copilot"
	"github.com/popcan-app/popcan/internal/agentcli/gateway"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type longAnswers struct{}

func (longAnswers) Tools() []toolbox.Tool {
	return []toolbox.Tool{{Name: "long_text", Description: "A text of a given length", Schema: json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer"},"kind":{"type":"string"}},"required":["n","kind"]}`)}}
}

func (longAnswers) Call(_ context.Context, _ string, args json.RawMessage) (toolbox.Result, bool) {
	var in struct {
		N    int
		Kind string
	}
	_ = json.Unmarshal(args, &in)
	return toolbox.Result{Text: longText(in.N, in.Kind)}, false
}

func longText(n int, kind string) string {
	head, tail := fmt.Sprintf("HEAD-%s-%d-", kind, n), fmt.Sprintf("-TAIL-%s-%d-", kind, n)
	unit := map[string]string{"line": "abcdefghi ", "lines": "some words of a page, one line\n", "wide": "слово раз ", "json": `{"a":"b \"c\""},` + "\n"}[kind]
	body := []rune(strings.Repeat(unit, n/len([]rune(unit))+1))
	return head + string(body[:n-len(head)-len(tail)]) + tail
}

type keptBodies struct {
	next http.Handler
	mu   sync.Mutex
	last string
}

func (k *keptBodies) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	k.mu.Lock()
	k.last = string(b)
	k.mu.Unlock()
	r.Body = io.NopCloser(bytes.NewReader(b))
	k.next.ServeHTTP(w, r)
}

// TestITAnswersArrive finds how long an answer of a tool may be for each published CLI, with a scripted model and no account.
func TestITAnswersArrive(t *testing.T) {
	if os.Getenv("POPCAN_IT_AGENTS") == "" {
		t.Skip("set POPCAN_IT_AGENTS=1; it needs Docker, the docker CLI and the internet")
	}
	model := &fileModel{}
	kept := &keptBodies{next: model}
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: kept, ReadHeaderTimeout: time.Minute}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	claudeEnv, agyEnv, codexEnv, copilotEnv := map[string]string{}, map[string]string{}, map[string]string{}, map[string]string{}
	provider := new(string)
	var ready atomic.Bool
	quiet := func(string, ...any) {}
	self := ""
	if inContainer(os.Stat) {
		self, _ = os.Hostname()
	}
	h := host.New(host.Options{
		Registry: agentcli.Registry{
			testModel{claude.New(), claudeEnv, &ready, quiet}, testModel{geminiSettings{antigravity.New()}, agyEnv, &ready, quiet},
			testModel{codexProvider{codex.New(), provider}, codexEnv, &ready, quiet}, testModel{copilot.New(), copilotEnv, &ready, quiet},
		},
		Runtime: docker.NewAgents("it-answers", func(context.Context) docker.Config {
			return docker.Config{Socket: "unix:///var/run/docker.sock", Self: self}
		}),
		Gateway: gateway.New(gateway.Options{Allow: publicOnly(net.InterfaceAddrs, func() ([]netip.Prefix, error) { return nil, nil })}), Log: slog.New(slog.NewTextHandler(t.Output(), nil)),
	})
	defer func() { _ = h.Close() }()
	defer func() { _ = h.Reset(context.Background()) }()

	for _, c := range []struct {
		id, model string
		call      func(in map[string]any) toolCall
	}{
		{antigravity.ID, "", func(in map[string]any) toolCall {
			return toolCall{name: "call_mcp_tool", input: map[string]any{"ServerName": "popcan", "ToolName": "long_text", "Arguments": in}}
		}},
		{claude.ID, "", func(in map[string]any) toolCall { return toolCall{name: "mcp__popcan__long_text", input: in} }},
		{codex.ID, "gpt-5.5", func(in map[string]any) toolCall { return toolCall{name: "long_text", space: "mcp__popcan", input: in} }},
		{codex.ID, "gpt-6.2-sol", func(in map[string]any) toolCall {
			b, _ := json.Marshal(in)
			return toolCall{name: "exec", code: `const r = await tools.mcp__popcan__long_text(` + string(b) + `); text(r.content.map((c) => c.text).join(""))`}
		}},
		{copilot.ID, "gpt-5.5", func(in map[string]any) toolCall { return toolCall{name: "popcan-long_text", input: in} }},
	} {
		t.Run(c.id+c.model, func(t *testing.T) {
			ready.Store(false)
			if h.Status(t.Context(), c.id).State != host.StateReady {
				installed(t, h, c.id)
			}
			ready.Store(true)
			addr := "http://" + net.JoinHostPort(addressOn(t, docker.AgentsNetwork), strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))
			*provider = addr + "/v1"
			maps.Copy(claudeEnv, map[string]string{"ANTHROPIC_BASE_URL": addr, "ANTHROPIC_API_KEY": "dummy"})
			maps.Copy(agyEnv, map[string]string{"GOOGLE_GEMINI_BASE_URL": addr, "GEMINI_API_KEY": "dummy"})
			maps.Copy(codexEnv, map[string]string{"OPENAI_X": "dummy"})
			maps.Copy(copilotEnv, map[string]string{"COPILOT_PROVIDER_BASE_URL": *provider, "COPILOT_PROVIDER_API_KEY": "dummy", "COPILOT_OFFLINE": "true"})
			eventually(t, "ready", time.Minute, func() bool { return h.Ready(t.Context(), c.id) == nil })
			arrives := func(n int, kind string, show bool) bool {
				t.Helper()
				model.set([]toolCall{c.call(map[string]any{"n": n, "kind": kind})})
				var answer *agentcli.ToolResult
				if err := h.Run(t.Context(), c.id, host.Turn{Prompt: "PROMPT-MARK", System: "SYSTEM-MARK", Model: c.model}, longAnswers{}, func(e agentcli.Event) error {
					if r, ok := e.(agentcli.ToolResult); ok {
						answer = &r
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				kept.mu.Lock()
				sent := kept.last
				kept.mu.Unlock()
				var pretty any
				_ = json.Unmarshal([]byte(sent), &pretty)
				tail := fmt.Sprintf("-TAIL-%s-%d-", kind, n)
				full := strings.Contains(sent, tail) && strings.Count(sent, "words of a page") >= strings.Count(longText(n, kind), "words of a page")
				told := -1
				if answer != nil {
					told = len([]rune(answer.Text))
				}
				t.Logf("%s %s %d: arrives %v, the CLI tells %d characters, request %d bytes", c.id, kind, n, full, told, len(sent))
				if show && !full {
					i := max(strings.LastIndex(sent, "esult"), strings.LastIndex(sent, "utput"), strings.LastIndex(sent, "functionResponse"), 0)
					t.Logf("instead %.1500s", sent[i:])
					if answer != nil {
						t.Logf("told failed=%v %.600s", answer.Failed, answer.Text)
					}
				}
				return full
			}
			for _, kind := range []string{"lines", "line", "wide", "json"} {
				good, bad := 1000, 0
				for _, n := range []int{8000, 20000, 95000, 300000} {
					if arrives(n, kind, true) {
						good = n
					} else {
						bad = n
						break
					}
				}
				for bad > 0 && bad-good > max(good/200, 16) {
					if mid := (good + bad) / 2; arrives(mid, kind, false) {
						good = mid
					} else {
						bad = mid
					}
				}
				t.Logf("RESULT %s %s %s: %d arrives, %d does not", c.id, c.model, kind, good, bad)
			}
		})
	}
}
