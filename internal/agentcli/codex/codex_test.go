package codex

import (
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/agentclitest"
)

var records = []string{"done", "resumed", "limited", "signed-out", "no-sign-in", "failed", "session-lost"}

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
		{Name: "limited", Lines: recorded(t, "limited"), Ends: agentcli.Limited{}, Hidden: "usage limit"},
		{Name: "signed out", Lines: recorded(t, "signed-out"), Ends: agentcli.SignedOut{}, Hidden: "VENDORTEXT"},
		{Name: "never signed in", Lines: recorded(t, "no-sign-in"), Ends: agentcli.SignedOut{}, Hidden: "codex login"},
		{Name: "failed", Lines: recorded(t, "failed"), Ends: agentcli.Failed{}, Hidden: "high demand"},
		{Name: "session lost", Lines: recorded(t, "session-lost"), Ends: agentcli.SessionLost{}, Hidden: "rollout"},
	})
}

func TestDecodeRecordedRun(t *testing.T) {
	got := decode(recorded(t, "done")...)
	first, ok := got[0].(agentcli.Session)
	if !ok || len(first.ID) != 36 {
		t.Fatalf("%+v", got[0])
	}
	want := []agentcli.Event{
		agentcli.ToolUse{ID: "item_0", Name: "workspace_test", Input: json.RawMessage(`{"a":"1"}`)},
		agentcli.ToolResult{ID: "item_0", Text: `TOOL-ANSWER {"a":"1"}`},
		agentcli.Text{Text: "All done."},
		agentcli.Usage{Calls: 1, Input: 160, Output: 18, Cached: 40},
		agentcli.Session{ID: first.ID + "_200_40_0_18"},
		agentcli.Done{},
	}
	if !reflect.DeepEqual(got[1:], want) {
		t.Fatalf("%+v", got[1:])
	}
}

func TestAResumedRunCountsOnlyItself(t *testing.T) {
	got := decode(recorded(t, "resumed")...)
	if !slices.Contains(got, agentcli.Event(agentcli.Usage{Calls: 1, Input: 80, Output: 9, Cached: 20})) {
		t.Fatalf("%+v", got)
	}
	last, ok := got[len(got)-2].(agentcli.Session)
	if thread, c := split(last.ID); !ok || c != (counts{Input: 300, Cached: 60, Output: 27}) || len(thread) != 36 {
		t.Fatal(last)
	}
	start := `{"type":"popcan.start","before":{"input_tokens":900,"output_tokens":90}}`
	end := `{"type":"turn.completed","usage":{"input_tokens":100,"output_tokens":9}}`
	if got := decode(start, end); !reflect.DeepEqual(got[0], agentcli.Usage{Calls: 1, Input: 100, Output: 9}) {
		t.Fatalf("a conversation that began to count anew: %+v", got)
	}
}

func TestSessionsCarryTheirCount(t *testing.T) {
	const thread = "01a283c3-24f7-7c82-afdb-76f99a2ff1fa"
	c := counts{Input: 5, Cached: 4, Written: 3, Output: 2}
	if got, n := split(join(thread, c)); got != thread || n != c {
		t.Fatal(got, n)
	}
	for _, s := range []string{thread, "session-mark", thread + "_1_2_3", thread + "_1_2_3_x", thread + "_1_2_3_99999999999999999"} {
		if got, n := split(s); got != s || n != (counts{}) {
			t.Errorf("%q: %q %v", s, got, n)
		}
	}
	if huge := (counts{Input: 1e15, Output: 2}); join(thread, huge) != thread {
		t.Error("a count nobody can read back would lose the conversation")
	}
	if join(thread, counts{Input: -1, Output: 2}) != thread {
		t.Error("a negative count was kept")
	}
}

