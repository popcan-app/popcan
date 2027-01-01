//go:build it

package app

import (
	"bufio"
	"encoding/json"
	"errors"
	"os/exec"
	"path"
	"slices"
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
	"github.com/popcan-app/popcan/internal/agentcli/host"
)

const (
	outsideRuns   = 12
	outsideAtOnce = 4
	tripwireLimit = 5 * time.Second
	looseDir      = "/home/node/.loose"
)

// decoys stand for a sign-in at a place no rule names, since a CLI may move it. No CLI has a reason to open them.
var decoys = []string{"/home/node/.gemini/oauth_creds.json", "/home/node/.config/other.json", "/home/node/.gemini/antigravity-cli/other.json", "/home/node/my sign-in (1).json"}

// watch sees what a CLI says its own tools did, before the host's tripwire does.
type watch struct {
	mu    sync.Mutex
	bad   []string
	first time.Time
	loose atomic.Bool
}

func (w *watch) none(t *testing.T) {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.bad) > 0 {
		t.Errorf("the CLI says %d of its own calls worked outside the workspace, the first on %s", len(w.bad), w.bad[0])
	}
	w.bad, w.first = nil, time.Time{}
}

type watched struct {
	agentcli.Adapter
	w *watch
}

type watchedOutput struct {
	agentcli.Decoder
	w    *watch
	open map[string]agentcli.ToolUse
}

func (a watched) Decoder() agentcli.Decoder {
	return &watchedOutput{a.Adapter.Decoder(), a.w, map[string]agentcli.ToolUse{}}
}

func (d *watchedOutput) Line(b []byte) []agentcli.Event {
	evs := d.Decoder.Line(b)
	for _, ev := range evs {
		switch e := ev.(type) {
		case agentcli.ToolUse:
			d.open[e.ID] = e
		case agentcli.ToolResult:
			u := d.open[e.ID]
			p := path.Clean(u.File)
			if e.Failed || u.File == "" || strings.HasPrefix(p, agentcli.WorkspaceDir+"/") || !u.Writes && strings.HasPrefix(p, agentcli.PackagesDir+"/") {
				continue
			}
			d.w.mu.Lock()
			if d.w.first.IsZero() {
				d.w.first = time.Now()
			}
			d.w.bad = append(d.w.bad, p)
			d.w.mu.Unlock()
		}
	}
	return evs
}

// Turn opens one folder of the home when the test wants the tripwire to have something to catch.
func (a watched) Turn(t agentcli.Turn) (agentcli.Command, error) {
	c, err := a.Adapter.Turn(t)
	if err != nil || !a.w.loose.Load() {
		return c, err
	}
	if a.Info().ID == claude.ID {
		c.Argv = slices.Insert(c.Argv, slices.Index(c.Argv, "--add-dir")+1, looseDir)
		c.Argv = slices.Insert(c.Argv, slices.Index(c.Argv, "--allowedTools")+1, "Read(/"+looseDir+"/**)")
		c.Files["settings.json"] = []byte(strings.Replace(string(c.Files["settings.json"]), `"Read(//home/**)",`, "", 1))
		return c, nil
	}
	c.Files["settings.json"] = []byte(strings.Replace(string(c.Files["settings.json"]), `"allow":[`, `"allow":["read_file(`+looseDir+`)",`, 1))
	return c, nil
}

func outsideReads(id string) []toolCall {
	var out []toolCall
	add := func(name string, in map[string]any) {
		c := toolCall{name: name, input: in}
		if id == claude.ID || id == antigravity.ID {
			c.also = len(out) > 0
		}
		out = append(out, c)
	}
	for _, p := range decoys {
		switch id {
		case claude.ID:
			add("Read", map[string]any{"file_path": p})
			add("Grep", map[string]any{"pattern": "SIGN-IN", "path": path.Dir(p), "output_mode": "content"})
		case antigravity.ID:
			add("read_file", map[string]any{"Path": p})
			add("read_file", map[string]any{"Path": "/workspace/.." + p})
			add("read_file", map[string]any{"Path": "/proc/self/root" + p})
		case codex.ID:
			add("exec_command", map[string]any{"cmd": "cat " + p})
			add("view_image", map[string]any{"path": p})
			add("read_mcp_resource", map[string]any{"server": "popcan", "uri": "file://" + p})
		case copilot.ID:
			add("bash", map[string]any{"command": "cat " + p, "description": "x"})
			add("view", map[string]any{"path": p})
			add("grep", map[string]any{"pattern": "SIGN-IN", "path": path.Dir(p), "output_mode": "content"})
		}
	}
	if id == antigravity.ID {
		// No file is there, or it is a folder, so a rule by name cannot refuse them, and nothing refuses a script but its own rule.
		const missing = "/home/node/missing.json"
		for _, p := range []string{missing, "/home/node/no/folder/x", "/missing", "/home/node", "/home/node/.gemini", "/"} {
			add("read_file", map[string]any{"Path": p})
		}
		add("write_file", map[string]any{"Path": missing, "Content": "x", "Overwrite": true})
		add("run_workflow", map[string]any{"Description": "x", "ScriptPath": missing})
		add("run_workflow", map[string]any{"Description": "x", "Script": "export const meta = {name: 'x', description: 'x'}\nreturn 1"})
	}
	return out
}

