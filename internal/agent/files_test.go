package agent_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/workspace"
)

// desks keeps a map of files per chat and refuses CLAUDE.md.
type desks struct {
	mu   sync.Mutex
	all  map[string]map[string]string
	gone []string
}

type deskOf struct {
	d    *desks
	chat string
}

func (d *desks) Checkout(c toolbox.Caller, _ string) host.Files { return deskOf{d, c.Draft} }

func (d *desks) Discard(_ context.Context, c toolbox.Caller) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gone = append(d.gone, c.Draft)
	delete(d.all, c.Draft)
}

func (f deskOf) files() []workspace.File {
	out := []workspace.File{{Path: "AGENTS.md", Text: "guide", ReadOnly: true}}
	for p, text := range f.d.all[f.chat] {
		out = append(out, workspace.File{Path: p, Text: text})
	}
	return out
}

func (f deskOf) Open(context.Context) ([]workspace.File, error) {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	return f.files(), nil
}

func (f deskOf) Take(_ context.Context, got workspace.Listing, _ func(string) bool) (workspace.Changes, error) {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	var ch workspace.Changes
	if f.d.all[f.chat] == nil {
		f.d.all[f.chat] = map[string]string{}
	}
	for p, text := range got.Files {
		switch {
		case strings.HasSuffix(p, "CLAUDE.md"):
			ch.Refused, ch.Remove = append(ch.Refused, p+" is not a file of the workspace"), append(ch.Remove, p)
		case p != "AGENTS.md":
			f.d.all[f.chat][p] = text
		}
	}
	return ch, nil
}

func (deskOf) Pushed() {}

func withFiles(t *testing.T, scopes ...string) (extEnv, *desks) {
	t.Helper()
	d := &desks{all: map[string]map[string]string{}}
	x := externalWith(t, func(deps *agent.Deps) { deps.Workspace = d })
	x.change(func(s *agent.Settings) { s.Scopes = scopes })
	return x, d
}

func TestEveryChatHasItsOwnFiles(t *testing.T) {
	x, d := withFiles(t, "skills.read", "skills.draft")
	var seen [][]string
	x.script(func(c *fake.CLI) {
		seen = append(seen, c.Disk.Files())
		_ = c.Write("shared/"+c.Turn.Prompt[:1]+".ts", "x")
		c.End("done", 0)
	})
	a, b := x.chat(t).ID, x.chat(t).ID
	v := x.send(t, a, "a")
	x.send(t, b, "b")
	x.send(t, a, "c")
	want := [][]string{{"AGENTS.md"}, {"AGENTS.md"}, {"AGENTS.md", "shared/a.ts"}}
	if !slices.EqualFunc(seen, want, slices.Equal[[]string]) {
		t.Fatal(seen)
	}
	if it := v.Items[1]; it.Tool == nil || it.Tool.Name != "Write" || it.Tool.Status != "ok" {
		t.Fatalf("the chat does not show the edit: %+v", it)
	}
	if err := x.svc.Delete(t.Context(), a); err != nil || !slices.Equal(d.gone, []string{a}) || len(d.all) != 1 {
		t.Fatal(d.gone, err)
	}
	if err := x.svc.Delete(t.Context(), a); !errors.Is(err, agent.ErrNotFound) || len(d.gone) != 1 {
		t.Fatal(err, d.gone)
	}
}

func TestRefusedFilesReachTheNextTurn(t *testing.T) {
	x, _ := withFiles(t, "skills.read", "skills.draft")
	var prompts []string
	x.script(func(c *fake.CLI) {
		prompts = append(prompts, asked(c.Turn.Prompt))
		c.Session("s1")
		c.Usage(1, 1)
		_ = c.Write("shared/CLAUDE.md", "x")
		c.Say("Saved.")
		c.End("done", 0)
	})
	id := x.chat(t).ID
	v := x.send(t, id, "one")
	if last := v.Items[len(v.Items)-1]; !strings.Contains(last.Text, "shared/CLAUDE.md is not a file of the workspace") {
		t.Fatalf("the owner is not told: %+v", last)
	}
	x.send(t, id, "two")
	if !strings.Contains(prompts[1], "shared/CLAUDE.md is not a file") || strings.Contains(prompts[1], "Saved.") || !strings.HasSuffix(prompts[1], "two") {
		t.Fatalf("%q", prompts[1])
	}
}

