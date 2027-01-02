package slots

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

type fakeOps struct {
	mu      sync.Mutex
	next    int
	removed []int
	fail    bool
}

func (f *fakeOps) CreateDisplay(_ context.Context, _ Shape) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return 0, errors.New("boom")
	}
	f.next++
	return f.next, nil
}

func (f *fakeOps) RemoveDisplay(_ context.Context, d int) error {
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
	m.SetBudget(DefaultProfile(0, 0))
	ctx := context.Background()
	h1, err := m.Acquire(ctx, req(KindRun, "r1", SurfaceAny, "app.x"))
	if err != nil || h1.Display() != 1 {
		t.Fatalf("h1: %v %d", err, h1.Display())
	}
	got := make(chan *Handle, 1)
	go func() {
		h, err := m.Acquire(ctx, req(KindRun, "r2", SurfaceAny, "app.x"))
		if err == nil {
			got <- h
		}
	}()
	waitFor(t, func() bool { return len(m.Snapshot().Queue) == 1 })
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
	m.SetBudget(DefaultProfile(0, 0))
	h, _ := m.Acquire(context.Background(), req(KindRun, "a", SurfaceAny, "p"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := m.Acquire(ctx, req(KindRun, "b", SurfaceAny, "p"))
		done <- err
	}()
	waitFor(t, func() bool { return len(m.Snapshot().Queue) == 1 })
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(m.Snapshot().Queue) != 0 {
		t.Fatal("cancelled waiter stayed queued")
	}
	h.Release()
	ops.fail = true
	if _, err := m.Acquire(context.Background(), req(KindRun, "c", SurfaceNew)); err == nil {
		t.Fatal("create failure not reported")
	}
	if n := len(m.Snapshot().Leases); n != 0 {
		t.Fatalf("lease leaked: %d", n)
	}
}

func TestOwnerActions(t *testing.T) {
	m := NewManager(&fakeOps{}, (&clock{t: t0}).now)
	m.SetBudget(DefaultProfile(0, 0))
	h, _ := m.Acquire(context.Background(), req(KindRun, "a", SurfaceAny))
	if err := m.OwnerAction(h.Display(), ActionTakeover); err != nil {
		t.Fatal(err)
	}
	if s := m.Snapshot(); !s.Leases[0].Paused {
		t.Fatal("not paused")
	}
	_ = m.OwnerAction(h.Display(), ActionStop)
	if err := h.Check(); !errors.Is(err, ErrRevoked) {
		t.Fatal(err)
	}
}

func TestTakeOverMainDisplay(t *testing.T) {
	m := NewManager(&fakeOps{}, (&clock{t: t0}).now)
	m.SetBudget(DefaultProfile(0, 0))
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
			if err := m.OwnerAction(0, tc.action); err != nil {
				t.Fatal(err)
			}
			if s := m.Snapshot(); s.OwnerPinned != tc.pinned {
				t.Fatalf("pinned %v", s.OwnerPinned)
			}
		})
	}
	taken := 0
	m.OnTakeover(func() { taken++ })
	if err := errors.Join(m.OwnerAction(0, ActionTakeover), m.OwnerAction(0, ActionRelease)); err != nil || taken != 0 {
		t.Fatalf("taken over from nobody: %d %v", taken, err)
	}
	h, err := m.Acquire(context.Background(), req(KindMCP, "agent", SurfaceMain))
	if err != nil || h.Display() != 0 {
		t.Fatalf("main lease: %v", err)
	}
	if err := m.OwnerAction(0, ActionTakeover); err != nil {
		t.Fatal(err)
	}
	s := m.Snapshot()
	if !s.OwnerPinned || !s.Leases[0].Paused {
		t.Fatalf("take over over a lease: %+v", s)
	}
	if err := m.OwnerAction(0, ActionRelease); err != nil {
		t.Fatal(err)
	}
	if s := m.Snapshot(); s.OwnerPinned || s.Leases[0].Paused {
		t.Fatalf("release over a lease: %+v", s)
	}
	if taken != 1 {
		t.Fatalf("taken over %d times", taken)
	}
	if err := m.OwnerAction(0, Action("explode")); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

