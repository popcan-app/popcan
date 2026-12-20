package runs_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/capacity"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

// fakeSlots hands out one phone lease at a time, like slots, and lets the test decide when.
type fakeSlots struct {
	mu      sync.Mutex
	held    int
	waiting int
	open    chan struct{}
}

func (f *fakeSlots) Hold(ctx context.Context, _ runs.Request, _ string) (context.Context, string, func(), error) {
	f.mu.Lock()
	f.waiting++
	f.mu.Unlock()
	select {
	case <-f.open:
	case <-ctx.Done():
		return nil, "", nil, ctx.Err()
	}
	f.mu.Lock()
	f.waiting--
	f.held++
	f.mu.Unlock()
	var once sync.Once
	return ctx, "", func() {
		once.Do(func() {
			f.mu.Lock()
			f.held--
			f.mu.Unlock()
		})
	}, nil
}

func (f *fakeSlots) counts() (held, waiting int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.held, f.waiting
}

// checkedUnits takes units only from a run that already holds its lease.
type checkedUnits struct {
	*capacity.Sem
	slots  *fakeSlots
	broken atomic.Bool
}

func (u *checkedUnits) Acquire(ctx context.Context) error {
	if held, _ := u.slots.counts(); held == 0 {
		u.broken.Store(true)
	}
	return u.Sem.Acquire(ctx)
}

func newUnitService(t *testing.T, cfg runs.Config) (*runs.Service, *fakeSkills) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := &fakeSkills{gate: make(chan struct{})}
	svc := runs.New(st.Q, f, time.Now, cfg)
	svc.Start(t.Context())
	t.Cleanup(func() { _ = svc.Close() })
	return svc, f
}