func TestDecodeDetails(t *testing.T) {
	offline := `{"type":"error","message":"Reconnecting... waiting for network (x)"}`
	message := `{"type":"item.completed","item":{"id":"i","type":"agent_message","text":"hi"}}`
	for _, c := range []struct {
		name  string
		lines []string
		want  []agentcli.Event
	}{
		{"a call that never began and failed", []string{`{"type":"item.completed","item":{"id":"i","type":"mcp_tool_call","server":"popcan","tool":"x","status":"failed","error":{"message":"no"}}}`}, []agentcli.Event{
			agentcli.ToolUse{ID: "i", Name: "x"}, agentcli.ToolResult{ID: "i", Text: "no", Failed: true},
		}},
		{"another server's tool is named in full", []string{`{"type":"item.started","item":{"id":"i","type":"mcp_tool_call","server":"codex","tool":"read"}}`}, []agentcli.Event{agentcli.ToolUse{ID: "i", Name: "codex.read"}}},
		{"a command that ran ends the run", []string{`{"type":"item.completed","item":{"id":"i","type":"command_execution","status":"completed"}}`}, []agentcli.Event{agentcli.Failed{}}},
		{"a file it changed ends the run", []string{`{"type":"item.completed","item":{"id":"i","type":"file_change","status":"completed"}}`}, []agentcli.Event{agentcli.Failed{}}},
		{"a command it was refused does not", []string{`{"type":"item.completed","item":{"id":"i","type":"command_execution","status":"declined"}}`}, nil},
		{"a long time without a network", slices.Repeat([]string{offline}, maxOffline), []agentcli.Event{agentcli.Failed{}}},
		{"a network that comes back", slices.Concat(slices.Repeat([]string{offline}, maxOffline-1), []string{message}, slices.Repeat([]string{offline}, maxOffline-1)), []agentcli.Event{agentcli.Text{Text: "hi"}}},
		{"words of an error are not the CLI's", []string{"Not logged in", `"Error: Not logged in"`, "warning: Error: Not logged in"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := decode(c.lines...); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestLimits(t *testing.T) {
	const clock = `{"type":"popcan.clock","now":1797501600}` // 2026-12-17 10:00 UTC
	at := func(s string) time.Time {
		x, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for text, want := range map[string]time.Time{
		"You’ve hit your usage limit. Upgrade or try again at Dec 18th, 2026 1:20 PM.": at("2026-12-18T13:20:00Z"),
		"You’ve hit your usage limit. Upgrade or try again at 1:20 PM.":                at("2026-12-17T13:20:00Z"),
		"You’ve hit your usage limit. Upgrade or try again at 12:05 AM.":               at("2026-12-18T00:05:00Z"),
		"You’ve hit your usage limit. Upgrade or try again later.":                     {},
		"You’ve hit your usage limit. Try again at Foo 99th, 2026 1:20 PM.":            {},
		"Quota exceeded. Check your plan and billing details.":                         {},
	} {
		b, _ := json.Marshal(map[string]any{"type": "turn.failed", "error": map[string]string{"message": text}})
		got := decode(clock, string(b))
		if l, ok := got[0].(agentcli.Limited); !ok || !l.Reset.Equal(want) {
			t.Errorf("%s: %+v", text, got)
		}
	}
	b, _ := json.Marshal(map[string]any{"type": "turn.failed", "error": map[string]string{"message": "You’ve hit your usage limit. Upgrade or try again at 10:00 AM."}})
	if got := decode(`{"type":"popcan.clock","now":1797501630}`, string(b)); got[0].(agentcli.Limited).Reset.After(at("2026-12-17T10:01:00Z")) {
		t.Error("a limit that ends this minute ends tomorrow:", got)
	}
	if got := decode(`{"type":"turn.failed","error":{"message":"hit your usage limit, try again at 1:20 PM"}}`); !got[0].(agentcli.Limited).Reset.IsZero() {
		t.Error("a time without a clock:", got)
	}
}

func TestTurnLeavesTheCLINothingButPopcansTools(t *testing.T) {
	c, err := New().Turn(agentcli.Turn{Prompt: "p", System: "say \"hi\"\n\x7f", Workspace: true, Session: "01a283c3-24f7-7c82-afdb-76f99a2ff1fa_5_4_3_2", MCP: agentcli.MCP{URL: "http://x/mcp", Token: "t", CallTimeout: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(c.Argv, " ")
	for _, want := range []string{
		"--ignore-user-config", "--ignore-rules", "--strict-config", "--sandbox read-only", "--disable shell_tool", "--disable hooks", "--disable plugins",
		"--disable multi_agent", `web_search="disabled"`, "project_doc_max_bytes=0", `url="http://x/mcp"`, "tool_timeout_sec=3600", "resume 01a283c3-24f7-7c82-afdb-76f99a2ff1fa -",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("no %q", want)
		}
	}
	if c.Env["CODEX_EXEC_SERVER_URL"] != "none" || strings.Contains(args, "bypass") || strings.Contains(args, "full-auto") || slices.Contains(c.Argv, "--model") {
		t.Errorf("%v %s", c.Env, args)
	}
	if got := string(c.Files[systemFile]); got != `"say \"hi\"\n\u007f"` {
		t.Error(got)
	}
	if got := string(c.Files[startFile]); got != `{"type":"popcan.start","before":{"input_tokens":5,"cached_input_tokens":4,"cache_write_input_tokens":3,"output_tokens":2}}`+"\n" {
		t.Error(got)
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
				switch e := ev.(type) {
				case agentcli.Usage:
					if e.Input < 0 || e.Output < 0 || e.Cached < 0 || e.Written < 0 {
						t.Fatalf("%+v", e)
					}
				case agentcli.Session:
					if _, c := split(e.ID); c.Input < 0 || c.Output < 0 || c.Cached < 0 || c.Written < 0 {
						t.Fatalf("%+v", e)
					}
				}
			}
		}
	})
}

func TestASmallRunHasNoToolsAndKeepsNothing(t *testing.T) {
	c, err := New().Turn(agentcli.Turn{Prompt: "p", System: "say \"s\"", Model: "gpt-6-luna", Session: "0199-old", Quick: true, MCP: agentcli.MCP{URL: "http://x/mcp", Token: "TOKEN"}})
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Join(c.Argv, " ")
	for _, want := range []string{"--ephemeral", "--disable code_mode_host", `model_reasoning_effort="low"`, `model_instructions_file="/run/popcan/system"`, "--model gpt-6-luna"} {
		if !strings.Contains(argv, want) {
			t.Errorf("%q is not in %s", want, argv)
		}
	}
	for _, not := range []string{"mcp_servers", "developer_instructions", "resume"} {
		if strings.Contains(argv, not) {
			t.Errorf("%q is in %s", not, argv)
		}
	}
	if string(c.Files[systemFile]) != `say "s"` {
		t.Errorf("%s", c.Files[systemFile])
	}
}
