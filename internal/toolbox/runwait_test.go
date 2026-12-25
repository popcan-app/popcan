package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

type slowRuns struct {
	mu    sync.Mutex
	run   runs.SkillRun
	done  chan struct{}
	waits int
}

func (f *slowRuns) snapshot() runs.SkillRun {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.run
	r.Steps = append([]runs.RunStep{}, r.Steps...)
	r.Logs = append([]scripthost.Line{}, r.Logs...)
	return r
}

func (f *slowRuns) step(label string) {
	f.mu.Lock()
	f.run.Steps = append(f.run.Steps, runs.RunStep{At: time.Now().Unix(), Label: label})
	f.run.Logs = append(f.run.Logs, scripthost.Line{Level: "info", Text: "at " + label})
	f.mu.Unlock()
}

func (f *slowRuns) finish() {
	f.mu.Lock()
	f.run.Status, f.run.Result, f.run.FinishedAt = runs.StatusDone, json.RawMessage(`{"receipts":3}`), time.Now().Unix()
	f.mu.Unlock()
	close(f.done)
}

func (f *slowRuns) Submit(_ context.Context, req runs.Request) (runs.SkillRun, error) {
	f.mu.Lock()
	f.run.Ref, f.run.Profile, f.run.Display = req.Ref, req.Profile, req.Display
	f.run.CallerKind, f.run.CallerID = req.Caller.Kind, req.Caller.ID
	if req.Work != nil {
		f.run.Work = req.Work.ID
	}
	f.mu.Unlock()
	f.step("card")
	return f.snapshot(), nil
}

func (f *slowRuns) Wait(ctx context.Context, _ string, max time.Duration) (runs.SkillRun, error) {
	f.mu.Lock()
	f.waits++
	f.mu.Unlock()
	t := time.NewTimer(max)
	defer t.Stop()
	select {
	case <-f.done:
	case <-t.C:
	case <-ctx.Done():
	}
	return f.snapshot(), nil
}

func (f *slowRuns) Get(context.Context, string) (runs.SkillRun, error) {
	return f.snapshot(), nil
}

func (f *slowRuns) Cancel(context.Context, string) (runs.SkillRun, error) {
	f.mu.Lock()
	f.run.Status, f.run.Error, f.run.FinishedAt = runs.StatusCancelled, "cancelled", time.Now().Unix()
	f.mu.Unlock()
	return f.snapshot(), nil
}

func (f *slowRuns) List(context.Context, string, string, int) ([]runs.SkillRun, error) {
	return []runs.SkillRun{f.snapshot()}, nil
}

func (f *slowRuns) ListCaller(context.Context, string, string, int) ([]runs.SkillRun, error) {
	return []runs.SkillRun{f.snapshot()}, nil
}

func waitSetup(t *testing.T, screenText bool) (*toolbox.Box, *slowRuns) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := func() time.Time { return time.Unix(1000, 0) }
	sk := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{}, clock)
	rs := &slowRuns{done: make(chan struct{}), run: runs.SkillRun{ID: "run_1", Status: runs.StatusRunning, StartedAt: time.Now().Unix() - 30}}
	dev := fake.New()
	dev.SetTree(agenttools.UINode{Class: "android.widget.FrameLayout", Children: []agenttools.UINode{{Class: "android.widget.TextView", Text: "October receipts", Resource: "lt.iki.app:id/title"}}})
	box, err := toolbox.Default(toolbox.Deps{
		Skills: sk, Runs: rs, Devices: dev, Wait: 20 * time.Millisecond,
		ScreenText: func(context.Context) bool { return screenText },
	})
	if err != nil {
		t.Fatal(err)
	}
	return box, rs
}

func callIn(t *testing.T, ctx context.Context, box *toolbox.Box, c toolbox.Caller, tool, args string) map[string]any {
	t.Helper()
	res, err := box.Call(ctx, c, tool, json.RawMessage(args))
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Text), &out); err != nil {
		t.Fatalf("%s: %s", tool, res.Text)
	}
	return out
}