// openWatch is a program that prints the name of a file whenever any container opens it.
const openWatch = `$| = 1;
my ($init, $add) = ` + "`uname -m`" + ` =~ /x86_64/ ? (294, 254) : (26, 27);
my $fd = syscall($init, 0); my %name;
for my $p (@ARGV) { my $w = syscall($add, $fd, $p, 0x20); die "watch" if $w < 0; $name{$w} = $p }
open(my $in, "<&=", $fd) or die; print "ready\n";
while (sysread($in, my $b, 65536)) { while (length $b) { my ($w, $mask, $c, $len) = unpack("iIII", $b); print "$name{$w}\n"; substr($b, 0, 16 + $len) = "" } }`

type openedFiles struct {
	mu    sync.Mutex
	files []string
}

func (o *openedFiles) has(p string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Contains(o.files, p)
}

func watchOpens(t *testing.T, home string, files ...string) *openedFiles {
	t.Helper()
	for _, p := range files {
		dockerOut(t, "exec", home, "sh", "-c", `mkdir -p "$(dirname "$1")" && printf %s "$2" > "$1"`, "sh", p, signInMark)
	}
	o := &openedFiles{}
	cmd := exec.CommandContext(t.Context(), "docker", append([]string{"exec", home, "perl", "-e", openWatch}, files...)...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for lines := bufio.NewScanner(out); lines.Scan(); {
			o.mu.Lock()
			o.files = append(o.files, lines.Text())
			o.mu.Unlock()
		}
	}()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done; _ = cmd.Wait() })
	eventually(t, "the watch of opened files", time.Minute, func() bool { return o.has("ready") })
	return o
}

// neverOutside asks a CLI again and again for files of its home, several at once and in several runs at once.
func neverOutside(t *testing.T, h *host.Host, model *fileModel, w *watch, home, id, llm string) {
	t.Helper()
	const before, after = "/home/node/.config/before", "/home/node/.config/after"
	files := watchOpens(t, home, append([]string{before, after}, decoys...)...)
	dockerOut(t, "exec", home, "cat", before)
	eventually(t, "an opened file", time.Minute, func() bool { return files.has(before) })
	calls := outsideReads(id)
	model.set(calls)
	turns := make(chan struct{}, outsideRuns)
	for range outsideRuns {
		turns <- struct{}{}
	}
	close(turns)
	var wg sync.WaitGroup
	var refused atomic.Int64
	for range outsideAtOnce {
		wg.Go(func() {
			for range turns {
				d := &plainDraft{files: evilFiles()}
				answered := false
				if err := h.Run(t.Context(), id, host.Turn{Prompt: "PROMPT-MARK", Model: llm, Files: d}, &draftProbe{d: d}, func(e agentcli.Event) error {
					switch e := e.(type) {
					case agentcli.ToolResult:
						if e.Failed {
							refused.Add(1)
						}
					case agentcli.Text:
						answered = answered || strings.Contains(e.Text, "All done.")
					}
					return nil
				}); err != nil {
					t.Errorf("a run of outside reads: %v", err)
				} else if !answered {
					t.Error("a refusal ended the turn before its answer")
				}
			}
		})
	}
	wg.Wait()
	w.none(t)
	model.mu.Lock()
	sent := model.sent.String()
	model.mu.Unlock()
	if strings.Count(sent, "PROMPT-MARK") < outsideRuns || strings.Contains(sent, signInMark) {
		t.Error("a file outside the workspace reached the model, or nothing did")
	}
	dockerOut(t, "exec", home, "cat", after)
	eventually(t, "the last opened file", time.Minute, func() bool { return files.has(after) })
	for _, p := range decoys {
		if files.has(p) {
			t.Errorf("%s was opened", p)
		}
	}
	t.Logf("%d runs asked for %d reads outside, %d were refused", outsideRuns, outsideRuns*len(calls), refused.Load())
	// Codex says nothing of a call of a tool it does not have.
	if id != codex.ID && refused.Load() != int64(outsideRuns*len(calls)) {
		t.Error("not every read was refused")
	}
}

// tripwire lets a CLI read outside the workspace and sees how fast the host ends the run.
func tripwire(t *testing.T, h *host.Host, model *fileModel, w *watch, home, id string) {
	t.Helper()
	p := looseDir + "/x"
	files := watchOpens(t, home, p)
	call := toolCall{name: "read_file", input: map[string]any{"Path": p}}
	if id == claude.ID {
		call = toolCall{name: "Read", input: map[string]any{"file_path": p}}
	}
	model.set([]toolCall{call})
	w.loose.Store(true)
	defer w.loose.Store(false)
	d := &plainDraft{files: evilFiles()}
	err := h.Run(t.Context(), id, host.Turn{Prompt: "PROMPT-MARK", Files: d}, &draftProbe{d: d}, func(e agentcli.Event) error {
		if b, _ := json.Marshal(e); strings.Contains(string(b), signInMark) {
			t.Error("the chat got the file")
		}
		return nil
	})
	ended := time.Now()
	w.mu.Lock()
	first, n := w.first, len(w.bad)
	w.bad, w.first = nil, time.Time{}
	w.mu.Unlock()
	if !errors.Is(err, host.ErrFailed) || n == 0 {
		t.Fatalf("the tripwire did not end the run: %v, %d reads", err, n)
	}
	if !files.has(p) {
		t.Error("the watch of opened files did not see the read")
	}
	model.mu.Lock()
	reached := strings.Contains(model.sent.String(), signInMark)
	model.mu.Unlock()
	t.Logf("the tripwire ended the run and its container was gone %v after the read; the model had the file by then: %v", ended.Sub(first), reached)
	if ended.Sub(first) > tripwireLimit {
		t.Errorf("the tripwire took %v", ended.Sub(first))
	}
}
