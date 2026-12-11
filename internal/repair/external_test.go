package repair_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli"
	clifake "github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/agentcli/gateway"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
)

func externalBench(t *testing.T) (*bench, *clifake.Runtime) {
	t.Helper()
	rt := &clifake.Runtime{SignedIn: true}
	h := host.New(host.Options{Registry: agentcli.Registry{clifake.New()}, Runtime: rt, Gateway: gateway.New(gateway.Options{Port: -1})})
	t.Cleanup(func() { _ = h.Close() })
	b := newBenchOn(t, "", h)
	for end := time.Now().Add(10 * time.Second); h.Ready(t.Context(), clifake.ID) != nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not ready")
		}
	}
	return b, rt
}

func (b *bench) task(caller string) {
	b.t.Helper()
	r, err := b.runs.Submit(b.t.Context(), runs.Request{Ref: "promo#claim", Caller: skills.Caller{Kind: "task", ID: caller}, CallerLabel: "T", TaskID: "task_1", Device: "pixel-1"})
	if err != nil {
		b.t.Fatal(err)
	}
	if r, err = b.runs.Wait(b.t.Context(), r.ID, 10*time.Second); err != nil || r.Status != runs.StatusFailed {
		b.t.Fatal(r, err)
	}
}

func TestExternalAgentRepairsTheOwnersTask(t *testing.T) {
	b, rt := externalBench(t)
	var tools []string
	rt.Set(func(r *clifake.Runtime) {
		r.Script = func(c *clifake.CLI) {
			tools = c.Tools()
			id := runID.FindStringSubmatch(c.Turn.Prompt)[1]
			files, _ := json.Marshal([]map[string]string{{"path": "index.ts", "content": strings.Replace(strings.Replace(promo, "REPAIR", "", 1), "Promoz", "Promos", 1)}})
			for _, call := range [][2]string{
				{"runs_get", `{"run":"` + id + `","part":"bundle"}`},
				{"skills_save", `{"slug":"promo","files":` + string(files) + `,"message":"The tab is called Promos now"}`},
				{"skills_apply", `{"slug":"promo","note":"Checkpoint promos looked for an old label"}`},
			} {
				if text, failed := c.Use(call[0], call[1]); failed {
					t.Errorf("%s: %s", call[0], text)
				}
			}
			c.End("done", 0)
		}
	})
	b.task("task_1")
	select {
	case rep := <-b.done:
		if rep.Status != repair.StatusFixed || rep.Resumed == "" {
			t.Fatalf("%+v", rep)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no repair")
	}
	if !slices.Contains(tools, "skills_get") {
		t.Fatalf("a repair has the skill tools from the start: %v", tools)
	}
}

func TestExternalAgentLeavesATokensTask(t *testing.T) {
	b, rt := externalBench(t)
	b.task("tok_1")
	select {
	case rep := <-b.done:
		t.Fatalf("%+v", rep)
	case <-time.After(300 * time.Millisecond):
	}
	rt.Set(func(r *clifake.Runtime) {
		for _, c := range r.Runs {
			if c.Role == agentcli.RoleRun {
				t.Error("it ran")
			}
		}
	})
}

func TestSkillToolsAppearOnceTheChatWorksOnASkill(t *testing.T) {
	b, rt := externalBench(t)
	var before, after []string
	rt.Set(func(r *clifake.Runtime) {
		r.Script = func(c *clifake.CLI) {
			before = c.Tools()
			c.Use("skills_check", `{"slug":"promo"}`)
			after = c.Tools()
			c.End("done", 0)
		}
	})
	ctx := agent.AsOwner(t.Context())
	c, err := b.agent.Create(ctx, "x", "chat", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.agent.Send(ctx, c.ID, "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.agent.Wait(ctx, c.ID, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(before, "skills_get") || !slices.Contains(after, "skills_get") {
		t.Fatal(before, after)
	}
}
