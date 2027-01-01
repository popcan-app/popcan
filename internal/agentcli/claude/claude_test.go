package claude

import (
	"encoding/json"
	"os"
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
		{Name: "limited", Lines: recorded(t, "limited"), Ends: agentcli.Limited{}, Hidden: "limit text"},
		{Name: "signed out", Lines: recorded(t, "signed-out"), Ends: agentcli.SignedOut{}, Hidden: "OAuth token expired"},
		{Name: "failed", Lines: recorded(t, "failed"), Ends: agentcli.Failed{}, Hidden: "boom"},
		{Name: "session lost", Lines: recorded(t, "session-lost"), Ends: agentcli.SessionLost{}, Hidden: "No conversation"},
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
	kinds := make([]string, 0, len(got))
	for _, e := range got {
		kinds = append(kinds, strings.TrimPrefix(reflect.TypeOf(e).String(), "agentcli."))
	}
	want := []string{"Session", "Text", "ToolUse", "Usage", "ToolResult", "Text", "Usage", "Done"}
	if !slices.Equal(kinds, want) {
		t.Fatal(kinds)
	}
	use, res := got[2].(agentcli.ToolUse), got[4].(agentcli.ToolResult)
	if use.Name != "device_tap" || string(use.Input) != `{"x":5}` || res.ID != use.ID || res.Text != `tapped {"x":5}` || res.Failed {
		t.Fatalf("%+v %+v", use, res)
	}
	if u := got[3].(agentcli.Usage); u != (agentcli.Usage{Model: "claude-opus-5-5", Calls: 1, Input: 100, Output: 50, Cached: 10, Written: 20}) {
		t.Fatalf("%+v", u)
	}
}