func TestRunsWaitReplacesPolling(t *testing.T) {
	t.Parallel()
	box, rs := waitSetup(t, true)
	ctx := work.With(t.Context(), &work.Work{ID: "wk_chat"})
	dry := callIn(t, ctx, box, author, "skills_dryrun", `{"slug":"iki","function":"sync"}`)
	if dry["status"] != "running" || !strings.Contains(dry["next"].(string), "runs_wait") || dry["seq"] == nil {
		t.Fatal("a dry run that outlives the wait answers no progress", dry)
	}
	if steps := dry["steps"].([]any); len(steps) != 1 || steps[0].(map[string]any)["label"] != "card" {
		t.Fatal(dry["steps"])
	}
	if screen, _ := dry["screen"].([]any); len(screen) == 0 || !strings.Contains(screen[0].(string), "October receipts") {
		t.Fatal("the dry run answers no screen in its own work", dry["screen"])
	}
	seq := int(dry["seq"].(float64))

	rs.step("history")
	go func() {
		time.Sleep(50 * time.Millisecond)
		rs.finish()
	}()
	start := time.Now()
	got := callIn(t, ctx, box, author, "runs_wait", `{"run":"run_1","timeoutMs":60000,"since":`+strconv.Itoa(seq)+`}`)
	if time.Since(start) > 5*time.Second {
		t.Fatal("runs_wait did not return when the run ended")
	}
	if got["status"] != "done" || got["result"].(map[string]any)["receipts"] != 3.0 || got["next"] != nil || got["screen"] != nil {
		t.Fatal(got)
	}
	if steps := got["steps"].([]any); len(steps) != 1 || steps[0].(map[string]any)["label"] != "history" {
		t.Fatal("runs_wait repeats what the caller saw", got["steps"])
	}
	if logs := got["logs"].([]any); len(logs) != 1 {
		t.Fatal(got["logs"])
	}
	if got["ranSeconds"].(float64) < 30 {
		t.Fatal(got["ranSeconds"])
	}
	again := callIn(t, ctx, box, author, "runs_wait", `{"run":"run_1","since":`+strconv.Itoa(int(got["seq"].(float64)))+`}`)
	if again["steps"] != nil || again["logs"] != nil {
		t.Fatal(again)
	}
}

func TestDryrunCountsOmittedProgress(t *testing.T) {
	t.Parallel()
	box, rs := waitSetup(t, false)
	for i := range 40 {
		rs.step("s" + strconv.Itoa(i))
	}
	dry := callIn(t, work.With(t.Context(), &work.Work{ID: "wk_chat"}), box, author, "skills_dryrun", `{"slug":"iki","function":"sync"}`)
	if dry["status"] != "running" || dry["omitted"] == nil || dry["omitted"].(float64) == 0 {
		t.Fatal("a dry run hides that it dropped older steps and logs", dry["omitted"])
	}
	if dry["checkpoints"] == nil {
		t.Fatal(dry)
	}
}

func TestRunsWaitTimesOutWithProgress(t *testing.T) {
	t.Parallel()
	box, _ := waitSetup(t, false)
	ctx := work.With(t.Context(), &work.Work{ID: "wk_chat"})
	callIn(t, ctx, box, author, "skills_dryrun", `{"slug":"iki","function":"sync"}`)
	got := callIn(t, ctx, box, author, "runs_wait", `{"run":"run_1","timeoutMs":30}`)
	if got["status"] != "running" || got["next"] == nil || len(got["steps"].([]any)) != 1 {
		t.Fatal(got)
	}
	if got["screen"] != nil {
		t.Fatal("runs_wait read screen text the owner hides from agents", got["screen"])
	}
	other := toolbox.Caller{Kind: "token", ID: "x", Can: scopes("skills.run")}
	if _, err := box.Call(t.Context(), other, "runs_wait", json.RawMessage(`{"run":"run_1","timeoutMs":10}`)); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal("another caller waited on the run", err)
	}
	elsewhere := callIn(t, work.With(t.Context(), &work.Work{ID: "wk_other"}), box, author, "runs_wait", `{"run":"run_1","timeoutMs":10}`)
	if elsewhere["screen"] != nil {
		t.Fatal("runs_wait read a display outside the caller's work")
	}
	if _, err := box.Call(t.Context(), author, "runs_wait", json.RawMessage(`{"run":"run_1","timeoutMs":600000}`)); !errors.Is(err, toolbox.ErrArgs) {
		t.Fatal("runs_wait waits longer than a tool call may last", err)
	}
}

func TestAskOwnerIsNoSleep(t *testing.T) {
	t.Parallel()
	box, err := toolbox.Default(toolbox.Deps{Owner: &fakeAsker{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range []string{`{"waitMs":0}`, `{"question":"  ","waitMs":0}`, `{"id":"noop","waitMs":0}`} {
		_, err := box.Call(t.Context(), author, "ask_owner", json.RawMessage(args))
		if err == nil || !strings.Contains(toolbox.Message(err), "runs_wait") {
			t.Fatalf("%s: %v", args, err)
		}
	}
}
