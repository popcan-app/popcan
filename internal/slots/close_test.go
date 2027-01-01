package slots

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

type fakeOpened struct {
	mu      sync.Mutex
	due     []string
	touched []string
	owner   int
}

func (o *fakeOpened) Due(context.Context) []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.due)
}

func (o *fakeOpened) Waits(app string) bool { return slices.Contains(o.Due(context.Background()), app) }

func (o *fakeOpened) Closed(_ context.Context, app string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.due = slices.DeleteFunc(o.due, func(a string) bool { return a == app })
}

func (o *fakeOpened) Touched(ctx context.Context, app string) {
	o.Closed(ctx, app)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.touched = append(o.touched, app)
}

func (o *fakeOpened) Owner(context.Context) { o.mu.Lock(); o.owner++; o.mu.Unlock() }

func (o *fakeOpened) Any() bool { o.mu.Lock(); defer o.mu.Unlock(); return len(o.due) > 0 }

func (o *fakeOpened) add(apps ...string) { o.mu.Lock(); o.due = append(o.due, apps...); o.mu.Unlock() }

func closer(t *testing.T) (*Manager, *fakeProfiles, *fakeOpened) {
	t.Helper()
	m, prof := freezer(t)
	o := &fakeOpened{}
	m.SetOpened(o)
	return m, prof, o
}

func TestTheAppOfAnAutomationClosesWithItsLease(t *testing.T) {
	t.Parallel()
	for name, surface := range map[string]string{"a display of its own": SurfaceAny, "the main screen": SurfaceMain} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, prof, o := closer(t)
			h := take(t, m, "a", surface, target)
			o.add(target)
			h.Release()
			if !slices.Equal(prof.closed, []string{target}) || o.Any() || prof.stopped(target) || len(prof.frozen) > 0 {
				t.Fatalf("closed %v frozen %v left %v", prof.closed, prof.frozen, o.due)
			}
		})
	}
}

func TestAnAppSomebodyNeedsStays(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ other, due string }{
		"the same copy": {target, target},
		"another copy":  {target + "@11", target + "@11"},
		"any copy, and this is the one it may get": {target, target + "@11"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, prof, o := closer(t)
			other := take(t, m, "b", SurfaceAny, c.other)
			h := take(t, m, "a", SurfaceMain)
			o.add(c.due)
			h.Release()
			closes := name == "any copy, and this is the one it may get"
			if got := len(prof.closed) == 1; got != closes {
				t.Fatalf("closed %v under the other lease", prof.closed)
			}
			other.Release()
			if !slices.Equal(prof.closed, []string{c.due}) {
				t.Fatalf("closed %v after the last lease", prof.closed)
			}
		})
	}
}

func TestAnAppSomebodyQueuesForStays(t *testing.T) {
	t.Parallel()
	m, prof, o := closer(t)
	m.SetBudget(DefaultProfile(0, 0))
	first := take(t, m, "a", SurfaceMain, target)
	o.add(target)
	ticket, err := m.Enqueue(req(KindAgent, "b", SurfaceMain, target))
	if err != nil {
		t.Fatal(err)
	}
	m.Tidy(t.Context())
	if len(prof.closed) > 0 {
		t.Fatal("closed while two want it")
	}
	first.Release()
	h, err := ticket.Wait(t.Context())
	if err != nil || len(prof.closed) > 0 {
		t.Fatal(err, prof.closed)
	}
	h.Release()
	if len(prof.closed) != 1 {
		t.Fatal(prof.closed)
	}
}

func TestTheNextLeaseWaitsForTheClosing(t *testing.T) {
	t.Parallel()
	m, prof, o := closer(t)
	h := take(t, m, "a", SurfaceMain, target)
	o.add(target)
	in, out := make(chan struct{}), make(chan struct{})
	prof.closing = func(string) (string, error) { close(in); <-out; return "", nil }
	ticket, err := m.Enqueue(req(KindAgent, "b", SurfaceMain))
	if err != nil {
		t.Fatal(err)
	}
	go h.Release()
	<-in
	got := make(chan error, 1)
	go func() { _, err := ticket.Wait(t.Context()); got <- err }()
	select {
	case <-got:
		t.Fatal("the next one has the display while the app is being closed")
	case <-time.After(30 * time.Millisecond):
	}
	close(out)
	if err := <-got; err != nil {
		t.Fatal(err)
	}
	if len(prof.watched) != 1 || slices.Contains(prof.watched[0], 0) {
		t.Fatalf("the next one counts as looking: %v", prof.watched)
	}
}