type fakeProfiles struct {
	mu      sync.Mutex
	ensured []string
	frozen  []string
	freezeU []int
	state   map[string]bool
	shown   string
	open    map[string][]int
	closed  []string
	watched [][]int
	closing func(target string) (string, error)
	looks   []int
}

func (f *fakeProfiles) Watched() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.looks)
}

func (f *fakeProfiles) CloseApp(_ context.Context, pkg string, user int, watched []int) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := deviceapi.FormatAppTarget(pkg, user)
	f.watched = append(f.watched, watched)
	if f.closing != nil {
		if kept, err := f.closing(a); kept != "" || err != nil {
			return kept, err
		}
	}
	f.closed = append(f.closed, a)
	delete(f.open, a)
	delete(f.state, a)
	return "", nil
}

func (f *fakeProfiles) Open(context.Context) (map[string][]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.open), nil
}

func (f *fakeProfiles) Shown(context.Context, int) (string, int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.shown, 0, f.shown != ""
}

func (f *fakeProfiles) show(pkg string) {
	f.mu.Lock()
	f.shown = pkg
	f.mu.Unlock()
}

func (f *fakeProfiles) stopped(target string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state[target]
}

func (f *fakeProfiles) EnsureClone(_ context.Context, slotName, pkg string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensured = append(f.ensured, slotName+":"+pkg)
	return 10 + len(f.ensured) - 1, nil
}

func (f *fakeProfiles) FreezeApp(_ context.Context, pkg string, user int, frozen bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if frozen && f.shown == pkg {
		return ErrShown
	}
	if f.state == nil {
		f.state = map[string]bool{}
	}
	f.state[deviceapi.FormatAppTarget(pkg, user)] = frozen
	if frozen {
		f.frozen = append(f.frozen, pkg)
		f.freezeU = append(f.freezeU, user)
	}
	return nil
}

func TestManagerConcurrentCloneProfiles(t *testing.T) {
	ops := &fakeOps{}
	prof := &fakeProfiles{}
	m := NewManager(ops, (&clock{t: t0}).now)
	m.SetProfileOps(prof)
	m.SetBudget(HeadlessProfile(0, 0, 1))
	ctx := context.Background()
	h1, err := m.Acquire(ctx, req(KindAgent, "a1", SurfaceAny, "com.example.app"))
	if err != nil {
		t.Fatal(err)
	}
	h2, err := m.Acquire(ctx, req(KindAgent, "a2", SurfaceAny, "com.example.app"))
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

func TestManagerExplicitProfileTarget(t *testing.T) {
	ops := &fakeOps{}
	prof := &fakeProfiles{}
	m := NewManager(ops, (&clock{t: t0}).now)
	m.SetProfileOps(prof)
	m.SetBudget(HeadlessProfile(0, 0, 2))
	ctx := context.Background()
	h1, err := m.Acquire(ctx, req(KindAgent, "a1", SurfaceAny, "com.example.app"))
	if err != nil {
		t.Fatal(err)
	}
	h2, err := m.Acquire(ctx, req(KindAgent, "a2", SurfaceAny, "com.example.app@10"))
	if err != nil {
		t.Fatal(err)
	}
	l2, _ := h2.Lease()
	if l2.Users["com.example.app@10"] != 10 || len(prof.ensured) != 0 {
		t.Fatalf("unexpected profile allocation: %+v ensured=%v", l2, prof.ensured)
	}
	h2.Release()
	h1.Release()
	if len(prof.frozen) != 2 || prof.frozen[0] != "com.example.app" || prof.freezeU[0] != 10 {
		t.Fatalf("freeze profile target: %v %v", prof.frozen, prof.freezeU)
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
