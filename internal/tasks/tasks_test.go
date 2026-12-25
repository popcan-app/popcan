package tasks_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/workspace"
)

type fakeRuns struct {
	mu      sync.Mutex
	got     []runs.Request
	running []runs.SkillRun
	full    bool
}

func (f *fakeRuns) Submit(_ context.Context, r runs.Request) (runs.SkillRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.full {
		return runs.SkillRun{}, runs.ErrQueueFull
	}
	f.got = append(f.got, r)
	return runs.SkillRun{ID: "run_" + r.TaskID}, nil
}

func (f *fakeRuns) Active() ([]runs.SkillRun, []runs.SkillRun) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running, nil
}

type fakeAgent struct {
	n     int
	owner bool
}

func (a *fakeAgent) RunTask(_ context.Context, _ tasks.Task, owner bool) (string, error) {
	a.n++
	a.owner = owner
	return "chat_1", nil
}

var owner = auth.Principal{Kind: "owner"}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func setup(t *testing.T) (*tasks.Service, *fakeRuns, *clock) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	fr := &fakeRuns{}
	c := &clock{t: time.Date(2026, 12, 4, 13, 20, 0, 0, time.UTC)}
	return tasks.New(st.Q, fr, tasks.Access{}, c.now, time.UTC), fr, c
}