func TestWhatThePhoneKeepsRunsOnAndIsAskedAgain(t *testing.T) {
	t.Parallel()
	m, prof, o := closer(t)
	h := take(t, m, "a", SurfaceAny, target)
	l, _ := h.Lease()
	h.Release()
	if !prof.stopped(target) {
		t.Fatal("not frozen")
	}
	prof.open = map[string][]int{target: {l.Display}}
	keeps := true
	prof.closing = func(string) (string, error) {
		if keeps {
			return "playing", nil
		}
		return "", nil
	}
	o.add(target)
	m.Tidy(t.Context())
	if prof.stopped(target) || !o.Any() {
		t.Fatal("what it plays is frozen, or it is forgotten")
	}
	h = take(t, m, "b", "display:1")
	h.Release()
	if prof.stopped(target) {
		t.Fatal("frozen with the next lease")
	}
	if used, known := m.inUse(t.Context()); !known || !used[l.Display] {
		t.Fatal("its display may go")
	}
	keeps = false
	m.Tidy(t.Context())
	if len(prof.closed) != 1 || o.Any() {
		t.Fatal("not closed once it is silent")
	}
	if used, _ := m.inUse(t.Context()); used[l.Display] {
		t.Fatal("its display stays")
	}
}

func TestAClosingThatFails(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		err          error
		left, frozen bool
	}{
		"a phone that cannot": {ErrCannot, true, true},
		"a broken call":       {errors.New("broken"), true, true},
		"a task left":         {ErrStillOpen, true, true},
		"not installed":       {ErrGone, false, true},
		"never closed":        {ErrAwake, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, prof, o := closer(t)
			h := take(t, m, "a", SurfaceAny, target)
			o.add(target)
			prof.closing = func(string) (string, error) { return "", c.err }
			h.Release()
			if o.Any() != c.left || prof.stopped(target) != c.frozen {
				t.Fatalf("left %v, frozen %v", o.Any(), prof.stopped(target))
			}
			prof.closing = nil
			m.Tidy(t.Context())
			if got := len(prof.closed) == 1; got != c.left {
				t.Fatalf("the next pass closed %v", prof.closed)
			}
		})
	}
}

func TestWhatIsLookedAtIsToldToThePhone(t *testing.T) {
	t.Parallel()
	m, prof, o := closer(t)
	h := take(t, m, "b", SurfaceAny, "com.example.other")
	l, _ := h.Lease()
	m.OwnerActivity()
	o.add(target)
	m.Tidy(t.Context())
	if len(prof.watched) != 1 || !slices.Equal(prof.watched[0], []int{0, l.Display}) || o.owner != 1 {
		t.Fatalf("watched %v, owner told %d times", prof.watched, o.owner)
	}
}

func TestPausingClosesNothing(t *testing.T) {
	t.Parallel()
	m, prof, o := closer(t)
	h := take(t, m, "a", SurfaceAny, target)
	o.add(target)
	l, _ := h.Lease()
	if err := m.OwnerAction(l.Display, ActionPause); err != nil {
		t.Fatal(err)
	}
	if len(prof.closed) > 0 {
		t.Fatalf("closed %v", prof.closed)
	}
	h.Release()
}

func TestAnAppLeftOpenIsNotFrozenAndKeepsItsDisplay(t *testing.T) {
	t.Parallel()
	m, prof, _ := closer(t)
	h := take(t, m, "a", SurfaceAny, target)
	l, _ := h.Lease()
	prof.open = map[string][]int{target: {l.Display}, "com.example.main": {0}}
	m.Leave(t.Context(), "a", []string{"com.example.main"})
	h.Release()
	if prof.stopped(target) || len(prof.closed) > 0 {
		t.Fatal("frozen or closed")
	}
	if used, known := m.inUse(t.Context()); !known || !used[l.Display] || !used[0] {
		t.Fatalf("displays %v", used)
	}
	prof.open = nil
	if used, _ := m.inUse(t.Context()); len(used) > 0 || len(m.stays) > 0 {
		t.Fatalf("remembered after it was closed: %v", m.stays)
	}
}

func TestAnAppTheOwnerOpensAfterwardsStays(t *testing.T) {
	t.Parallel()
	m, prof, o := closer(t)
	o.add(target)
	prof.show(target)
	m.Touched(0)
	waitFor(t, func() bool { return !o.Any() })
	m.Tidy(t.Context())
	if len(prof.closed) > 0 {
		t.Fatal("closed what the owner looks at")
	}
}
