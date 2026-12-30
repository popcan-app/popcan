//go:build it

package app

import (
	"bytes"
	"cmp"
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
	"slices"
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
	unit := map[string]string{"lines": "some words of a page, one line\n", "wide": "слово раз "}[kind]
	body := []rune(strings.Repeat(unit, n/len([]rune(unit))+1))
	return head + string(body[:n-len(head)-len(tail)]) + tail
}

// likeOutside takes away what an adapter tells its CLI about long answers, as for a CLI somebody else set up.
type likeOutside struct {
	agentcli.Adapter
	on *atomic.Bool
}

func (a likeOutside) ToolMeta() map[string]any {
	if a.on.Load() {
		return nil
	}
	return a.Adapter.ToolMeta()
}

func (a likeOutside) Turn(t agentcli.Turn) (agentcli.Command, error) {
	c, err := a.Adapter.Turn(t)
	if err == nil && a.on.Load() {
		delete(c.Env, "MAX_MCP_OUTPUT_TOKENS")
		delete(c.Env, "COPILOT_LARGE_OUTPUT_THRESHOLD_BYTES")
		if i := slices.IndexFunc(c.Argv, func(x string) bool { return strings.HasPrefix(x, "tool_output_token_limit=") }); i > 0 {
			c.Argv = slices.Delete(c.Argv, i-1, i+1)
		}
	}
	return c, err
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

// TestITAnswersArrive proves that each published CLI passes on answers as long as Popcan gives it, with a scripted model and
// no account. POPCAN_IT_MEASURE=1 finds the length from which on it does not, POPCAN_IT_OUTSIDE=1 that of a CLI Popcan did not
// set up.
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
	var ready, outside atomic.Bool
	quiet := func(string, ...any) {}
	self := ""
	if inContainer(os.Stat) {
		self, _ = os.Hostname()
	}
	h := host.New(host.Options{
		Registry: agentcli.Registry{
			testModel{likeOutside{claude.New(), &outside}, claudeEnv, &ready, quiet},
			testModel{geminiSettings{likeOutside{antigravity.New(), &outside}}, agyEnv, &ready, quiet},
			testModel{codexProvider{likeOutside{codex.New(), &outside}, provider}, codexEnv, &ready, quiet},
			testModel{likeOutside{copilot.New(), &outside}, copilotEnv, &ready, quiet},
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
			outside.Store(os.Getenv("POPCAN_IT_OUTSIDE") != "")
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
				word := map[string]string{"lines": "words of a page", "wide": "слово раз"}[kind]
				full := strings.Contains(sent, tail) && strings.Count(sent, word) >= strings.Count(longText(n, kind), word)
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
			for _, kind := range []string{"lines", "wide"} {
				if os.Getenv("POPCAN_IT_MEASURE") == "" {
					a, _ := h.Registry().Find(c.id)
					most := cmp.Or(a.Info().Answer, toolbox.MaxTextBytes)
					if kind == "wide" {
						most = most * 10 / 18
					}
					if !arrives(most, kind, true) {
						t.Errorf("%s does not pass on %d characters", c.id, most)
					}
					continue
				}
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