func TestValidate(t *testing.T) {
	svc, _, _ := setup(t)
	cases := []struct {
		name string
		in   tasks.Input
		ok   bool
	}{
		{"script cron", tasks.Input{Name: "Promos", Kind: "script", Ref: "greenleaf#activate", Cron: "0 8 * * *"}, true},
		{"agent event", tasks.Input{Name: "Digest", Kind: "agent", Prompt: "Summarise", Event: "apk-installed"}, true},
		{"both triggers", tasks.Input{Name: "x", Kind: "script", Ref: "a#b", Cron: "0 8 * * *", Event: "apk-installed"}, false},
		{"no trigger", tasks.Input{Name: "x", Kind: "script", Ref: "a#b"}, false},
		{"bad cron", tasks.Input{Name: "x", Kind: "script", Ref: "a#b", Cron: "61 * * * *"}, false},
		{"unknown event", tasks.Input{Name: "x", Kind: "script", Ref: "a#b", Event: "rm -rf"}, false},
		{"bad ref", tasks.Input{Name: "x", Kind: "script", Ref: "../etc", Cron: "@daily"}, false},
		{"empty prompt", tasks.Input{Name: "x", Kind: "agent", Prompt: "\x00\x01 ", Cron: "@daily"}, false},
		{"bad kind", tasks.Input{Name: "x", Kind: "shell", Ref: "a#b", Cron: "@daily"}, false},
		{"bad params", tasks.Input{Name: "x", Kind: "script", Ref: "a#b", Cron: "@daily", Params: json.RawMessage("{")}, false},
		{"bad profile", tasks.Input{Name: "x", Kind: "script", Ref: "a#b", Cron: "@daily", Profile: 1000}, false},
		{"control name", tasks.Input{Name: "\x1b\x07", Kind: "script", Ref: "a#b", Cron: "@daily"}, false},
	}
	for _, c := range cases {
		_, err := svc.Validate(c.in)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestScheduler(t *testing.T) {
	svc, fr, c := setup(t)
	ctx := t.Context()
	task, err := svc.Create(ctx, owner, tasks.Input{Name: "Promos", Kind: "script", Enabled: true, Ref: "greenleaf#activate", Cron: "0 14 * * *", Profile: 10})
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 4, 14, 0, 0, 0, time.UTC).Unix(); task.NextAt != want {
		t.Fatal(task.NextAt, want)
	}
	if n := svc.Tick(ctx); n != 0 {
		t.Fatal("ran early")
	}
	c.t = c.t.Add(3 * time.Hour)
	if n := svc.Tick(ctx); n != 1 {
		t.Fatal("did not run", n)
	}
	if n := svc.Tick(ctx); n != 0 {
		t.Fatal("ran twice", n)
	}
	got, _ := svc.Get(ctx, task.ID)
	if got.LastStatus != tasks.StatusStarted || got.LastRunID != "run_"+task.ID || got.NextAt != time.Date(2026, 12, 5, 14, 0, 0, 0, time.UTC).Unix() {
		t.Fatalf("%+v", got)
	}
	req := fr.got[0]
	if req.Caller.Kind != "task" || req.Caller.ID != task.ID || req.TaskID != task.ID || req.Profile != 10 {
		t.Fatalf("%+v", req)
	}
	svc.Report(ctx, task.ID, "run_other", runs.StatusDone)
	if got, _ := svc.Get(ctx, task.ID); got.LastStatus != tasks.StatusStarted {
		t.Fatal("report for another run applied")
	}
	svc.Report(ctx, task.ID, got.LastRunID, runs.StatusFailed)
	if got, _ := svc.Get(ctx, task.ID); got.LastStatus != runs.StatusFailed {
		t.Fatal(got.LastStatus)
	}
	svc.Repairing(ctx, task.ID, got.LastRunID)
	c.t = c.t.Add(24 * time.Hour)
	if n := svc.Tick(ctx); n != 1 || len(fr.got) != 1 {
		t.Fatal("a task awaiting repair launched", n, len(fr.got))
	}
	if got, _ := svc.Get(ctx, task.ID); got.LastStatus != tasks.StatusRepairing {
		t.Fatal(got.LastStatus)
	}
	svc.Repaired(ctx, task.ID, got.LastRunID, "run_resumed", runs.StatusDone)
	if got, _ := svc.Get(ctx, task.ID); got.LastStatus != runs.StatusDone || got.LastRunID != "run_resumed" {
		t.Fatalf("%+v", got)
	}

	off, _ := svc.SetEnabled(ctx, owner, task.ID, false)
	if off.Enabled || off.NextAt != 0 {
		t.Fatalf("%+v", off)
	}
	c.t = c.t.Add(48 * time.Hour)
	if n := svc.Tick(ctx); n != 0 {
		t.Fatal("disabled task ran")
	}
	on, _ := svc.SetEnabled(ctx, owner, task.ID, true)
	if on.NextAt <= c.t.Unix() {
		t.Fatal("missed runs replayed", on.NextAt)
	}
}

func TestOverlapQueueAndEvents(t *testing.T) {
	svc, fr, _ := setup(t)
	ctx := t.Context()
	task, _ := svc.Create(ctx, owner, tasks.Input{Name: "Smoke", Kind: "script", Enabled: true, Ref: "shop#smoke", Event: "apk-installed"})
	if n := svc.Fire(ctx, "apk-installed"); n != 1 {
		t.Fatal(n)
	}
	if n := svc.Fire(ctx, "not-an-event"); n != 0 {
		t.Fatal(n)
	}
	fr.running = []runs.SkillRun{{ID: "run_x", TaskID: task.ID}}
	svc.Fire(ctx, "apk-installed")
	if len(fr.got) != 1 {
		t.Fatal("overlapping run submitted")
	}
	if got, _ := svc.Get(ctx, task.ID); got.LastStatus != tasks.StatusSkipped {
		t.Fatal(got.LastStatus)
	}
	fr.running, fr.full = nil, true
	if _, err := svc.RunNow(ctx, owner, task.ID); !errors.Is(err, runs.ErrQueueFull) {
		t.Fatal(err)
	}
}

func TestAgentTasks(t *testing.T) {
	svc, _, _ := setup(t)
	ctx := t.Context()
	task, _ := svc.Create(ctx, owner, tasks.Input{Name: "Digest", Kind: "agent", Enabled: true, Prompt: "Summarise notes", Cron: "0 9 * * mon"})
	if _, err := svc.RunNow(ctx, owner, task.ID); !errors.Is(err, tasks.ErrUnavailable) {
		t.Fatal(err)
	}
	a := &fakeAgent{}
	svc.SetAgent(a)
	got, err := svc.RunNow(ctx, owner, task.ID)
	if err != nil || a.n != 1 || got.LastRunID != "chat_1" {
		t.Fatal(err, a.n, got)
	}
	st := shell.Status{}
	svc.Contribute(api.WithPrincipal(ctx, auth.Principal{Kind: "owner"}), &st)
	if len(st.Activity.Scheduled) != 1 || st.Activity.Scheduled[0].Time != "Mon 09:00" {
		t.Fatalf("%+v", st.Activity.Scheduled)
	}
}

func TestLimit(t *testing.T) {
	svc, _, _ := setup(t)
	ctx := t.Context()
	for i := range tasks.MaxTasks {
		if _, err := svc.Create(ctx, owner, tasks.Input{Name: "t", Kind: "script", Ref: "a#b", Cron: "@daily"}); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := svc.Create(ctx, owner, tasks.Input{Name: "t", Kind: "script", Ref: "a#b", Cron: "@daily"}); !errors.Is(err, tasks.ErrTooMany) {
		t.Fatal(err)
	}
}

func TestUnapprovedFunctionNeverRunsOnSchedule(t *testing.T) {
	e := apitest.New(t)
	c := &clock{t: time.Date(2026, 12, 4, 13, 20, 0, 0, time.UTC)}
	sk := skills.New(skills.MemoryRepo(c.now), e.Store.Q, runnertest.New(t), skills.Deps{}, c.now)
	rs := runs.New(e.Store.Q, sk, c.now, runs.Config{})
	rs.Start(t.Context())
	t.Cleanup(func() { _ = rs.Close() })
	svc := tasks.New(e.Store.Q, rs, tasks.Access{Skills: sk, Tokens: e.Auth}, c.now, time.UTC)
	rs.OnFinish(func(r runs.SkillRun) { svc.Report(context.WithoutCancel(t.Context()), r.TaskID, r.ID, r.Status) })
	tasks.Register(e.API, svc, nil)
	e.Start()
	e.Owner()
	src := `import { fn, s } from "popcan"
export const add = fn({ why: "add", params: s.object({}) }, () => 1)`
	if _, err := sk.Save(t.Context(), "demo", scripthost.Files{"index.ts": src}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	code, body := e.Do(http.MethodPost, "/api/v1/tasks", `{"name":"Add","kind":"script","enabled":true,"ref":"demo#add","cron":"*/5 * * * *"}`)
	if code != 200 {
		t.Fatal(code, body)
	}
	var task tasks.Task
	_ = json.Unmarshal([]byte(body), &task)
	code, body = e.Do(http.MethodPost, "/api/v1/tasks/"+task.ID+"/run", "")
	if code != 200 {
		t.Fatal(code, body)
	}
	var got tasks.Task
	_ = json.Unmarshal([]byte(body), &got)
	r, err := rs.Wait(t.Context(), got.LastRunID, 5*time.Second)
	if err != nil || r.Status != runs.StatusFailed {
		t.Fatalf("unapproved function ran from a task: %v %+v", err, r)
	}
	if code, body := e.Do(http.MethodGet, "/api/v1/tasks-cron?expr=0+8+*+*+*", ""); code != 200 || !strings.Contains(body, `"0 8 * * *"`) {
		t.Fatal(code, body)
	}
	if code, _ := e.Do(http.MethodGet, "/api/v1/tasks-cron?expr=nope", ""); code != 422 {
		t.Fatal(code)
	}
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "reader", []string{"tasks.read"})
	e.Token = tok
	if code, _ := e.Do(http.MethodDelete, "/api/v1/tasks/"+task.ID, ""); code != 403 {
		t.Fatal("reader deleted a task", code)
	}
}

func TestATaskWaitsForTheOwner(t *testing.T) {
	svc, fr, c := setup(t)
	ctx := t.Context()
	task, err := svc.Create(ctx, owner, tasks.Input{Name: "Pay", Kind: tasks.KindScript, Enabled: true, Cron: "* * * * *", Ref: "demo#pay"})
	if err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Minute)
	svc.Tick(ctx)
	id := "run_" + task.ID
	svc.Report(ctx, task.ID, id, runs.StatusWaiting)
	last := func() tasks.Task {
		x, err := svc.Get(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	if x := last(); len(fr.got) != 1 || x.LastStatus != tasks.StatusWaiting || x.LastRunID != id {
		t.Fatalf("%d %+v", len(fr.got), x)
	}
	c.t = c.t.Add(time.Minute)
	svc.Tick(ctx)
	if len(fr.got) != 1 {
		t.Fatal("a second run started while the first waits")
	}
	c.t = c.t.Add(26 * time.Hour)
	svc.Tick(ctx)
	if len(fr.got) != 2 {
		t.Fatal("a wait nobody ended stopped the schedule for good")
	}
	svc.Report(ctx, task.ID, id, runs.StatusWaiting)
	svc.Continued(ctx, task.ID, "run_other", "run_next")
	if last().LastRunID != id {
		t.Fatal("another run moved the task")
	}
	svc.Continued(ctx, task.ID, id, "run_next")
	if x := last(); x.LastStatus != tasks.StatusStarted || x.LastRunID != "run_next" {
		t.Fatalf("%+v", x)
	}
	if got, err := svc.CallerOf(ctx, task.ID, task.ID); err != nil || got.Kind != "task" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := svc.CallerOf(ctx, "task_gone", ""); err == nil {
		t.Fatal("a removed task still runs")
	}
}

type anySkill struct{}

func (anySkill) Authorize(context.Context, skills.Caller, string, string) (skills.Grant, error) {
	return skills.Grant{}, nil
}
func (anySkill) Ready(context.Context, skills.Caller, string) error { return nil }
func (anySkill) EditedBy(string) (workspace.Lease, bool)            { return workspace.Lease{}, false }

type anyToken struct{}

func (anyToken) TokenPrincipal(_ context.Context, id string) (auth.Principal, error) {
	return auth.Principal{Kind: "token", TokenID: id, Scopes: []string{"*"}}, nil
}

type limitsFake map[string]sendlimits.SendLimitSet

func (f limitsFake) Task(_ context.Context, id string) (sendlimits.SendLimitSet, error) {
	return f[id], nil
}

func (f limitsFake) Tasks(context.Context) (map[string]sendlimits.SendLimitSet, error) { return f, nil }

func (f limitsFake) SetTask(_ context.Context, id string, l sendlimits.SendLimitSet) error {
	f[id] = l
	return nil
}
func (f limitsFake) TaskGone(_ context.Context, id string) error { delete(f, id); return nil }

type limitsHook struct {
	limitsFake
	set func() error
}

func (f limitsHook) SetTask(ctx context.Context, id string, l sendlimits.SendLimitSet) error {
	if err := f.set(); err != nil {
		return err
	}
	return f.limitsFake.SetTask(ctx, id, l)
}

func TestATaskAndItsLimitsAreMadeTogether(t *testing.T) {
	three := 3
	in := tasks.Input{Name: "a", Kind: tasks.KindScript, Cron: "0 8 * * *", Ref: "x#y", Limits: &sendlimits.SendLimitSet{SMS: sendlimits.SendLimits{Day: &three}}}
	for name, broken := range map[string]func(st *store.Store) error{
		"limits": func(*store.Store) error { return sendlimits.ErrStorage },
		"task":   func(st *store.Store) error { _, err := st.DB.Exec("ALTER TABLE tasks RENAME TO gone"); return err },
	} {
		st, err := store.Open(t.Context(), ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		s := tasks.New(st.Q, &fakeRuns{}, tasks.Access{}, time.Now, time.UTC)
		first := true
		f := limitsHook{limitsFake{}, func() error {
			if !first {
				return nil
			}
			first = false
			return broken(st)
		}}
		s.SetLimits(f)
		if _, err := s.Create(t.Context(), owner, in); !errors.Is(err, tasks.ErrStorage) {
			t.Fatal(name, err)
		}
		_, _ = st.DB.Exec("ALTER TABLE gone RENAME TO tasks")
		if l, err := s.List(t.Context()); err != nil || len(l) != 0 {
			t.Fatal(name, "a task was made without its limits", l, err)
		}
		for _, l := range f.limitsFake {
			if !l.Empty() {
				t.Fatal("limits of a task that was not made", l)
			}
		}
	}
}

func TestSendingLimitsAreTheOwners(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := tasks.New(st.Q, &fakeRuns{}, tasks.Access{Skills: anySkill{}, Tokens: anyToken{}, Agent: func(context.Context) []string { return []string{"*"} }}, time.Now, time.UTC)
	f := limitsFake{}
	s.SetLimits(f)
	ctx := t.Context()
	set := func(n int) *sendlimits.SendLimitSet {
		return &sendlimits.SendLimitSet{SMS: sendlimits.SendLimits{Day: &n}}
	}
	in := tasks.Input{Name: "a", Kind: tasks.KindScript, Enabled: true, Cron: "0 8 * * *", Ref: "x#y"}
	token := auth.Principal{Kind: "token", TokenID: "tok_1", Scopes: []string{"*"}}

	with := in
	with.Limits = set(3)
	if _, err := s.Create(ctx, token, with); !errors.Is(err, tasks.ErrLimits) {
		t.Fatal(err)
	}
	if _, err := s.AgentCreate(ctx, tasks.Maker{Key: "mcp:tok_1", Label: "Agent"}, with); !errors.Is(err, tasks.ErrLimits) {
		t.Fatal(err)
	}
	if l, err := s.List(ctx); err != nil || len(l) != 0 || len(f) != 0 {
		t.Fatal("a refused request left something behind", l, f, err)
	}
	a, err := s.Create(ctx, owner, with)
	if err != nil || a.Limits == nil || *a.Limits.SMS.Day != 3 {
		t.Fatalf("%+v %v", a, err)
	}
	for _, l := range []*sendlimits.SendLimitSet{set(9), set(1), {}} {
		with.Limits = l
		if _, err := s.Update(ctx, token, a.ID, with); !errors.Is(err, tasks.ErrLimits) {
			t.Error(l, err)
		}
	}
	for _, l := range []*sendlimits.SendLimitSet{nil, set(3)} {
		with.Limits = l
		if b, err := s.Update(ctx, token, a.ID, with); err != nil || b.Limits == nil || *b.Limits.SMS.Day != 3 {
			t.Error("an edit by a token lost the limits", b, err)
		}
	}
	for _, l := range []*sendlimits.SendLimitSet{set(4), {}} {
		with.Limits = l
		if _, err := s.Update(ctx, owner, a.ID, with); !errors.Is(err, tasks.ErrRecent) {
			t.Error(l, err)
		}
	}
	with.Limits = set(-1)
	if _, err := s.Update(tasks.WithRecent(ctx), owner, a.ID, with); !errors.Is(err, tasks.ErrInvalid) {
		t.Error(err)
	}
	with.Limits = set(2)
	if b, err := s.Update(ctx, owner, a.ID, with); err != nil || *b.Limits.SMS.Day != 2 {
		t.Error("lowering needs no fresh sign-in", b, err)
	}
	with.Limits = set(4)
	if b, err := s.Update(tasks.WithRecent(ctx), owner, a.ID, with); err != nil || *b.Limits.SMS.Day != 4 {
		t.Error(b, err)
	}
	if l, err := s.List(ctx); err != nil || len(l) != 1 || l[0].Limits == nil || *l[0].Limits.SMS.Day != 4 {
		t.Error(l, err)
	}
	if err := s.Delete(ctx, a.ID); err != nil || len(f) != 0 {
		t.Error(err, f)
	}
}

func TestHeldTasksWaitForTheEnd(t *testing.T) {
	svc, fr, c := setup(t)
	ctx := t.Context()
	held := true
	svc.SetHeld(func() bool { return held })
	task, err := svc.Create(ctx, owner, tasks.Input{Name: "Promos", Kind: "script", Enabled: true, Ref: "greenleaf#activate", Cron: "0 14 * * *"})
	if err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Hour)
	if n := svc.Tick(ctx); n != 0 || len(fr.got) != 0 {
		t.Fatal("a task started while service time held the phone")
	}
	c.t = c.t.Add(30 * time.Minute)
	held = false
	if n := svc.Tick(ctx); n != 1 {
		t.Fatal("the task that waited did not start", n)
	}
	got, _ := svc.Get(ctx, task.ID)
	if got.NextAt != time.Date(2026, 12, 5, 14, 0, 0, 0, time.UTC).Unix() {
		t.Fatalf("%+v", got)
	}
	if n := svc.Tick(ctx); n != 0 {
		t.Fatal("it ran twice", n)
	}
}
