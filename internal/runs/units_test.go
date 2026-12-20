package runs_test

import (
	"context"
	"encoding/json"
	"errors"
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
	until(t, "the first runs", func() bool { r, _ := svc.Get(ctx, first.ID); return r.Status == runs.StatusRunning })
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

// awaitSkills lets a run set its unit aside while it waits for an event, as hooks.waitNotification does.
type awaitSkills struct {
	aside  chan struct{}
	event  chan struct{}
	gate   chan struct{}
	backed chan error
}

func (a *awaitSkills) Call(ctx context.Context, _ skills.Caller, ref string, _ json.RawMessage, _ skills.Hooks) (json.RawMessage, error) {
	if strings.HasSuffix(ref, "#block") {
		select {
		case <-a.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return json.RawMessage(`1`), nil
	}
	back, ok := runs.SetAside(ctx)
	if !ok {
		return nil, errors.New("no unit to set aside")
	}
	close(a.aside)
	<-a.event
	err := back(ctx)
	a.backed <- err
	return json.RawMessage(`2`), err
}

func newAwaitService(t *testing.T, cfg runs.Config) (*runs.Service, *awaitSkills) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a := &awaitSkills{aside: make(chan struct{}), event: make(chan struct{}), gate: make(chan struct{}), backed: make(chan error, 1)}
	svc := runs.New(st.Q, a, time.Now, cfg)
	svc.Start(t.Context())
	t.Cleanup(func() { _ = svc.Close() })
	return svc, a
}

func TestARunWaitingForAnEventLetsItsUnitGo(t *testing.T) {
	c := capacity.New(capacity.Options{Probe: capacity.Fixed{CPUs: 64}})
	c.Set("1")
	sl := &fakeSlots{open: make(chan struct{})}
	close(sl.open)
	u := &checkedUnits{Sem: c.Runs(), slots: sl}
	svc, a := newAwaitService(t, runs.Config{Workers: capacity.Max, Units: u, Leases: sl, UnitWait: 5 * time.Second})
	ctx := t.Context()
	waiting, _ := svc.Submit(ctx, runs.Request{Ref: "demo#await", Caller: skills.Caller{Kind: "owner"}})
	<-a.aside
	if n := c.Runs().InUse(); n != 0 {
		t.Fatalf("a run waiting for an event holds %d units", n)
	}
	other, _ := svc.Submit(ctx, runs.Request{Ref: "demo#block", Caller: skills.Caller{Kind: "owner"}})
	until(t, "another run starts at a limit of one", func() bool {
		r, _ := svc.Get(ctx, other.ID)
		return r.Status == runs.StatusRunning && c.Runs().InUse() == 1
	})
	close(a.event)
	until(t, "the waiting run asks for its unit back", func() bool { return c.Runs().Waiting() == 1 })
	close(a.gate)
	if r, err := svc.Wait(ctx, other.ID, 5*time.Second); err != nil || r.Status != runs.StatusDone {
		t.Fatalf("%v %+v", err, r)
	}
	if err := <-a.backed; err != nil {
		t.Fatal(err)
	}
	if r, err := svc.Wait(ctx, waiting.ID, 5*time.Second); err != nil || r.Status != runs.StatusDone {
		t.Fatalf("%v %+v", err, r)
	}
	if u.broken.Load() {
		t.Fatal("a unit was asked for before the lease")
	}
	until(t, "every unit is let go", func() bool { return c.Runs().InUse() == 0 })
}

func TestAUnitTakenBackOnlySoLong(t *testing.T) {
	c := capacity.New(capacity.Options{Probe: capacity.Fixed{CPUs: 64}})
	c.Set("1")
	svc, a := newAwaitService(t, runs.Config{Workers: capacity.Max, Units: c.Runs(), UnitWait: 100 * time.Millisecond})
	ctx := t.Context()
	waiting, _ := svc.Submit(ctx, runs.Request{Ref: "demo#await", Caller: skills.Caller{Kind: "owner"}})
	<-a.aside
	other, _ := svc.Submit(ctx, runs.Request{Ref: "demo#block", Caller: skills.Caller{Kind: "owner"}})
	until(t, "another run starts", func() bool { r, _ := svc.Get(ctx, other.ID); return r.Status == runs.StatusRunning })
	close(a.event)
	if err := <-a.backed; !errors.Is(err, runs.ErrQueueWait) {
		t.Fatalf("%v", err)
	}
	if r, err := svc.Wait(ctx, waiting.ID, 5*time.Second); err != nil || r.Status != runs.StatusFailed {
		t.Fatalf("%v %+v", err, r)
	}
	if n := c.Runs().InUse(); n != 1 {
		t.Fatalf("%d units in use with one run going", n)
	}
	close(a.gate)
	until(t, "every unit is let go", func() bool { return c.Runs().InUse() == 0 })
}

func TestNothingToSetAsideOutsideARun(t *testing.T) {
	if back, ok := runs.SetAside(context.Background()); ok || back != nil {
		t.Fatal("a unit set aside outside a run")
	}
}
