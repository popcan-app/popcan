package antigravity

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/agentclitest"
)

func recorded(t testing.TB, name string) []string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func TestConformance(t *testing.T) {
	agentclitest.Run(t, New(), []agentclitest.Output{
		{Name: "done", Lines: recorded(t, "done"), Ends: agentcli.Done{}},
		{Name: "limited", Lines: recorded(t, "limited"), Ends: agentcli.Limited{}, Hidden: "SECRETTEXT"},
		{Name: "signed out", Lines: recorded(t, "signed-out"), Ends: agentcli.SignedOut{}, Hidden: "authentication"},
		{Name: "failed", Lines: recorded(t, "failed"), Ends: agentcli.Failed{}, Hidden: "SECRETTEXT"},
		{Name: "session lost", Lines: recorded(t, "session-lost"), Ends: agentcli.SessionLost{}, Hidden: "not found"},
	})
}

func decode(lines []string) []agentcli.Event {
	var out []agentcli.Event
	d := New().Decoder()
	for _, l := range lines {
		out = append(out, d.Line([]byte(l))...)
	}
	return out
}

func TestDecodeRecordedRun(t *testing.T) {
	got := decode(recorded(t, "done"))
	if s, ok := got[0].(agentcli.Session); !ok || s.ID == "" {
		t.Fatalf("%+v", got[0])
	}
	u := agentcli.Usage{Calls: 1, Input: 100, Output: 9, Cached: 20}
	want := []agentcli.Event{
		agentcli.Text{Text: "Looking."},
		u,
		agentcli.ToolUse{ID: "2", Name: "device_look", Input: json.RawMessage(`{"device":"d1"}`)},
		agentcli.ToolResult{ID: "2", Text: "battery 80%"},
		agentcli.Text{Text: "The battery is at 80%."},
		u,
		agentcli.Done{},
	}
	if !reflect.DeepEqual(got[1:], want) {
		t.Fatalf("%+v", got[1:])
	}
}

