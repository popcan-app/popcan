package slots

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeOps struct {
	mu      sync.Mutex
	next    int
	removed []int
	fail    bool
}

func (f *fakeOps) CreateDisplay(context.Context, string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return 0, errors.New("boom")
	}
	f.next++
	return f.next, nil
}

func (f *fakeOps) RemoveDisplay(_ context.Context, _ string, d int) error {
	f.mu.Lock()
	f.removed = append(f.removed, d)
	f.mu.Unlock()
	return nil
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

func TestManagerAcquireWaitRelease(t *testing.T) {
	ops := &fakeOps{}
	clk := &clock{t: t0}
	m := NewManager(ops, clk.now)
	m.SetBudget("d1", DefaultProfile(0, 0))
	ctx := context.Background()
	h1, err := m.Acquire(ctx, "d1", req(KindRun, "r1", SurfaceAny, "app.x"))
	if err != nil || h1.Display() != 1 {
		t.Fatalf("h1: %v %d", err, h1.Display())
	}
	got := make(chan *Handle, 1)
	go func() {
		h, err := m.Acquire(ctx, "d1", req(KindRun, "r2", SurfaceAny, "app.x"))
		if err == nil {
			got <- h
		}
	}()
	waitFor(t, func() bool { return len(m.Snapshot("d1").Queue) == 1 })
	h1.Release()
	select {
	case h2 := <-got:
		if h2.Display() != 1 {
			t.Fatalf("display not reused: %d", h2.Display())
		}
		h2.Release()
	case <-time.After(5 * time.Second):
		t.Fatal("waiter never granted")
	}
	clk.add(3 * time.Minute)
	m.Sweep(ctx)
	if len(ops.removed) != 1 {
		t.Fatalf("idle display not removed: %v", ops.removed)
	}
}

func TestManagerCancelAndCreateFailure(t *testing.T) {
	ops := &fakeOps{}
	m := NewManager(ops, (&clock{t: t0}).now)
	m.SetBudget("d", DefaultProfile(0, 0))
	h, _ := m.Acquire(context.Background(), "d", req(KindRun, "a", SurfaceAny, "p"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := m.Acquire(ctx, "d", req(KindRun, "b", SurfaceAny, "p"))
		done <- err
	}()
	waitFor(t, func() bool { return len(m.Snapshot("d").Queue) == 1 })
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(m.Snapshot("d").Queue) != 0 {
		t.Fatal("cancelled waiter stayed queued")
	}
	h.Release()
	ops.fail = true
	if _, err := m.Acquire(context.Background(), "d", req(KindRun, "c", SurfaceNew)); err == nil {
		t.Fatal("create failure not reported")
	}
	if n := len(m.Snapshot("d").Leases); n != 0 {
		t.Fatalf("lease leaked: %d", n)
	}
}

func TestOwnerActions(t *testing.T) {
	m := NewManager(&fakeOps{}, (&clock{t: t0}).now)
	m.SetBudget("d", DefaultProfile(0, 0))
	h, _ := m.Acquire(context.Background(), "d", req(KindRun, "a", SurfaceAny))
	if err := m.OwnerAction("d", h.Display(), ActionTakeover); err != nil {
		t.Fatal(err)
	}
	if s := m.Snapshot("d"); !s.Leases[0].Paused {
		t.Fatal("not paused")
	}
	_ = m.OwnerAction("d", h.Display(), ActionStop)
	if err := h.Check(); !errors.Is(err, ErrRevoked) {
		t.Fatal(err)
	}
}

func TestTakeOverMainDisplay(t *testing.T) {
	m := NewManager(&fakeOps{}, (&clock{t: t0}).now)
	m.SetBudget("d", DefaultProfile(0, 0))
	for _, tc := range []struct {
		name   string
		action Action
		pinned bool
	}{
		{"take over without a lease pins", ActionTakeover, true},
		{"release unpins", ActionRelease, false},
		{"take over again", ActionTakeover, true},
		{"release again", ActionRelease, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := m.OwnerAction("d", 0, tc.action); err != nil {
				t.Fatal(err)
			}
			if s := m.Snapshot("d"); s.OwnerPinned != tc.pinned {
				t.Fatalf("pinned %v", s.OwnerPinned)
			}
		})
	}
	h, err := m.Acquire(context.Background(), "d", req(KindMCP, "agent", SurfaceMain))
	if err != nil || h.Display() != 0 {
		t.Fatalf("main lease: %v", err)
	}
	if err := m.OwnerAction("d", 0, ActionTakeover); err != nil {
		t.Fatal(err)
	}
	s := m.Snapshot("d")
	if !s.OwnerPinned || !s.Leases[0].Paused {
		t.Fatalf("take over over a lease: %+v", s)
	}
	if err := m.OwnerAction("d", 0, ActionRelease); err != nil {
		t.Fatal(err)
	}
	if s := m.Snapshot("d"); s.OwnerPinned || s.Leases[0].Paused {
		t.Fatalf("release over a lease: %+v", s)
	}
	if err := m.OwnerAction("d", 0, Action("explode")); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

type fakeProfiles struct {
	mu      sync.Mutex
	ensured []string
	frozen  []string
}

func (f *fakeProfiles) EnsureClone(_ context.Context, _ string, slotName, pkg string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensured = append(f.ensured, slotName+":"+pkg)
	return 10 + len(f.ensured) - 1, nil
}

func (f *fakeProfiles) FreezeApp(_ context.Context, _ string, pkg string, _ int, frozen bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if frozen {
		f.frozen = append(f.frozen, pkg)
	}
	return nil
}

func TestManagerConcurrentCloneProfiles(t *testing.T) {
	ops := &fakeOps{}
	prof := &fakeProfiles{}
	m := NewManager(ops, (&clock{t: t0}).now)
	m.SetProfileOps(prof)
	m.SetBudget("d", HeadlessProfile(0, 0, 1))
	ctx := context.Background()
	h1, err := m.Acquire(ctx, "d", req(KindAgent, "a1", SurfaceAny, "com.example.app"))
	if err != nil {
		t.Fatal(err)
	}
	h2, err := m.Acquire(ctx, "d", req(KindAgent, "a2", SurfaceAny, "com.example.app"))
	if err != nil {
		t.Fatal(err)
	}
	l1, _ := h1.Lease()
	l2, _ := h2.Lease()
	if l1.Users["com.example.app"] != 0 || l2.Users["com.example.app"] != 10 {
		t.Fatalf("users: %+v vs %+v", l1.Users, l2.Users)
	}
	h2.Release()
	h1.Release()
	if len(prof.frozen) != 2 {
		t.Fatalf("expected freeze on virtual display release: %v", prof.frozen)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met")
		}
		time.Sleep(time.Millisecond)
	}
}