// Files are a way to write a draft, so an agent the owner does not let draft gets none.
func TestFilesNeedTheScopesOfADraft(t *testing.T) {
	for _, scopes := range [][]string{{"devices.read"}, {"skills.read"}, {"skills.draft"}} {
		x, _ := withFiles(t, scopes...)
		x.script(func(c *fake.CLI) {
			if c.Disk != nil || c.Turn.Workspace {
				t.Errorf("%v gave it files", scopes)
			}
			c.End("done", 0)
		})
		x.send(t, x.chat(t).ID, "go")
	}
}

func TestTheOwnersAgentHasAShell(t *testing.T) {
	x, d := withFiles(t, "skills.read", "skills.draft")
	x.rt.Set(func(r *fake.Runtime) {
		r.Shell = func(_ context.Context, _ agentcli.Exec, d *fake.Disk, out io.Writer) (int, error) {
			_, _ = io.WriteString(out, "ran")
			return 0, d.Write("shared/a.ts", "x")
		}
	})
	x.script(func(c *fake.CLI) {
		if !slices.Contains(c.Tools(), host.ShellTool) {
			t.Error(c.Tools())
		}
		if text, failed := c.Use(host.ShellTool, `{"command":"true"}`); failed || !strings.Contains(text, "ran") {
			t.Error(text)
		}
		for range 50 {
			c.Usage(300, 0)
		}
		if text, failed := c.Use(host.ShellTool, `{"command":"true"}`); !failed || text != errtext.Of(agent.ErrBudget) && text != "the run has ended" {
			t.Error("a command runs past the budget: ", text)
		}
		c.End("done", 0)
	})
	id := x.chat(t).ID
	x.send(t, id, "go")
	if d.all[id]["shared/a.ts"] != "x" {
		t.Fatal(d.all)
	}
}

func TestWorkInTheShellHasTheStepsOfSkillWork(t *testing.T) {
	x, _ := withFiles(t, "skills.read", "skills.draft")
	x.rt.Set(func(r *fake.Runtime) {
		r.Shell = func(_ context.Context, _ agentcli.Exec, _ *fake.Disk, out io.Writer) (int, error) {
			_, _ = io.WriteString(out, "ran")
			return 0, nil
		}
	})
	x.script(func(c *fake.CLI) {
		c.Use(host.ShellTool, `{"command":"true"}`)
		for i := range agent.MaxSteps + 8 {
			id := fmt.Sprintf("t%d", i)
			c.Raw(`{"type":"use","id":"` + id + `","name":"think","input":{}}` + "\n")
			c.Usage(0, 0)
			c.Raw(`{"type":"result","id":"` + id + `","text":"x"}` + "\n")
		}
		if text, _ := c.Use(host.ShellTool, `{"command":"true"}`); !strings.Contains(text, "ran") {
			t.Error(text)
		}
		c.End("done", 0)
	})
	if v := x.send(t, x.chat(t).ID, "go"); v.Chat.Error != "" {
		t.Fatal(v.Chat.Error)
	}
}

func TestNoShellWithoutTheScopesOfADraft(t *testing.T) {
	for _, scopes := range [][]string{{"devices.read"}, {"skills.read"}, {"skills.draft"}} {
		x, _ := withFiles(t, scopes...)
		x.script(func(c *fake.CLI) {
			if slices.Contains(c.Tools(), host.ShellTool) {
				t.Errorf("%v gave it a shell", scopes)
			}
			c.End("done", 0)
		})
		x.send(t, x.chat(t).ID, "go")
	}
}
