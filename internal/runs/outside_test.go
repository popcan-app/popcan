package runs_test

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/capacity"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
)

func outsideRun(list string) runs.Request {
	return runs.Request{Ref: "demo#block", Caller: skills.Caller{Kind: skills.CallerService, ID: "svk_" + list}, ForTask: list}
}

func TestCallersFromOutsideLeaveRoomForTheOwner(t *testing.T) {
	t.Parallel()
	c := capacity.New(capacity.Options{Probe: capacity.Fixed{CPUs: 64}})
	c.Set("2")
	svc, f := newUnitService(t, runs.Config{Workers: capacity.Max, Units: c.Runs(), Outside: capacity.NewSem(func() int { return 1 })})
	ctx := t.Context()
	var last string
	for range 3 {
		r, err := svc.Submit(ctx, outsideRun("svc_1"))
		if err != nil {
			t.Fatal(err)
		}
		last = r.ID
		until(t, "one runs", func() bool { return c.Runs().InUse() == 1 })
	}
	own, err := svc.Submit(ctx, runs.Request{Ref: "demo#block", Caller: skills.Caller{Kind: "owner"}})
	if err != nil {
		t.Fatal(err)
	}
	until(t, "the owner's run starts beside it", func() bool { r, err := svc.Get(ctx, own.ID); return err == nil && r.Status == runs.StatusRunning })
	if r, err := svc.Get(ctx, last); err != nil || r.Status != runs.StatusQueued {
		t.Fatalf("%+v %v", r, err)
	}
	close(f.gate)
	for _, id := range []string{own.ID, last} {
		if r, err := svc.Wait(ctx, id, 5*time.Second); err != nil || r.Status != runs.StatusDone {
			t.Fatalf("%+v %v", r, err)
		}
	}
}

func TestRunsFromOutsideHaveTheirOwnQueue(t *testing.T) {
	t.Parallel()
	svc, f := newUnitService(t, runs.Config{Workers: 1, Outside: capacity.NewSem(func() int { return 1 })})
	defer close(f.gate)
	ctx := t.Context()
	for i, list := range []string{"svc_1", "svc_2", "svc_3"} {
		for range runs.OutsideAll / 3 {
			if _, err := svc.Submit(ctx, outsideRun(list)); err != nil {
				t.Fatal(i, err)
			}
		}
		if _, err := svc.Submit(ctx, outsideRun(list)); !errors.Is(err, runs.ErrQueueFull) {
			t.Fatal(i, err)
		}
	}
	if _, err := svc.Submit(ctx, outsideRun("svc_4")); !errors.Is(err, runs.ErrQueueFull) {
		t.Fatal(err)
	}
	goesOn := outsideRun("svc_1")
	goesOn.ResumeOf = "run_before"
	for _, r := range []runs.Request{goesOn, {Ref: "demo#block", Caller: skills.Caller{Kind: "owner"}}} {
		if _, err := svc.Submit(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
}

func TestARunFromOutsideDoesNotWaitForever(t *testing.T) {
	t.Parallel()
	svc, f := newUnitService(t, runs.Config{Workers: 1, UnitWait: 50 * time.Millisecond, Outside: capacity.NewSem(func() int { return 1 })})
	defer close(f.gate)
	first, err := svc.Submit(t.Context(), outsideRun("svc_1"))
	if err != nil {
		t.Fatal(err)
	}
	until(t, "the first runs", func() bool {
		r, err := svc.Get(t.Context(), first.ID)
		return err == nil && r.Status == runs.StatusRunning
	})
	r, err := svc.Submit(t.Context(), outsideRun("svc_1"))
	if err != nil {
		t.Fatal(err)
	}
	if r, err = svc.Wait(t.Context(), r.ID, 5*time.Second); err != nil || r.Status != runs.StatusTimedOut {
		t.Fatalf("%+v %v", r, err)
	}
}
