package host_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/workspace"
)

// draft is a draft without git: the files below shared/ are taken, all others are refused.
type draft struct {
	mu     sync.Mutex
	files  map[string]string
	seen   map[string]string
	pushed int
	fail   int
	down   bool
}

func newDraft() *draft { return &draft{files: map[string]string{"shared/a.ts": "a"}} }

func (d *draft) all() map[string]string {
	out := maps.Clone(d.files)
	out["AGENTS.md"] = "guide"
	return out
}

func (d *draft) Open(context.Context) ([]workspace.File, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.down {
		return nil, errors.New("no repository")
	}
	d.seen = d.all()
	var out []workspace.File
	for p, text := range d.seen {
		out = append(out, workspace.File{Path: p, Text: text, ReadOnly: p == "AGENTS.md"})
	}
	return out, nil
}

func (d *draft) Take(_ context.Context, got workspace.Listing, skip func(string) bool) (workspace.Changes, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fail > 0 {
		d.fail--
		return workspace.Changes{}, errors.New("busy")
	}
	var ch workspace.Changes
	for p, text := range got.Files {
		if skip(p) || d.seen[p] == text {
			continue
		}
		if !strings.HasPrefix(p, "shared/") {
			ch.Refused, ch.Remove = append(ch.Refused, p+" is refused"), append(ch.Remove, p)
			continue
		}
		d.files[p] = text
	}
	for p := range got.Refused {
		ch.Refused, ch.Remove = append(ch.Refused, p+" is refused"), append(ch.Remove, p)
	}
	for p, text := range d.all() {
		if got.Files[p] != text && !skip(p) {
			ch.Put = append(ch.Put, workspace.File{Path: p, Text: text})
		}
	}
	d.seen = d.all()
	return ch, nil
}

func (d *draft) Pushed() { d.mu.Lock(); d.pushed++; d.mu.Unlock() }

func (d *draft) get(p string) string { d.mu.Lock(); defer d.mu.Unlock(); return d.files[p] }

func (d *draft) set(p, text string) { d.mu.Lock(); d.files[p] = text; d.mu.Unlock() }

type draftTools struct {
	d     *draft
	calls []string
}

func (*draftTools) Tools() []toolbox.Tool {
	var out []toolbox.Tool
	for _, n := range []string{"workspace_test", "device_status"} {
		out = append(out, toolbox.Tool{Name: n, Schema: json.RawMessage(`{"type":"object"}`)})
	}
	return out
}

func (x *draftTools) Call(_ context.Context, name string, _ json.RawMessage) (toolbox.Result, bool) {
	x.calls = append(x.calls, name+":"+x.d.get("shared/a.ts"))
	if name == "workspace_test" {
		x.d.set("shared/tool.ts", "by the tool")
	}
	return toolbox.Result{Text: "ok"}, false
}

func (b bench) files(t *testing.T, d *draft, script func(c *fake.CLI)) ([]string, []string, error) {
	t.Helper()
	b.rt.Set(func(r *fake.Runtime) { r.Script = script })
	x := &draftTools{d: d}
	var kept []string
	err := b.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "hi", System: "sys", Files: d}, x, func(e agentcli.Event) error {
		if n, ok := e.(agentcli.NotKept); ok {
			kept = append(kept, n.Files...)
		}
		return nil
	})
	return x.calls, kept, err
}