func TestDecodeDetails(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  []agentcli.Event
	}{
		{"a rejected plan limit gives the reset time", []string{
			`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning","resetsAt":5}}`,
			`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1800000000}}`,
			`{"type":"assistant","error":"rate_limit","message":{"model":"<synthetic>","content":[{"type":"text","text":"You've hit your session limit"}]}}`,
			`{"type":"result","is_error":true}`,
		}, []agentcli.Event{agentcli.Limited{Reset: time.Unix(1800000000, 0)}}},
		{"an absurd reset time is dropped", []string{
			`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1e300}}`, `{"type":"result","is_error":true}`,
		}, []agentcli.Event{agentcli.Limited{}}},
		{"an error the CLI recovered from is no error", []string{
			`{"type":"assistant","error":"max_output_tokens","message":{"content":[]}}`, `{"type":"result","is_error":false}`,
		}, []agentcli.Event{agentcli.Done{}}},
		{"use the stream missed is a correction", []string{
			`{"type":"result","usage":{"input_tokens":7,"output_tokens":-3}}`,
		}, []agentcli.Event{agentcli.Usage{Input: 7}, agentcli.Done{}}},
		{"a result may be a string or blocks", []string{
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"x"},{"type":"tool_result","tool_use_id":"b","is_error":true,"content":[{"type":"text","text":"y"},{"type":"image"}]}]}}`,
		}, []agentcli.Event{agentcli.ToolResult{ID: "a", Text: "x"}, agentcli.ToolResult{ID: "b", Text: "y\n[image]", Failed: true}}},
		{"loading the words of a tool is no step", []string{
			`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"ToolSearch","input":{"query":"select:mcp__popcan__docs_get"}}]}}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":[{"type":"tool_reference","tool_name":"mcp__popcan__docs_get"}]}]}}`,
		}, nil},
		{"the CLI's own notes are not the agent's words", []string{
			`{"type":"assistant","message":{"model":"<synthetic>","content":[{"type":"text","text":"You are signed in as someone"}]}}`,
		}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := decode(c.lines); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestTurnKeepsTheCLIToPopcansTools(t *testing.T) {
	c, err := New().Turn(agentcli.Turn{Prompt: " /usage", System: "s", Session: "abc", MCP: agentcli.MCP{URL: "http://x/mcp", Token: "t", CallTimeout: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(c.Argv, " ")
	for _, want := range []string{"--tools ToolSearch --setting-sources  ", "--strict-mcp-config", "--permission-mode dontAsk", "--allowedTools mcp__popcan ToolSearch", "--disable-slash-commands", "--system-prompt-snapshot off", "--resume abc"} {
		if !strings.Contains(args, want) {
			t.Errorf("no %q in %s", want, args)
		}
	}
	for _, no := range []string{"--bare", "--dangerously-skip-permissions", "--model"} {
		if slices.Contains(c.Argv, no) {
			t.Errorf("%s is set", no)
		}
	}
	if c.Env["CLAUDE_CODE_DISABLE_ATTACHMENTS"] != "1" || c.Env["CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS"] != "0" {
		t.Error(c.Env)
	}
	for _, k := range []string{"CLAUDE_CODE_DISABLE_AUTO_MEMORY", "CLAUDE_CODE_DISABLE_ARTIFACT", "CLAUDE_CODE_DISABLE_WEB_FETCH", "CLAUDE_CODE_DISABLE_MCP_TASKS"} {
		if c.Env[k] != "1" {
			t.Errorf("%s is not set", k)
		}
	}
	if !strings.HasPrefix(c.Env["XDG_CACHE_HOME"], "/tmp/") {
		t.Error("the CLI's logs would stay in the home volume")
	}
	if r := New().Recipe(); r.Env["CLAUDE_CODE_DISABLE_FEATURE_FLAGS"] != "1" || r.Env["CLAUDE_CODE_DISABLE_ORG_MEMORY"] != "1" {
		t.Error(r.Env)
	}
	if p := string(c.Files["prompt"]); strings.HasPrefix(strings.TrimSpace(p), "/") || !strings.HasSuffix(p, " /usage") {
		t.Errorf("%q would run as a command", p)
	}
	var conf struct {
		MCPServers map[string]struct {
			Timeout int64             `json:"timeout"`
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(c.Files["mcp.json"], &conf); err != nil || conf.MCPServers["popcan"].Timeout != 3600000 || conf.MCPServers["popcan"].Headers["Authorization"] != "Bearer t" {
		t.Fatal(conf, err)
	}
}

func TestTheToolsAreNamedAndLoadedByNeed(t *testing.T) {
	turn := agentcli.Turn{Prompt: "p", System: "s", Tools: []string{"docs_get", "store_search"}, MCP: agentcli.MCP{URL: "http://x/mcp", Token: "t"}}
	c, err := New().Turn(turn)
	if err != nil {
		t.Fatal(err)
	}
	sys := string(c.Files["system"])
	if !strings.HasPrefix(sys, "s\n\n") || !strings.Contains(sys, "select:mcp__popcan__docs_get,") || !strings.HasSuffix(sys, ": docs_get, store_search.") {
		t.Errorf("%q", sys)
	}
	if c.Env["ENABLE_TOOL_SEARCH"] != "true" || !strings.Contains(string(c.Files["mcp.json"]), `"alwaysLoad":false`) {
		t.Error("every tool would be in every request")
	}
	turn.Quick = true
	if c, err = New().Turn(turn); err != nil || string(c.Files["system"]) != "s" {
		t.Errorf("%q, %v", c.Files["system"], err)
	}
}

func TestTurnWithFiles(t *testing.T) {
	c, err := New().Turn(agentcli.Turn{Prompt: "p", Workspace: true, MCP: agentcli.MCP{URL: "http://x/mcp", Token: "t", CallTimeout: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	if c.Dir != "/srv" {
		t.Errorf("it starts in %q", c.Dir)
	}
	args := strings.Join(c.Argv, " ")
	for _, want := range []string{
		"--restricted --add-dir /workspace /packages --settings /run/popcan/settings.json --tools Read,Edit,Write,Glob,Grep,ToolSearch --setting-sources  ",
		"--disable-slash-commands", "--strict-mcp-config --mcp-config /run/popcan/mcp.json",
		"--allowedTools mcp__popcan ToolSearch Read(//workspace/**) Edit(//workspace/**) Read(//packages/**) --permission-mode dontAsk",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("no %q in %s", want, args)
		}
	}
	for _, no := range []string{"Bash", "--dangerously-skip-permissions", "--plugin-dir", "--agents"} {
		if strings.Contains(args, no) {
			t.Errorf("%s is in %s", no, args)
		}
	}
	for _, k := range []string{"CLAUDE_CODE_DISABLE_CLAUDE_MDS", "CLAUDE_CODE_DISABLE_ATTACHMENTS", "CLAUDE_CODE_DISABLE_AUTO_MEMORY"} {
		if c.Env[k] != "1" {
			t.Errorf("%s is not set", k)
		}
	}
	var set struct {
		DisableAllHooks bool `json:"disableAllHooks"`
		Permissions     struct {
			Block  bool     `json:"blockReadsOutsideWorkingDirectories"`
			Bypass string   `json:"disableBypassPermissionsMode"`
			Deny   []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(c.Files["settings.json"], &set); err != nil || !set.DisableAllHooks || !set.Permissions.Block || set.Permissions.Bypass != "disable" {
		t.Fatal(set, err)
	}
	for _, want := range []string{"Bash", "WebFetch", "Skill", "Read(//home/**)", "Edit(//home/**)", "Edit(//packages/**)", "Read(//proc/**)", "Read(//run/**)"} {
		if !slices.Contains(set.Permissions.Deny, want) {
			t.Errorf("%s is not denied", want)
		}
	}
	home := New().Recipe().Home
	if !strings.HasPrefix(home, "/home/") {
		t.Errorf("the sign-in is in %s, which no rule denies", home)
	}
}

func TestDecodeFileTools(t *testing.T) {
	for _, c := range []struct {
		tool, input, file string
		writes            bool
	}{
		{"Read", `{"file_path":"/workspace/shared/a.ts"}`, "/workspace/shared/a.ts", false},
		{"Write", `{"file_path":"/workspace/../home/node/x"}`, "/home/node/x", true},
		{"Edit", `{"file_path":"a"}`, "/srv/a", true},
		{"NotebookEdit", `{"notebook_path":"/workspace/a.ipynb"}`, "/workspace/a.ipynb", true},
		{"Grep", `{"pattern":"x","path":"/workspace"}`, "", false},
		{"mcp__popcan__Read", `{"file_path":"/x"}`, "", false},
		{"Read", `[]`, "/srv", false},
	} {
		got := decode([]string{`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"` + c.tool + `","input":` + c.input + `}]}}`})
		if u, ok := got[0].(agentcli.ToolUse); !ok || u.File != c.file || u.Writes != c.writes {
			t.Errorf("%s %s: %+v", c.tool, c.input, got)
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
				if u, ok := ev.(agentcli.Usage); ok && (u.Input < 0 || u.Output < 0 || u.Cached < 0 || u.Written < 0) {
					t.Fatalf("%+v", u)
				}
			}
		}
	})
}

func TestASmallRunHasNoToolsAndKeepsNothing(t *testing.T) {
	c, err := New().Turn(agentcli.Turn{Prompt: "p", System: "s", Model: "haiku", Session: "old", Quick: true, MCP: agentcli.MCP{URL: "http://x/mcp", Token: "TOKEN"}})
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Join(c.Argv, " ")
	for _, want := range []string{"--tools  ", "--strict-mcp-config", "--effort low", "--no-session-persistence", "--system-prompt-file /run/popcan/system", "--model haiku"} {
		if !strings.Contains(argv, want) {
			t.Errorf("%q is not in %s", want, argv)
		}
	}
	for _, not := range []string{"--mcp-config /", "--resume", "--allowedTools"} {
		if strings.Contains(argv, not) {
			t.Errorf("%q is in %s", not, argv)
		}
	}
	if len(c.Files) != 2 {
		t.Error(len(c.Files))
	}
}