func TestNoUnitIsHeldWhileARunWaitsForItsLease(t *testing.T) {
	c := capacity.New(capacity.Options{Probe: capacity.Fixed{CPUs: 64}})
	c.Set("2")
	sl := &fakeSlots{open: make(chan struct{})}
	u := &checkedUnits{Sem: c.Runs(), slots: sl}
	svc, f := newUnitService(t, runs.Config{Workers: capacity.Max, Units: u, Leases: sl})
	ctx := t.Context()
	var ids []string
	for range 3 {
		r, err := svc.Submit(ctx, runs.Request{Ref: "demo#block", Caller: skills.Caller{Kind: "owner"}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.ID)
	}
	until(t, "every run waits for its lease", func() bool { _, w := sl.counts(); return w == 3 })
	if n := c.Runs().InUse(); n != 0 {
		t.Fatalf("%d units held by runs without a lease", n)
	}
	sl.open <- struct{}{}
	until(t, "the run with a lease takes a unit", func() bool { return c.Runs().InUse() == 1 })
	if held, waiting := sl.counts(); held != 1 || waiting != 2 || c.Runs().InUse() != 1 {
		t.Fatalf("held %d waiting %d units %d", held, waiting, c.Runs().InUse())
	}
	close(sl.open)
	until(t, "two run and the third waits for a unit with its lease", func() bool {
		held, _ := sl.counts()
		return held == 3 && c.Runs().InUse() == 2 && c.Runs().Waiting() == 1
	})
	close(f.gate)
	for _, id := range ids {
		if r, err := svc.Wait(ctx, id, 10*time.Second); err != nil || r.Status != runs.StatusDone {
			t.Fatalf("%v %+v", err, r)
		}
	}
	if u.broken.Load() {
		t.Fatal("a unit was asked for before the lease")
	}
	until(t, "every lease and unit is let go", func() bool { held, _ := sl.counts(); return held == 0 && c.Runs().InUse() == 0 })
}

func TestThePoolFollowsTheLimitWithoutDroppingQueuedRuns(t *testing.T) {
	c := capacity.New(capacity.Options{Probe: capacity.Fixed{CPUs: 64}})
	c.Set("1")
	svc, f := newUnitService(t, runs.Config{Workers: capacity.Max, Units: c.Runs()})
	ctx := t.Context()
	var ids []string
	for range 6 {
		r, err := svc.Submit(ctx, runs.Request{Ref: "demo#block", Caller: skills.Caller{Kind: "owner"}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.ID)
	}
	running := func() int {
		n := 0
		for _, id := range ids {
			if r, _ := svc.Get(ctx, id); r.Status == runs.StatusRunning {
				n++
			}
		}
		return n
	}
	until(t, "one runs", func() bool { return running() == 1 })
	time.Sleep(50 * time.Millisecond)
	if running() != 1 {
		t.Fatalf("%d run at a limit of one", running())
	}
	c.Set("4")
	until(t, "four run", func() bool { return running() == 4 })
	c.Set("2")
	time.Sleep(50 * time.Millisecond)
	if running() != 4 {
		t.Fatal("a lower limit stopped runs that had started")
	}
	f.gate <- struct{}{}
	f.gate <- struct{}{}
	f.gate <- struct{}{}
	until(t, "two run again, none dropped", func() bool { return running() == 2 })
	close(f.gate)
	for _, id := range ids {
		if r, err := svc.Wait(ctx, id, 10*time.Second); err != nil || r.Status != runs.StatusDone {
			t.Fatalf("%v %+v", err, r)
		}
	}
}

func TestACancelledRunWaitingForAUnitEnds(t *testing.T) {
	c := capacity.New(capacity.Options{Probe: capacity.Fixed{CPUs: 64}})
	c.Set("1")
	svc, f := newUnitService(t, runs.Config{Workers: capacity.Max, Units: c.Runs()})
	ctx := t.Context()
	first, _ := svc.Submit(ctx, runs.Request{Ref: "demo#block", Caller: skills.Caller{Kind: "owner"}})
	second, _ := svc.Submit(ctx, runs.Request{Ref: "demo#block", Caller: skills.Caller{Kind: "owner"}})
	until(t, "the second waits for a unit", func() bool { return c.Runs().Waiting() == 1 })
	if _, err := svc.Cancel(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if r, err := svc.Wait(ctx, second.ID, 5*time.Second); err != nil || r.Status != runs.StatusCancelled || r.StartedAt != 0 {
		t.Fatalf("%v %+v", err, r)
	}
	close(f.gate)
	if r, err := svc.Wait(ctx, first.ID, 5*time.Second); err != nil || r.Status != runs.StatusDone {
		t.Fatalf("%v %+v", err, r)
	}
	until(t, "the unit is let go", func() bool { return c.Runs().InUse() == 0 })
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestARunWithItsLeaseWaitsForAUnitOnlySoLong(t *testing.T) {
	c := capacity.New(capacity.Options{Probe: capacity.Fixed{CPUs: 64}})
	c.Set("1")
	sl := &fakeSlots{open: make(chan struct{})}
	close(sl.open)
	svc, f := newUnitService(t, runs.Config{Workers: capacity.Max, Units: c.Runs(), Leases: sl, UnitWait: 100 * time.Millisecond})
	ctx := t.Context()
	first, _ := svc.Submit(ctx, runs.Request{Ref: "demo#block", Caller: skills.Caller{Kind: "owner"}})
	until(t, "the first runs", func() bool { return c.Runs().InUse() == 1 })
	second, _ := svc.Submit(ctx, runs.Request{Ref: "demo#block", Caller: skills.Caller{Kind: "owner"}})
	r, err := svc.Wait(ctx, second.ID, 5*time.Second)
	if err != nil || r.Status != runs.StatusTimedOut || r.StartedAt != 0 || !strings.Contains(r.Error, "every place for a run was taken") {
		t.Fatalf("%v %+v", err, r)
	}
	if held, _ := sl.counts(); held != 1 {
		t.Fatalf("the timed-out run kept its lease: %d held", held)
	}
	close(f.gate)
	if r, err := svc.Wait(ctx, first.ID, 5*time.Second); err != nil || r.Status != runs.StatusDone {
		t.Fatalf("%v %+v", err, r)
	}
}