func TestFilesFollowTheDraft(t *testing.T) {
	b, d := ready(t), newDraft()
	calls, kept, err := b.files(t, d, func(c *fake.CLI) {
		if !c.Turn.Workspace || !strings.HasPrefix(c.Turn.System, "sys\n\n") || !strings.Contains(c.Turn.System, "/workspace/AGENTS.md") {
			t.Errorf("%+v", c.Turn)
		}
		if text, ok := c.Disk.Read("shared/a.ts"); !ok || text != "a" {
			t.Error(text)
		}
		for _, p := range []string{".env", "CLAUDE.md", ".claude/settings.json", ".agents/mcp_config.json", "AGENTS.md"} {
			if c.Write(p, "x") == nil {
				t.Errorf("%s can be written", p)
			}
		}
		if err := c.Write("shared/a.ts", "a2"); err != nil {
			t.Error(err)
		}
		c.Use("device_status", "{}")
		c.Use("workspace_test", "{}")
		if text, _ := c.Disk.Read("shared/tool.ts"); text != "by the tool" {
			t.Errorf("the tool's change is not in the files: %q", text)
		}
		_ = c.Write("shared/last.ts", "last")
		c.End("done", 0)
	})
	if err != nil || len(kept) != 0 || !slices.Equal(calls, []string{"device_status:a", "workspace_test:a2"}) {
		t.Fatal(calls, kept, err)
	}
	if d.get("shared/last.ts") != "last" || d.get("shared/a.ts") != "a2" {
		t.Fatal(d.files)
	}
	b.rt.Set(func(r *fake.Runtime) {
		if c := r.Runs[len(r.Runs)-1]; c.Workspace == nil || c.After == nil {
			t.Error("the run had no files")
		}
	})
}

func TestRefusedFilesStopTheTool(t *testing.T) {
	b, d := ready(t), newDraft()
	calls, kept, err := b.files(t, d, func(c *fake.CLI) {
		_ = c.Disk.Write("apps/CLAUDE.md", "x")
		_ = c.Disk.Symlink("shared/link.ts", "/home/node/.claude/.credentials.json")
		text, failed := c.Use("workspace_test", "{}")
		if !failed || !strings.Contains(text, "apps/CLAUDE.md is refused") || !strings.Contains(text, "shared/link.ts is refused") {
			t.Errorf("%v %s", failed, text)
		}
		if slices.Contains(c.Disk.Files(), "apps/CLAUDE.md") {
			t.Error("a refused file stays")
		}
		if text, failed = c.Use("workspace_test", "{}"); failed || text != "ok" {
			t.Errorf("%v %s", failed, text)
		}
		_ = c.Disk.Write("apps/late.md", "x")
		c.End("done", 0)
	})
	if err != nil || len(calls) != 1 || !slices.Equal(kept, []string{"apps/late.md is refused"}) {
		t.Fatal(calls, kept, err)
	}
}

// A CLI says that a write is over on its output and calls a tool over MCP: the second may get here first.
func TestAToolWaitsForTheWriteBeforeIt(t *testing.T) {
	b, d := ready(t), newDraft()
	calls, kept, err := b.files(t, d, func(c *fake.CLI) {
		id := c.Begin("Write", "/workspace/shared/a.ts", true)
		_ = c.Disk.Write("shared/a.ts", "a2")
		time.AfterFunc(100*time.Millisecond, func() { c.Finish(id, "written", false) })
		if text, failed := c.Use("workspace_test", "{}"); failed {
			t.Error(text)
		}
		c.End("done", 0)
	})
	if err != nil || len(kept) != 0 || !slices.Equal(calls, []string{"workspace_test:a2"}) {
		t.Fatal(calls, kept, err)
	}
}

func TestAToolDoesNotRunOnAnUnfinishedWrite(t *testing.T) {
	b, d := ready(t), newDraft()
	calls, kept, err := b.files(t, d, func(c *fake.CLI) {
		c.Begin("Write", "/workspace/shared/a.ts", true)
		_ = c.Disk.Write("shared/a.ts", "a2")
		if text, failed := c.Use("workspace_test", "{}"); !failed || !strings.Contains(text, `"shared/a.ts"`) {
			t.Errorf("%v %s", failed, text)
		}
		if text, failed := c.Use("workspace_test", "{}"); failed {
			t.Error("a write whose end is never told blocks every tool", text)
		}
		c.End("done", 0)
	})
	if err != nil || len(kept) != 0 || !slices.Equal(calls, []string{"workspace_test:a2"}) {
		t.Fatal(calls, kept, err)
	}
}

