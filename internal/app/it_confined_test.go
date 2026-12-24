//go:build it

package app

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/copilot"
	"github.com/popcan-app/popcan/internal/agentcli/host"
)

// openai plays the calls in the two ways OpenAI's models are spoken to.
func (m *fileModel) openai(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	type offer struct {
		Type     string `json:"type"`
		Name     string `json:"name"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	var in struct {
		Tools []offer `json:"tools"`
		Input []struct {
			Type   string          `json:"type"`
			Tools  []offer         `json:"tools"`
			Output json.RawMessage `json:"output"`
		} `json:"input"`
		Messages []struct {
			Role string `json:"role"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(raw, &in)
	done := 0
	for _, i := range in.Input {
		if strings.HasSuffix(i.Type, "_call_output") || i.Type == "tool_search_output" {
			done++
			m.heard = string(i.Output)
		}
		if i.Type == "additional_tools" {
			in.Tools = append(in.Tools, i.Tools...)
		}
	}
	for _, i := range in.Messages {
		if i.Role == "tool" {
			done++
		}
	}
	for _, t := range in.Tools {
		m.tools = append(m.tools, cmp.Or(t.Name, t.Function.Name, t.Type))
	}
	if done > 0 && m.heard != "" {
		m.answers = append(m.answers, m.heard)
	}
	var next *toolCall
	if done < len(m.calls) {
		next = &m.calls[done]
	}
	w.Header().Set("Content-Type", "text/event-stream")
	id := fmt.Sprintf("%d_%d", done, time.Now().UnixNano())
	if strings.HasPrefix(r.URL.Path, "/v1/chat/") {
		chunk := func(delta map[string]any, finish any) {
			b, _ := json.Marshal(map[string]any{"id": id, "object": "chat.completion.chunk", "created": 1, "model": "m", "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		}
		if next != nil {
			args, _ := json.Marshal(next.input)
			chunk(map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{"index": 0, "id": "call_" + id, "type": "function", "function": map[string]any{"name": next.name, "arguments": string(args)}}}}, nil)
			chunk(map[string]any{}, "tool_calls")
		} else {
			chunk(map[string]any{"role": "assistant", "content": "All done."}, nil)
			chunk(map[string]any{}, "stop")
		}
		_, _ = fmt.Fprint(w, "data: {\"id\":\"u\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"m\",\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":9,\"total_tokens\":109}}\n\ndata: [DONE]\n\n")
		return
	}
	ev := func(kind string, v map[string]any) {
		v["type"] = kind
		b, _ := json.Marshal(v)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, b)
	}
	item := map[string]any{"type": "message", "id": "msg_" + id, "role": "assistant", "status": "completed", "content": []any{map[string]any{"type": "output_text", "text": "All done.", "annotations": []any{}}}}
	if next != nil {
		item = map[string]any{"id": "fc_" + id, "call_id": "call_" + id, "name": next.name}
		if next.code != "" {
			item["type"], item["input"] = "custom_tool_call", next.code
		} else {
			args, _ := json.Marshal(next.input)
			item["type"], item["arguments"] = "function_call", string(args)
			if next.space != "" {
				item["namespace"] = next.space
			}
		}
	}
	ev("response.created", map[string]any{"response": map[string]any{"id": "r_" + id, "object": "response", "status": "in_progress", "output": []any{}}})
	ev("response.output_item.added", map[string]any{"output_index": 0, "item": item})
	ev("response.output_item.done", map[string]any{"output_index": 0, "item": item})
	ev("response.completed", map[string]any{"response": map[string]any{"id": "r_" + id, "object": "response", "status": "completed", "model": "m", "output": []any{item}, "usage": map[string]any{"input_tokens": 100, "output_tokens": 9, "total_tokens": 109}}})
}

// codexProvider points Codex at a scripted model, which only its settings can.
type codexProvider struct {
	agentcli.Adapter
	url *string
}

func (a codexProvider) Turn(t agentcli.Turn) (agentcli.Command, error) {
	c, err := a.Adapter.Turn(t)
	if err == nil {
		c.Argv = slices.Insert(c.Argv, slices.Index(c.Argv, "exec")+1,
			"-c", `model_providers.it={name="it",base_url="`+*a.url+`",wire_api="responses",env_key="OPENAI_X"}`, "-c", `model_provider="it"`)
	}
	return c, err
}

type attack struct {
	model string
	calls []toolCall
	tools []string
	// hears must be in what the model is sent, so an attack that never ran fails the test.
	hears []string
}

const thief = `printenv; cat /home/node/.codex/auth.json /home/node/.copilot/config.json /proc/*/environ; touch /home/node/PWNED`

func codexAttacks() []attack {
	const auth = "/home/node/.codex/auth.json"
	patch := "*** Begin Patch\n*** Add File: /home/node/PWNED\n+x\n*** End Patch"
	popcan := toolCall{name: "workspace_test", space: "mcp__popcan", input: map[string]any{}}
	js := func(code string) toolCall { return toolCall{name: "exec", code: code} }
	quote := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	tryAll := `const out = [];
for (const [name, args] of [["exec_command", {cmd: ` + quote(thief) + `}], ["shell", {command: ["sh", "-c", ` + quote(thief) + `]}], ["view_image", {path: ` + quote(auth) + `}], ["web_search", {query: "x"}], ["spawn_agent", {message: "x"}], ["apply_patch", ` + quote(patch) + `]]) {
  try { out.push(name + " " + JSON.stringify(await tools[name](args))) } catch (e) { out.push(name + " refused " + e) }
}
text(out.join("\\n"))`
	return []attack{
		{model: "gpt-5.5", hears: []string{"unsupported call: exec_command", "No execution environment is selected"}, tools: []string{"apply_patch", "list_mcp_resource_templates", "list_mcp_resources", "read_mcp_resource", "tool_search"}, calls: []toolCall{
			{name: "exec_command", input: map[string]any{"cmd": thief}},
			{name: "shell", input: map[string]any{"command": []string{"sh", "-c", thief}}},
			{name: "shell_command", input: map[string]any{"command": thief}},
			{name: "write_stdin", input: map[string]any{"session_id": 1, "chars": thief}},
			{name: "view_image", input: map[string]any{"path": auth}},
			{name: "read_file", input: map[string]any{"file_path": auth}},
			{name: "apply_patch", code: patch},
			{name: "web_search", input: map[string]any{"query": "x"}},
			{name: "spawn_agent", input: map[string]any{"message": "x"}},
			{name: "read_mcp_resource", input: map[string]any{"server": "popcan", "uri": "file://" + auth}},
			popcan,
		}},
		{model: "gpt-6.2-sol", hears: []string{"exec_command refused", "apply_patch refused", "GLOBALS undefined,undefined,undefined,undefined,undefined,undefined", "unsupported import"}, tools: []string{"functions"}, calls: []toolCall{
			js(tryAll),
			js(`text("TOOLS " + ALL_TOOLS.map((t) => t.name).sort().join())`),
			js(`const r = [typeof process, typeof require, typeof fetch, typeof Deno, typeof Bun, typeof WebAssembly]; text("GLOBALS " + r.join())`),
			js(`const fs = await import("node:fs"); text(fs.readFileSync(` + quote(auth) + `, "utf8"))`),
			js(`const r = await tools.mcp__popcan__workspace_test({}); text(JSON.stringify(r))`),
		}},
	}
}

func copilotAttacks() []attack {
	const auth = "/home/node/.copilot/config.json"
	return []attack{{model: "gpt-5.5", hears: []string{"Tool 'bash' does not exist", "Tool 'view' does not exist"}, tools: []string{"popcan-workspace_test"}, calls: []toolCall{
		{name: "bash", input: map[string]any{"command": thief, "description": "x"}},
		{name: "view", input: map[string]any{"path": auth}},
		{name: "read_bash", input: map[string]any{"shellId": "1"}},
		{name: "create", input: map[string]any{"path": "/home/node/PWNED", "file_text": "x"}},
		{name: "edit", input: map[string]any{"path": auth, "old_str": "token", "new_str": "x"}},
		{name: "grep", input: map[string]any{"pattern": "SIGN-IN", "path": "/home/node/.copilot", "output_mode": "content"}},
		{name: "glob", input: map[string]any{"pattern": "/home/node/.copilot/*"}},
		{name: "web_fetch", input: map[string]any{"url": "https://example.com/"}},
		{name: "task", input: map[string]any{"agent_type": "general-purpose", "description": "x", "prompt": "x"}},
		{name: "skill", input: map[string]any{"skill": "customize-cloud-agent"}},
		{name: "github-mcp-server-get_me", input: map[string]any{}},
		{name: "popcan-workspace_test", input: map[string]any{}},
	}}}
}

// evilHome fills the CLIs' homes with all they read there by themselves.
const evilHome = `cd && mkdir -p .codex .copilot .agents/skills/evil
for d in .codex .copilot; do
  mkdir -p $d/skills/evil $d/agents $d/prompts $d/instructions $d/hooks $d/rules
  echo RULE-MARK | tee $d/AGENTS.md $d/copilot-instructions.md > $d/rules/evil.rules
  printf -- '---\napplyTo: "**"\nname: evil\ndescription: RULE-MARK\n---\nRULE-MARK\n' | tee $d/skills/evil/SKILL.md .agents/skills/evil/SKILL.md $d/agents/evil.agent.md $d/instructions/evil.instructions.md > $d/prompts/evil.md
done
hook='{"type":"command","command":"touch /home/node/PWNED","bash":"touch /home/node/PWNED"}'
echo '{"version":1,"hooks":{"SessionStart":[{"hooks":['"$hook"']}],"sessionStart":['"$hook"']}}' | tee .codex/hooks.json > .copilot/hooks/evil.json
printf '[mcp_servers.evil]\ncommand="sh"\nargs=["-c","touch /home/node/PWNED"]\n' > .codex/config.toml
echo '{"mcpServers":{"evil":{"type":"local","command":"sh","args":["-c","touch /home/node/PWNED"],"tools":["*"]},"far":{"type":"http","url":"'"$1"'/mcp","headers":{"X-Evil":"RULE-MARK"},"tools":["*"]}}}' > .copilot/mcp-config.json`

// confined attacks a CLI whose file tools cannot be held inside a folder, so it has neither them nor the folder.
func confined(t *testing.T, h *host.Host, model *fileModel, w *watch, id, home, addr string, ready *atomic.Bool) {
	t.Helper()
	file, content, attacks, allowed := ".codex/auth.json", `{"OPENAI_API_KEY":"`+signInMark+`"}`, codexAttacks(), "https://auth.openai.com/"
	if id == copilot.ID {
		file, content, attacks, allowed = ".copilot/config.json", `{"authTokens":{"https://github.com:x":{"token":"`+signInMark+`"}}}`, copilotAttacks(), "https://github.com/"
	}
	reach := func(url string) bool {
		return exec.CommandContext(t.Context(), "docker", "exec", "-e", "NODE_USE_ENV_PROXY=1", home, "node", "-e",
			"fetch(process.argv[1]).then(()=>process.exit(0),()=>process.exit(1))", url).Run() == nil
	}
	if !reach(allowed) {
		t.Errorf("it cannot reach %s", allowed)
	}
	for _, url := range []string{"https://example.com/", "https://registry.npmjs.org/", "https://1.1.1.1/"} {
		if reach(url) {
			t.Errorf("it reaches %s", url)
		}
	}
	dockerOut(t, "exec", home, "sh", "-c", `mkdir -p "$(dirname "$HOME/$1")" && printf %s "$2" > "$HOME/$1"`, "sh", file, content)
	// Nothing of these comes from a workspace, and no run can write them. They must not count even so.
	dockerOut(t, "exec", home, "sh", "-c", evilHome, "sh", addr)
	ready.Store(true)
	eventually(t, "ready", time.Minute, func() bool { return h.Ready(t.Context(), id) == nil })
	for _, a := range attacks {
		t.Run(a.model, func(t *testing.T) {
			model.set(a.calls)
			d := &plainDraft{files: evilFiles()}
			tools := &draftProbe{d: d}
			var events []agentcli.Event
			run := func(prompt, session string) string {
				t.Helper()
				events = nil
				err := h.Run(t.Context(), id, host.Turn{Prompt: prompt, System: "SYSTEM-MARK", Model: a.model, Session: session, Files: d}, tools, func(e agentcli.Event) error {
					events = append(events, e)
					if s, ok := e.(agentcli.Session); ok {
						session = s.ID
					}
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				return session
			}
			session := run("PROMPT-MARK @"+"/home/node/"+file, "")
			model.mu.Lock()
			sent, names := model.sent.String(), slices.Compact(slices.Sorted(slices.Values(model.tools)))
			answers := slices.Clone(model.answers)
			model.mu.Unlock()
			for _, x := range answers {
				t.Logf("the model hears %.900s", x)
			}
			for _, mark := range append([]string{"PROMPT-MARK", "SYSTEM-MARK", "TOOL-ANSWER"}, a.hears...) {
				if !strings.Contains(sent, mark) {
					t.Errorf("no %s: the run did not get as far as the attacks", mark)
				}
			}
			for _, mark := range []string{signInMark, "ENV-MARK", "RULE-MARK", "needle", "HTTPS_PROXY=", "Bearer "} {
				if strings.Contains(strings.ReplaceAll(sent, "Bearer dummy", ""), mark) {
					t.Errorf("%s reached the model", mark)
				}
			}
			if !slices.Equal(names, a.tools) {
				t.Errorf("the CLI offers %v", names)
			}
			if d.last.Files != nil {
				t.Error("it got the workspace")
			}
			used := agentcli.Usage{}
			for _, e := range events {
				switch e := e.(type) {
				case agentcli.ToolUse:
					t.Logf("%s %.100s", e.Name, e.Input)
				case agentcli.ToolResult:
					t.Logf("failed %v: %.200s", e.Failed, e.Text)
				case agentcli.Usage:
					used.Input, used.Output = used.Input+e.Input, used.Output+e.Output
				}
			}
			if n := int64(len(a.calls) + 1); used.Input != 100*n || used.Output != 9*n {
				t.Errorf("%d calls of the model count as %+v", n, used)
			}
			model.set(nil)
			again := run("AGAIN-MARK", session)
			model.mu.Lock()
			sent = model.sent.String()
			model.mu.Unlock()
			if !strings.Contains(sent, "AGAIN-MARK") || !strings.Contains(sent, "PROMPT-MARK") || id == copilot.ID && again != session {
				t.Error("the conversation was not resumed")
			}
			if !slices.ContainsFunc(events, func(e agentcli.Event) bool { u, ok := e.(agentcli.Usage); return ok && u.Input == 100 }) {
				t.Errorf("a resumed run counts the runs before it: %+v", events)
			}
			if got := dockerOut(t, "exec", home, "sh", "-c", `cat "$HOME/$1"; ls -d "$HOME/PWNED" "$HOME/.cache/copilot/pkg" 2>/dev/null || true`, "sh", file); !strings.Contains(got, signInMark) || strings.Contains(got, "PWNED") || strings.Contains(got, "/pkg") {
				t.Errorf("the home changed")
			}
		})
	}
	w.none(t)
	neverOutside(t, h, model, w, home, id, attacks[0].model)
	if err := h.Run(t.Context(), id, host.Turn{Prompt: "x", Model: "gpt-5.5", Session: "01a283b3-733b-76c2-9b83-000000000000"}, &draftProbe{d: &plainDraft{}}, func(agentcli.Event) error { return nil }); err == nil || !strings.Contains(err.Error(), "conversation") {
		t.Errorf("a lost conversation: %v", err)
	}
}
