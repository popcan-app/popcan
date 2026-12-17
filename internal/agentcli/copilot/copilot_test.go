package copilot

import (
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/agentclitest"
)

var records = []string{"done", "resumed", "limited", "signed-out", "no-sign-in", "refused", "offline", "failed", "session-lost"}

func recorded(t testing.TB, name string) []string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func decode(lines ...string) []agentcli.Event {
	var out []agentcli.Event
	d := New().Decoder()
	for _, l := range lines {
		out = append(out, d.Line([]byte(l))...)
	}
	return out
}

func TestConformance(t *testing.T) {
	agentclitest.Run(t, New(), []agentclitest.Output{
		{Name: "done", Lines: recorded(t, "done"), Ends: agentcli.Done{}},
		{Name: "resumed", Lines: recorded(t, "resumed"), Ends: agentcli.Done{}},
		{Name: "limited", Lines: recorded(t, "limited"), Ends: agentcli.Limited{}, Hidden: "VENDORTEXT"},
		{Name: "signed out", Lines: recorded(t, "signed-out"), Ends: agentcli.SignedOut{}, Hidden: "COPILOT_PROVIDER"},
		{Name: "never signed in", Lines: recorded(t, "no-sign-in"), Ends: agentcli.SignedOut{}, Hidden: "GITHUB_TOKEN"},
		{Name: "refused", Lines: recorded(t, "refused"), Ends: agentcli.SignedOut{}, Hidden: "credentials"},
		{Name: "offline", Lines: recorded(t, "offline"), Ends: agentcli.Failed{}, Hidden: "network"},
		{Name: "failed", Lines: recorded(t, "failed"), Ends: agentcli.Failed{}, Hidden: "VENDORTEXT"},
		{Name: "session lost", Lines: recorded(t, "session-lost"), Ends: agentcli.SessionLost{}, Hidden: "matched"},
	})
}

func TestDecodeRecordedRun(t *testing.T) {
	got := decode(recorded(t, "done")...)
	if s, ok := got[0].(agentcli.Session); !ok || len(s.ID) != 36 {
		t.Fatalf("%+v", got[0])
	}
	u := agentcli.Usage{Model: "gpt-5.5", Calls: 1, Output: 9}
	want := []agentcli.Event{
		u,
		agentcli.ToolUse{ID: "call_1", Name: "workspace_test", Input: json.RawMessage(`{"a":"1"}`)},
		agentcli.ToolResult{ID: "call_1", Text: `TOOL-ANSWER {"a":"1"}`},
		agentcli.Text{Text: "All done."},
		u,
		agentcli.Usage{Model: "gpt-5.5", Input: 160, Cached: 40},
		agentcli.Done{},
	}
	if !reflect.DeepEqual(got[1:], want) {
		t.Fatalf("%+v", got[1:])
	}
}

func TestAResumedRunCountsOnlyItself(t *testing.T) {
	got := decode(recorded(t, "resumed")...)
	want := []agentcli.Event{agentcli.Usage{Model: "gpt-5.5", Input: 80, Cached: 20}, agentcli.Done{}}
	if !reflect.DeepEqual(got[len(got)-2:], want) {
		t.Fatalf("%+v", got)
	}
}