func TestFilesOfARunThatIsStopped(t *testing.T) {
	b, d := ready(t), newDraft()
	ctx, cancel := context.WithCancel(t.Context())
	b.rt.Set(func(r *fake.Runtime) {
		r.Script = func(c *fake.CLI) {
			_ = c.Write("shared/whole.ts", "whole")
			c.Begin("Write", "/workspace/shared/half.ts", true)
			_ = c.Disk.Write("shared/half.ts", "ha")
			_ = c.Disk.Write("shared/half.ts.tmp.1", "h")
			c.Say("stop me")
			<-c.Context().Done()
		}
	})
	var kept []string
	err := b.h.Run(ctx, fake.ID, host.Turn{Prompt: "hi", Files: d}, &draftTools{d: d}, func(e agentcli.Event) error {
		switch e := e.(type) {
		case agentcli.Text:
			cancel()
		case agentcli.NotKept:
			kept = e.Files
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if d.get("shared/whole.ts") != "whole" || d.get("shared/half.ts") != "" || d.get("shared/half.ts.tmp.1") != "" {
		t.Fatal(d.files)
	}
	if len(kept) != 1 || !strings.Contains(kept[0], "shared/half.ts") {
		t.Fatal(kept)
	}
}

func TestBrokenArchiveChangesNothing(t *testing.T) {
	b, d := ready(t), newDraft()
	calls, kept, err := b.files(t, d, func(c *fake.CLI) {
		c.Disk.Broken = true
		if text, failed := c.Use("workspace_test", "{}"); !failed || !strings.Contains(text, "could not be read") {
			t.Errorf("%v %s", failed, text)
		}
		c.End("done", 0)
	})
	if err != nil || len(calls) != 0 || len(kept) != 1 || len(d.files) != 1 {
		t.Fatal(calls, kept, d.files, err)
	}
}

func TestLastFilesAreTriedAgain(t *testing.T) {
	b, d := ready(t), newDraft()
	if _, kept, err := b.files(t, d, func(c *fake.CLI) {
		_ = c.Write("shared/b.ts", "b")
		d.mu.Lock()
		d.fail = 1
		d.mu.Unlock()
		c.End("done", 0)
	}); err != nil || len(kept) != 0 || d.get("shared/b.ts") != "b" {
		t.Fatal(kept, d.files, err)
	}
}

// The CLI refuses these itself. If one works after all, the run ends.
func TestAFileOutsideEndsTheRun(t *testing.T) {
	for name, c := range map[string]struct {
		file   string
		failed bool
		want   error
	}{
		"read the sign-in":    {"/home/fake/.credentials.json", false, host.ErrFailed},
		"up from the folder":  {"/workspace/../home/fake/x", false, host.ErrFailed},
		"a folder alike":      {"/workspace2/x", false, host.ErrFailed},
		"refused by the CLI":  {"/home/fake/.credentials.json", true, nil},
		"a file of the draft": {"/workspace/shared/a.ts", false, nil},
	} {
		t.Run(name, func(t *testing.T) {
			b, d := ready(t), newDraft()
			after := false
			_, _, err := b.files(t, d, func(cli *fake.CLI) {
				cli.Finish(cli.Begin("Read", c.file, false), "SECRET", c.failed)
				if c.want != nil {
					<-cli.Context().Done()
					return
				}
				after = true
				cli.End("done", 0)
			})
			if !errors.Is(err, c.want) || after == (c.want != nil) {
				t.Fatal(err, after)
			}
		})
	}
}

func TestRunWithoutItsFiles(t *testing.T) {
	b, d := ready(t), newDraft()
	d.down = true
	if _, _, err := b.files(t, d, func(c *fake.CLI) {
		if c.Turn.Workspace || c.Disk != nil || strings.Contains(c.Turn.System, "/workspace") {
			t.Error("it is told about files it does not have")
		}
		c.End("done", 0)
	}); err != nil {
		t.Fatal(err)
	}
}
