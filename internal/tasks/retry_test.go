package tasks_test

import (
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/tasks"
)

func TestRetryAtBringsAScheduledTaskForward(t *testing.T) {
	svc, fr, c := setup(t)
	ctx := t.Context()
	c.t = time.Date(2026, 12, 4, 12, 30, 0, 0, time.UTC)
	for _, in := range []tasks.Input{
		{Name: "Feed", Kind: "script", Enabled: true, Ref: "news#pull", Every: "6h"},
		{Name: "Report", Kind: "script", Enabled: true, Ref: "news#pull", Cron: "0 18 * * *"},
	} {
		task, err := svc.Create(ctx, owner, in)
		if err != nil {
			t.Fatal(err)
		}
		soon := c.t.Add(2 * time.Minute)
		if !svc.RetryAt(ctx, task.ID, soon) {
			t.Fatal("a scheduled task is not tried again")
		}
		if got, _ := svc.Get(ctx, task.ID); got.NextAt != soon.Unix() {
			t.Fatalf("%s: next %d, want %d", in.Name, got.NextAt, soon.Unix())
		}
		if !svc.RetryAt(ctx, task.ID, c.t.Add(72*time.Hour)) {
			t.Fatal("a later try was refused")
		}
		if got, _ := svc.Get(ctx, task.ID); got.NextAt != soon.Unix() {
			t.Fatalf("%s: a later try pushed the next run back to %d", in.Name, got.NextAt)
		}
		before := len(fr.got)
		c.t = soon
		svc.Tick(ctx)
		if len(fr.got) != before+1 {
			t.Fatalf("%s: the try did not run", in.Name)
		}
		if got, _ := svc.Get(ctx, task.ID); !time.Unix(got.NextAt, 0).After(c.t) {
			t.Fatalf("%s: next %d after the try", in.Name, got.NextAt)
		}
	}
}

func TestRetryAtLeavesUnscheduledTasksAlone(t *testing.T) {
	svc, _, c := setup(t)
	ctx := t.Context()
	off, err := svc.Create(ctx, owner, tasks.Input{Name: "Off", Kind: "script", Enabled: false, Ref: "news#pull", Every: "hourly"})
	if err != nil {
		t.Fatal(err)
	}
	manual, err := svc.Create(ctx, owner, tasks.Input{Name: "On start", Kind: "script", Enabled: true, Ref: "news#pull", Event: "server-started"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{off.ID, manual.ID, "task_missing"} {
		if svc.RetryAt(ctx, id, c.t.Add(time.Minute)) {
			t.Fatalf("%s was tried again", id)
		}
	}
	if got, _ := svc.Get(ctx, off.ID); got.NextAt != 0 {
		t.Fatalf("a task switched off got a next run: %d", got.NextAt)
	}
	if seed := svc.Seed(); seed == "" || svc.Seed() != seed {
		t.Fatal("no stable seed")
	}
}
