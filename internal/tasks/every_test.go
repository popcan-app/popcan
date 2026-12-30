package tasks_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/tasks"
)

func TestEveryValidate(t *testing.T) {
	svc, _, _ := setup(t)
	in, err := svc.Validate(tasks.Input{Name: "x", Kind: "script", Ref: "a#b", Every: " Daily  around 07:00 "})
	if err != nil || in.Every != "daily around 07:00" {
		t.Fatal(in.Every, err)
	}
	if _, err := svc.Validate(tasks.Input{Name: "x", Kind: "script", Ref: "a#b", Every: "10m"}); err != nil {
		t.Fatal("a script may run every 10 minutes:", err)
	}
	if _, err := svc.Validate(tasks.Input{Name: "x", Kind: "agent", Prompt: "p", Every: "10m"}); !errors.Is(err, tasks.ErrPromptTooOften) {
		t.Fatal("a prompt every 10 minutes:", err)
	}
	for _, in := range []tasks.Input{
		{Name: "x", Kind: "script", Ref: "a#b", Every: "5m"},
		{Name: "x", Kind: "script", Ref: "a#b", Every: "hourly", Cron: "@daily"},
		{Name: "x", Kind: "script", Ref: "a#b", Every: "hourly", Event: "apk-installed"},
		{Name: "x", Kind: "script", Ref: "a#b", Every: "hourly around 07:00"},
	} {
		if _, err := svc.Validate(in); !errors.Is(err, tasks.ErrInvalid) {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

func TestEveryTasksSpreadAndCollapse(t *testing.T) {
	svc, fr, c := setup(t)
	ctx := t.Context()
	c.t = time.Date(2026, 12, 4, 12, 59, 59, 0, time.UTC)
	began := 0
	svc.OnStarted(func() { began++ })
	var made []tasks.Task
	for range 12 {
		task, err := svc.Create(ctx, owner, tasks.Input{Name: "Feed", Kind: "script", Enabled: true, Ref: "news#pull", Every: "hourly"})
		if err != nil {
			t.Fatal(err)
		}
		at := time.Unix(task.NextAt, 0).UTC()
		if at.Hour() != 13 || at.Minute() >= 10 {
			t.Fatalf("next at %v, outside the first 10 minutes of the hour", at)
		}
		made = append(made, task)
	}
	c.t = time.Date(2026, 12, 4, 18, 30, 0, 0, time.UTC)
	var ticks []int
	for {
		before := began
		n := svc.Tick(ctx)
		if began-before != n {
			t.Fatalf("%d started, %d told", n, began-before)
		}
		if n == 0 {
			break
		}
		if n > tasks.MaxEveryPerTick {
			t.Fatalf("%d started in one tick", n)
		}
		ticks = append(ticks, n)
	}
	if len(fr.got) != len(made) || len(ticks) < 3 {
		t.Fatalf("%d runs in ticks %v, want each of %d once", len(fr.got), ticks, len(made))
	}
	slices.SortFunc(made, func(a, b tasks.Task) int { return int(a.NextAt - b.NextAt) })
	phase := map[string]int64{}
	for _, m := range made {
		phase[m.ID] = m.NextAt
	}
	for i, r := range fr.got[:tasks.MaxEveryPerTick] {
		if phase[r.TaskID] != made[i].NextAt {
			t.Fatalf("run %d is %s at %d, want the earliest phase %d", i, r.TaskID, phase[r.TaskID], made[i].NextAt)
		}
	}
	for _, m := range made {
		got, _ := svc.Get(ctx, m.ID)
		if !time.Unix(got.NextAt, 0).After(c.t) || got.NextAt-c.t.Unix() > 3600 || (got.NextAt-m.NextAt)%3600 != 0 {
			t.Fatalf("missed runs did not collapse into one: %d then %d at %d", m.NextAt, got.NextAt, c.t.Unix())
		}
	}
}

func TestEveryIsTheSameAfterARestart(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seed, err := st.Q.ScheduleSeed(ctx)
	if err != nil || len(seed) != 32 {
		t.Fatalf("an empty database has no seed: %q %v", seed, err)
	}
	c := &clock{t: time.Date(2026, 12, 4, 13, 20, 0, 0, time.UTC)}
	first := tasks.New(st.Q, &fakeRuns{}, tasks.Access{}, c.now, time.UTC)
	task, err := first.Create(ctx, owner, tasks.Input{Name: "Feed", Kind: "script", Enabled: true, Ref: "news#pull", Every: "6h"})
	if err != nil {
		t.Fatal(err)
	}
	again := tasks.New(st.Q, &fakeRuns{}, tasks.Access{}, c.now, time.UTC)
	if err := again.SetLocation(ctx, time.UTC); err != nil {
		t.Fatal(err)
	}
	got, _ := again.Get(ctx, task.ID)
	if got.NextAt != task.NextAt || got.Every != "6h" {
		t.Fatalf("%d then %d", task.NextAt, got.NextAt)
	}
	off, _ := again.SetEnabled(ctx, owner, task.ID, false)
	on, _ := again.SetEnabled(ctx, owner, task.ID, true)
	if off.NextAt != 0 || on.NextAt != task.NextAt {
		t.Fatal(off.NextAt, on.NextAt, task.NextAt)
	}
}

func TestEveryInTheServiceWindow(t *testing.T) {
	svc, _, _ := setup(t)
	ctx := t.Context()
	svc.SetWindow(func(t time.Time) (time.Time, time.Time) {
		s := time.Date(t.Year(), t.Month(), t.Day(), 3, 0, 0, 0, t.Location())
		if !t.Before(s.Add(2 * time.Hour)) {
			s = s.AddDate(0, 0, 1)
		}
		return s, s.Add(2 * time.Hour)
	})
	task, err := svc.Create(ctx, owner, tasks.Input{Name: "Tidy", Kind: "agent", Enabled: true, Prompt: "Tidy up", Every: "daily window service"})
	if err != nil {
		t.Fatal(err)
	}
	if at := time.Unix(task.NextAt, 0).UTC(); at.Day() != 5 || at.Hour() != 3 || at.Minute() >= 30 {
		t.Fatalf("next at %v", at)
	}
}

func TestAnAgentsEveryKeepsItsGap(t *testing.T) {
	svc, _, _ := setup(t)
	ctx := t.Context()
	m := tasks.Maker{Key: "agent:builtin", Label: "Agent"}
	if _, err := svc.AgentCreate(ctx, m, tasks.Input{Name: "x", Kind: "script", Ref: "a#b", Every: "10m"}); !errors.Is(err, tasks.ErrTooOften) {
		t.Fatal(err)
	}
}

func TestEveryRunsOnceAfterARestartThatMissedIt(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	c := &clock{t: time.Date(2026, 12, 4, 12, 50, 0, 0, time.UTC)}
	first := tasks.New(st.Q, &fakeRuns{}, tasks.Access{}, c.now, time.UTC)
	task, err := first.Create(ctx, owner, tasks.Input{Name: "Feed", Kind: "script", Enabled: true, Ref: "news#pull", Every: "hourly"})
	if err != nil {
		t.Fatal(err)
	}
	c.t = time.Date(2026, 12, 4, 18, 30, 0, 0, time.UTC)
	fr := &fakeRuns{}
	again := tasks.New(st.Q, fr, tasks.Access{}, c.now, time.UTC)
	if err := again.SetLocation(ctx, time.UTC); err != nil {
		t.Fatal(err)
	}
	if got, _ := again.Get(ctx, task.ID); got.NextAt != task.NextAt {
		t.Fatalf("the missed run moved from %d to %d", task.NextAt, got.NextAt)
	}
	if n := again.Tick(ctx); n != 1 || len(fr.got) != 1 {
		t.Fatalf("%d runs after the restart, want one", len(fr.got))
	}
	if n := again.Tick(ctx); n != 0 {
		t.Fatalf("%d more runs", n)
	}
	got, _ := again.Get(ctx, task.ID)
	if !time.Unix(got.NextAt, 0).After(c.t) || (got.NextAt-task.NextAt)%3600 != 0 {
		t.Fatalf("next at %d", got.NextAt)
	}
}

func TestCronIsNotHeldUpByABacklogOfEvery(t *testing.T) {
	svc, fr, c := setup(t)
	ctx := t.Context()
	c.t = time.Date(2026, 12, 4, 12, 30, 0, 0, time.UTC)
	for range 120 {
		if _, err := svc.Create(ctx, owner, tasks.Input{Name: "Feed", Kind: "script", Enabled: true, Ref: "news#pull", Every: "hourly"}); err != nil {
			t.Fatal(err)
		}
	}
	cron, err := svc.Create(ctx, owner, tasks.Input{Name: "Daily", Kind: "script", Enabled: true, Ref: "news#digest", Cron: "15 18 * * *"})
	if err != nil {
		t.Fatal(err)
	}
	c.t = time.Date(2026, 12, 4, 18, 30, 0, 0, time.UTC)
	svc.Tick(ctx)
	if !slices.ContainsFunc(fr.got, func(r runs.Request) bool { return r.TaskID == cron.ID }) {
		t.Fatalf("the cron task waits behind %d every tasks", len(fr.got))
	}
}

func TestOnTimeEveryTasksKeepUp(t *testing.T) {
	svc, fr, c := setup(t)
	ctx := t.Context()
	c.t = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	for range 60 {
		if _, err := svc.Create(ctx, owner, tasks.Input{Name: "Poll", Kind: "script", Enabled: true, Ref: "news#pull", Every: "10m"}); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 * 30 {
		c.t = c.t.Add(20 * time.Second)
		svc.Tick(ctx)
		all, _ := svc.List(ctx)
		for _, task := range all {
			if task.NextAt <= c.t.Unix() {
				t.Fatalf("%s due at %d still waits at %d", task.ID, task.NextAt, c.t.Unix())
			}
		}
	}
	if len(fr.got) != 3*60 {
		t.Fatalf("%d runs in 30 minutes, want %d", len(fr.got), 3*60)
	}
}

func TestAPromptTooOftenIsNotBlamedOnAnAgent(t *testing.T) {
	svc, _, _ := setup(t)
	_, err := svc.Validate(tasks.Input{Name: "x", Kind: "agent", Prompt: "p", Every: "10m"})
	if !errors.Is(err, tasks.ErrPromptTooOften) || strings.Contains(err.Error(), "agent's") {
		t.Fatal(err)
	}
}