func TestDecodeDetails(t *testing.T) {
	step := func(s string) string { return `{"event":"step_update","step_update":{` + s + `}}` }
	for _, c := range []struct {
		name  string
		lines []string
		want  []agentcli.Event
	}{
		{"parts of an answer are one text", []string{
			step(`"step_index":1,"state":"ACTIVE","step_type":"agent_response","text_delta":"One "`),
			step(`"step_index":1,"state":"DONE","step_type":"agent_response","text_delta":"device.\n"`),
		}, []agentcli.Event{agentcli.Text{Text: "One device."}}},
		{"a refused tool of the CLI itself failed", []string{
			step(`"step_index":2,"state":"ERROR","step_type":"tool","tool_info":{"name":"run_command","parameters":{"CommandLine":"id"},"error":{"message":"denied"}}`),
		}, []agentcli.Event{
			agentcli.ToolUse{ID: "2", Name: "run_command", Input: json.RawMessage(`{"CommandLine":"id"}`)},
			agentcli.ToolResult{ID: "2", Text: "denied", Failed: true},
		}},
		{"reading a tool's schema is no step of the chat", []string{
			step(`"step_index":2,"state":"DONE","step_type":"tool","tool_info":{"name":"read_file","parameters":{"Path":"/home/node/.gemini/antigravity-cli/mcp/popcan/device_tap.json"},"output":"1 lines"}`),
		}, nil},
		{"another server keeps the CLI's name of the call", []string{
			step(`"step_index":2,"state":"ACTIVE","step_type":"tool","tool_info":{"name":"call_mcp_tool","parameters":{"ServerName":"other","ToolName":"device_tap"}}`),
		}, []agentcli.Event{agentcli.ToolUse{ID: "2", Name: "call_mcp_tool", Input: json.RawMessage(`{"ServerName":"other","ToolName":"device_tap"}`)}}},
		{"a step ends once and negative usage is nothing", []string{
			step(`"step_index":3,"state":"DONE","step_type":"agent_response","usage":{"input_tokens":-5,"output_tokens":2}`),
			step(`"step_index":3,"state":"DONE","step_type":"agent_response","text_delta":"again"`),
		}, []agentcli.Event{agentcli.Usage{Calls: 1, Output: 2}}},
		{"cancelled is no success", []string{`{"event":"result","result":{"status":"CANCELED"}}`}, []agentcli.Event{agentcli.Failed{}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := decode(c.lines); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestTurnKeepsTheCLIToPopcansTools(t *testing.T) {
	c, err := New().Turn(agentcli.Turn{Prompt: "/usage \"x\"", Session: "abc", MCP: agentcli.MCP{URL: "http://x/mcp", Token: "t", CallTimeout: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(c.Argv, " ")
	for _, want := range []string{"--disable-slash-commands", `--settings "$settings"`, "/run/popcan/settings.json", "--conversation abc"} {
		if !strings.Contains(args, want) {
			t.Errorf("no %q in %s", want, args)
		}
	}
	for _, no := range []string{"--dangerously-skip-permissions", "--model"} {
		if slices.Contains(c.Argv, no) {
			t.Errorf("%s is set", no)
		}
	}
	var in struct {
		Event   string
		Message struct{ Content string }
	}
	if err := json.Unmarshal(c.Files[promptFile], &in); err != nil || in.Event != "user" || in.Message.Content != "/usage \"x\"" || strings.Count(string(c.Files[promptFile]), "\n") != 1 {
		t.Fatalf("%s %v", c.Files[promptFile], err)
	}
	var set struct{ Permissions permissions }
	if err := json.Unmarshal(c.Files[settingsFile], &set); err != nil || !slices.Equal(set.Permissions.Allow, []string{"mcp(popcan/*)"}) {
		t.Fatal(set, err)
	}
	for _, want := range []string{"command(*)", "write_file(*)", "read_url(*)", "execute_url(*)", "download_url(*)", "unsandboxed(*)", "read_file(/run)", "read_file(/tmp)", "read_file(/proc)"} {
		if !slices.Contains(set.Permissions.Deny, want) {
			t.Errorf("%s is not denied", want)
		}
	}
	var conf struct {
		MCPServers map[string]struct {
			ServerURL      string            `json:"serverUrl"`
			TimeoutSeconds int               `json:"timeoutSeconds"`
			Headers        map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(c.Files[mcpFile], &conf); err != nil {
		t.Fatal(err)
	}
	if s := conf.MCPServers["popcan"]; s.ServerURL != "http://x/mcp" || s.TimeoutSeconds != 3600 || s.Headers["Authorization"] != "Bearer t" {
		t.Fatalf("%+v", s)
	}
}

func TestTurnWithFiles(t *testing.T) {
	c, err := New().Turn(agentcli.Turn{Prompt: "p", Workspace: true, MCP: agentcli.MCP{URL: "http://x/mcp", Token: "t", CallTimeout: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range c.Argv {
		if strings.Contains(a, agentcli.WorkspaceDir) || a == "--add-dir" {
			t.Errorf("%q makes the workspace a project folder, whose MCP servers and hooks run", a)
		}
	}
	var set struct{ Permissions permissions }
	if err := json.Unmarshal(c.Files[settingsFile], &set); err != nil || !slices.Equal(set.Permissions.Allow, []string{"mcp(popcan/*)", "read_file(/workspace)", "write_file(/workspace)", "read_file(/packages)"}) {
		t.Fatal(set, err)
	}
	for _, want := range []string{"command(*)", "read_url(*)", "execute_url(*)", "download_url(*)", "unsandboxed(*)", "write_file(/home)", "write_file(/tmp)", "write_file(/packages)", "write_file(/workspace/.popcan)", "read_file(/run)", "read_file(/proc)", "read_file(/tmp)"} {
		if !slices.Contains(set.Permissions.Deny, want) {
			t.Errorf("%s is not denied", want)
		}
	}
}

func TestEverythingAroundTheOpenFoldersIsDenied(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		node = "bun"
	}
	root := t.TempDir()
	for _, p := range []string{"home/node/.gemini/antigravity-cli/mcp/popcan", "home/node/.gemini/antigravity-cli/log", "home/node/.config", "home/node/a (b)", "home/other", "workspace/shared", "packages", "etc"} {
		if err := os.MkdirAll(filepath.Join(root, p), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"home/node/.gemini/oauth_creds.json", "home/node/.gemini/antigravity-cli/token"} {
		if err := os.WriteFile(filepath.Join(root, p), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	set := filepath.Join(t.TempDir(), "settings.json")
	b, _ := json.Marshal(map[string]any{"kept": true, "permissions": permissions{Allow: []string{"mcp(popcan/*)", "read_file(" + root + "/workspace)", "read_file(" + root + "/packages)"}, Deny: []string{"command(*)"}}})
	if err := os.WriteFile(set, b, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), node, "-e", strings.Replace(closed, `around("/")`, `around("`+root+`")`, 1), set, root+"/home/node/.gemini/antigravity-cli/mcp").CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	var got struct {
		Kept        bool
		Permissions permissions
	}
	if err := json.Unmarshal(out, &got); err != nil || !got.Kept || len(got.Permissions.Allow) != 3 {
		t.Fatalf("%v %s", err, out)
	}
	want := []string{"command(*)"}
	for _, p := range []string{"etc", "home/node/.config", "home/node/.gemini/antigravity-cli/log", "home/node/.gemini/antigravity-cli/token", "home/node/.gemini/oauth_creds.json", "home/other"} {
		want = append(want, "read_file("+root+"/"+p+")", "write_file("+root+"/"+p+")")
	}
	if deny := slices.Sorted(slices.Values(got.Permissions.Deny)); !slices.Equal(deny, slices.Sorted(slices.Values(want))) {
		t.Fatalf("%q", deny)
	}
}

func TestTheGuardRefusesEveryPathThatIsNotOpen(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		node = "bun"
	}
	call := func(tool, p string) string {
		b, _ := json.Marshal(map[string]any{"toolCall": map[string]any{"name": tool, "args": map[string]any{"Path": p}}, "stepIdx": 1})
		return string(b)
	}
	const schema = "/home/node/.gemini/antigravity-cli/mcp/popcan/workspace_test.json"
	for _, c := range []struct {
		name, in           string
		withFiles, without bool
	}{
		{"a file of the workspace", call("read_file", "/workspace/shared/a.ts"), true, false},
		{"the workspace", call("read_file", "/workspace"), true, false},
		{"a write below it", call("write_file", "/workspace/shared/a.ts"), true, false},
		{"an edit below it", call("edit_file", "/workspace/shared/a.ts"), true, false},
		{"a package", call("read_file", "/packages/node_modules/a/index.js"), true, false},
		{"a write to a package", call("write_file", "/packages/a"), false, false},
		{"a tool's schema", call("read_file", schema), true, true},
		{"a write to a schema", call("write_file", schema), false, false},
		{"out of the schemas", call("read_file", "/home/node/.gemini/antigravity-cli/mcp/../antigravity-oauth-token"), false, false},
		{"out of the workspace", call("read_file", "/workspace/../home/node/x"), false, false},
		{"a folder with a similar name", call("read_file", "/workspace2/x"), false, false},
		{"the root", call("read_file", "/"), false, false},
		{"the home", call("read_file", "/home/node"), false, false},
		{"an odd name", call("read_file", "/home/node/my sign-in (1).json"), false, false},
		{"another way to the root", call("read_file", "/proc/self/root/workspace/x"), false, false},
		{"a relative path", call("read_file", "workspace/x"), false, false},
		{"a home by its short name", call("read_file", "~/x"), false, false},
		{"no path", `{"toolCall":{"name":"read_file","args":{}}}`, false, false},
		{"a path that is no text", `{"toolCall":{"name":"read_file","args":{"Path":["/workspace/x"]}}}`, false, false},
		{"a script", `{"toolCall":{"name":"run_workflow","args":{"Script":"return 1"}}}`, false, false},
		{"a script with a path", call("run_workflow", "/workspace/x"), false, false},
		{"its own question", `{"toolCall":{"name":"ask_question","args":{"questions":[{"question":"Which?"}]}}}`, false, false},
		{"its own question with a path", call("ask_question", "/workspace/x"), false, false},
		{"no JSON", `{`, false, false},
		{"nothing", ``, false, false},
	} {
		for files, want := range map[bool]bool{true: c.withFiles, false: c.without} {
			turn, err := New().Turn(agentcli.Turn{Prompt: "p", Workspace: files, MCP: agentcli.MCP{URL: "http://x/mcp", Token: "t"}})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			for name, b := range turn.Files {
				if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.CommandContext(t.Context(), node, filepath.Join(dir, guardFile))
			cmd.Stdin = strings.NewReader(c.in)
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(c.name, err)
			}
			var got map[string]string
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("%s: %q", c.name, out)
			}
			decision := "deny"
			if want {
				decision = "ask"
			}
			if got["decision"] != decision {
				t.Errorf("%s, with files %v: %s", c.name, files, out)
			}
			if strings.Contains(c.in, "ask_question") && got["reason"] != "Ask with ask_owner of Popcan." {
				t.Errorf("%s: %s", c.name, out)
			}
		}
	}
}

func TestTheGuardIsAskedBeforeEveryFile(t *testing.T) {
	c, err := New().Turn(agentcli.Turn{Prompt: "p", MCP: agentcli.MCP{URL: "http://x/mcp", Token: "t"}})
	if err != nil {
		t.Fatal(err)
	}
	var hooks map[string]struct {
		PreToolUse []struct {
			Matcher string
			Hooks   []struct{ Command string }
		}
	}
	if err := json.Unmarshal(c.Files[hooksFile], &hooks); err != nil || len(hooks) != 1 {
		t.Fatalf("%s %v", c.Files[hooksFile], err)
	}
	for _, h := range hooks {
		if len(h.PreToolUse) != 1 || h.PreToolUse[0].Matcher != "read_file|write_file|edit_file|run_workflow|ask_question" || h.PreToolUse[0].Hooks[0].Command != "node /run/popcan/"+guardFile {
			t.Errorf("%+v", h)
		}
	}
	if !strings.Contains(strings.Join(c.Argv, " "), "/run/popcan/"+hooksFile) {
		t.Error("the hooks do not get into the CLI's project folder")
	}
}

func TestDecodeFileTools(t *testing.T) {
	for _, c := range []struct {
		tool, path, file string
		writes, hidden   bool
	}{
		{tool: "read_file", path: "/workspace/shared/a.ts", file: "/workspace/shared/a.ts"},
		{tool: "read_file", path: "/home/node/.gemini/antigravity-cli/mcp/popcan/workspace_test.json", hidden: true},
		{tool: "read_file", path: "/workspace/../home/node/x", file: "/home/node/x"},
		{tool: "read_file", path: "/home/node/.gemini/antigravity-cli/mcp/../antigravity-oauth-token", file: "/home/node/.gemini/antigravity-cli/antigravity-oauth-token"},
		{tool: "write_file", path: "/workspace/../home/node/x", file: "/home/node/x", writes: true},
		{tool: "edit_file", path: "x", file: "/tmp/work/x", writes: true},
		{tool: "run_command", path: "/workspace/x"},
	} {
		got := decode([]string{`{"event":"step_update","step_update":{"step_index":2,"state":"ACTIVE","step_type":"tool","tool_info":{"name":"` + c.tool + `","parameters":{"Path":"` + c.path + `"}}}}`})
		if c.hidden {
			if len(got) != 0 {
				t.Errorf("%s %s: %+v", c.tool, c.path, got)
			}
			continue
		}
		if u, ok := got[0].(agentcli.ToolUse); !ok || u.File != c.file || u.Writes != c.writes {
			t.Errorf("%s %s: %+v", c.tool, c.path, got)
		}
	}
}

func FuzzDecoder(f *testing.F) {
	for _, n := range []string{"done", "limited", "signed-out", "failed", "session-lost"} {
		f.Add([]byte(strings.Join(recorded(f, n), "\n")))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		d := New().Decoder()
		for l := range strings.SplitSeq(string(b), "\n") {
			for _, ev := range d.Line([]byte(l)) {
				if u, ok := ev.(agentcli.Usage); ok && (u.Input < 0 || u.Output < 0 || u.Cached < 0) {
					t.Fatalf("%+v", u)
				}
			}
		}
	})
}

func TestTokensFromTheCacheAreApartFromTheInput(t *testing.T) {
	d := New().Decoder()
	line := `{"event":"step_update","step_update":{"conversation_id":"c","step_index":1,"state":"DONE","step_type":"agent_response","text_delta":"Hi","usage":{"input_tokens":4000,"output_tokens":9,"cache_read_tokens":120000}}}`
	want := agentcli.Usage{Calls: 1, Input: 4000, Output: 9, Cached: 120000}
	if got := d.Line([]byte(line)); !slices.Contains(got, agentcli.Event(want)) {
		t.Fatalf("%+v", got)
	}
}