func TestDecodeDetails(t *testing.T) {
	end := func(code string) string { return `{"type":"popcan.end","code":` + code + `}` }
	for _, c := range []struct {
		name  string
		lines []string
		want  []agentcli.Event
	}{
		{"a tool it was refused", []string{
			`{"type":"tool.execution_start","data":{"toolCallId":"c","toolName":"bash","arguments":{"command":"id"}}}`,
			`{"type":"tool.execution_complete","data":{"toolCallId":"c","success":false,"error":{"message":"denied"}}}`,
		}, []agentcli.Event{agentcli.ToolUse{ID: "c", Name: "bash", Input: json.RawMessage(`{"command":"id"}`)}, agentcli.ToolResult{ID: "c", Text: "denied", Failed: true}}},
		{"an end without a beginning is nothing", []string{`{"type":"tool.execution_complete","data":{"toolCallId":"c","success":true}}`}, nil},
		{"another server keeps the CLI's name", []string{`{"type":"tool.execution_start","data":{"toolCallId":"c","toolName":"other-x","mcpServerName":"other","mcpToolName":"x"}}`}, []agentcli.Event{agentcli.ToolUse{ID: "c", Name: "other-x"}}},
		{"an error it got over", []string{`{"type":"session.start","data":{"sessionId":"s"}}`, `{"type":"session.error","data":{"errorType":"rate_limit","statusCode":429}}`, end("0")}, []agentcli.Event{agentcli.Session{ID: "s"}, agentcli.Done{}}},
		{"nothing at all is no success", []string{end("0")}, []agentcli.Event{agentcli.Failed{}}},
		{"an end without a code", []string{`{"type":"popcan.end"}`}, nil},
		{"tokens in the middle of a run do not count", []string{`{"type":"session.shutdown","data":{"modelMetrics":{"m":{"usage":{"inputTokens":5}}}}}`}, nil},
		{"a count that began anew", []string{
			`{"type":"popcan.before"}`, `{"type":"session.shutdown","data":{"modelMetrics":{"m":{"usage":{"inputTokens":500,"outputTokens":50}}}}}`,
			`{"type":"popcan.after"}`, `{"type":"session.shutdown","data":{"modelMetrics":{"m":{"usage":{"inputTokens":5,"outputTokens":1}}}}}`,
		}, []agentcli.Event{agentcli.Usage{Model: "m", Input: 5, Output: 1}}},
		{"a run that was stopped is not counted twice", []string{
			`{"type":"popcan.before"}`, `{"type":"session.shutdown","data":{"modelMetrics":{"m":{"usage":{"inputTokens":100,"outputTokens":9}}}}}`,
			`{"type":"assistant.message","data":{"model":"m","content":"said before","outputTokens":9}}`,
			`{"type":"session.resume","data":{"sessionId":"s"}}`, `{"type":"assistant.message","data":{"model":"m","outputTokens":9}}`,
			`{"type":"popcan.after"}`, `{"type":"session.shutdown","data":{"modelMetrics":{"m":{"usage":{"inputTokens":300,"outputTokens":27}}}}}`,
		}, []agentcli.Event{agentcli.Session{ID: "s"}, agentcli.Usage{Model: "m", Calls: 1, Output: 9}, agentcli.Usage{Model: "m", Input: 200}}},
		{"a run that wrote no sum counts what it said", []string{
			`{"type":"popcan.before"}`, `{"type":"session.shutdown","data":{"modelMetrics":{"m":{"usage":{"inputTokens":100,"outputTokens":9}}}}}`,
			`{"type":"assistant.message","data":{"model":"m","content":"said before","outputTokens":9}}`,
			`{"type":"session.resume","data":{"sessionId":"s"}}`, `{"type":"assistant.message","data":{"model":"m","outputTokens":4}}`,
			`{"type":"popcan.after"}`, `{"type":"session.shutdown","data":{"modelMetrics":{"m":{"usage":{"inputTokens":100,"outputTokens":9}}}}}`,
			`{"type":"assistant.message","data":{"model":"m","content":"said before","outputTokens":9}}`, `{"type":"assistant.message","data":{"model":"m","outputTokens":4}}`, end("1"),
		}, []agentcli.Event{agentcli.Session{ID: "s"}, agentcli.Usage{Model: "m", Calls: 1, Output: 4}, agentcli.Failed{}}},
		{"what the log repeats after the run is not said again", []string{
			`{"type":"session.start","data":{"sessionId":"s"}}`, `{"type":"popcan.after"}`, `{"type":"assistant.message","data":{"model":"m","content":"hi","outputTokens":9}}`, end("1"),
		}, []agentcli.Event{agentcli.Session{ID: "s"}, agentcli.Failed{}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := decode(c.lines...); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestTurnLeavesTheCLINothingButPopcansTools(t *testing.T) {
	c, err := New().Turn(agentcli.Turn{Prompt: "p", Workspace: true, MCP: agentcli.MCP{URL: "http://x/mcp", Token: "t", CallTimeout: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(c.Argv, " ")
	for _, want := range []string{
		"--available-tools popcan", "--allow-tool popcan", "--deny-tool shell", "--deny-tool write", "--deny-tool read", "--deny-tool url", "--disallow-temp-dir",
		"--disable-builtin-mcps", "--no-custom-instructions", "--no-auto-update", "--sync-session=off", "--disable-client-telemetry",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("no %q", want)
		}
	}
	for _, no := range []string{"--allow-all", "--yolo", "--add-dir", "--model", "--trust-folder"} {
		if strings.Contains(args, no) {
			t.Errorf("%s is set", no)
		}
	}
	if r := New().Recipe(); r.Env["COPILOT_PKG_CACHE_HOME"] != agentcli.ProgramDir || !strings.Contains(r.Install, "COPILOT_SEA_EXTRACT_ONLY=1") {
		t.Error("the code it runs is unpacked into the home, where runs can write")
	}
	if c.Env["COPILOT_ALLOW_PROCESS_SPAWN"] != "0" {
		t.Error("it may start processes")
	}
	var conf struct {
		MCPServers map[string]mcpServer `json:"mcpServers"`
	}
	if err := json.Unmarshal(c.Files[mcpFile], &conf); err != nil || len(conf.MCPServers) != 1 {
		t.Fatal(conf, err)
	}
	if s := conf.MCPServers["popcan"]; s.URL != "http://x/mcp" || s.Timeout != 3_600_000 || s.Headers["Authorization"] != "Bearer t" || s.Defer != "never" {
		t.Fatalf("%+v", s)
	}
	for _, s := range []string{start, New().Recipe().Install} {
		if out, err := exec.CommandContext(t.Context(), "sh", "-n", "-c", s).CombinedOutput(); err != nil {
			t.Errorf("%v %s", err, out)
		}
	}
}

func FuzzDecoder(f *testing.F) {
	for _, n := range records {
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
