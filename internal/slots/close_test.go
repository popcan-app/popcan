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
	going   bool
	// soon are due, but needed again within minutes.
	soon []string
}

func (o *fakeOpened) Due(context.Context) []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(o.due), func(a string) bool { return slices.Contains(o.soon, a) })
}

func (o *fakeOpened) Waits(app string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Contains(o.due, app)
}

func (o *fakeOpened) Closed(_ context.Context, app string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.due = slices.DeleteFunc(o.due, func(a string) bool { return a == app })
}

func (o *fakeOpened) Touched(ctx context.Context, app string, _ int) {
	o.Closed(ctx, app)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.touched = append(o.touched, app)
}

func (o *fakeOpened) Owner(context.Context) { o.mu.Lock(); o.owner++; o.mu.Unlock() }

func (o *fakeOpened) Any() bool { o.mu.Lock(); defer o.mu.Unlock(); return len(o.due) > 0 }

func (o *fakeOpened) Follows() bool { return o.going || o.Any() }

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

func TestTheOwnerIsFollowedWhileAnAutomationGoes(t *testing.T) {
	t.Parallel()
	m, prof, o := closer(t)
	o.going = true
	prof.show(target)
	m.Touched(0)
	waitFor(t, func() bool { o.mu.Lock(); defer o.mu.Unlock(); return slices.Contains(o.touched, target) })
}

// keeper has an app on a display of its own that the phone would not close.
func keeper(t *testing.T, why string) (m *Manager, prof *fakeProfiles, o *fakeOpened, c *clock, display int) {
	t.Helper()
	prof, c, o = &fakeProfiles{}, &clock{t: t0}, &fakeOpened{}
	m = NewManager(&fakeOps{}, c.now)
	m.SetProfileOps(prof)
	m.SetBudget(HeadlessProfile(0, 0, 2))
	m.SetOpened(o)
	h := take(t, m, "a", SurfaceAny, target)
	l, _ := h.Lease()
	prof.open = map[string][]int{target: {l.Display}}
	prof.closing = func(string) (string, error) { return why, nil }
	o.add(target)
	h.Release()
	return m, prof, o, c, l.Display
}

func has(m *Manager, display int) bool {
	return slices.ContainsFunc(m.Snapshot().Displays, func(d Display) bool { return d.ID == display })
}

func TestWhatPlaysKeepsItsDisplayWhenItIsNeededAgainSoon(t *testing.T) {
	t.Parallel()
	for name, then := range map[string]func(prof *fakeProfiles, o *fakeOpened){
		"due again soon": func(_ *fakeProfiles, o *fakeOpened) { o.soon = []string{target} },
		"the phone is silent": func(prof *fakeProfiles, _ *fakeOpened) {
			prof.closing = func(string) (string, error) { return "", errors.New("slow") }
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, prof, o, c, display := keeper(t, "playing")
			then(prof, o)
			m.Tidy(t.Context())
			c.add(3 * time.Minute)
			m.Sweep(t.Context())
			if !has(m, display) || prof.stopped(target) {
				t.Fatal("its display went, or it was frozen")
			}
			prof.closing = nil
			m.Tidy(t.Context())
			c.add(3 * time.Minute)
			m.Sweep(t.Context())
			if has(m, display) || o.Any() {
				t.Fatal("nothing ended once it was silent")
			}
		})
	}
}

func TestAServiceThatNeverEndsOnlyRests(t *testing.T) {
	t.Parallel()
	m, prof, o, c, display := keeper(t, "service")
	pass := func() {
		m.Tidy(t.Context())
		m.Sweep(t.Context())
	}
	asked := func() int { return len(prof.watched) }
	c.add(29 * time.Minute)
	pass()
	if prof.stopped(target) || !has(m, display) {
		t.Fatal("a download of half an hour was cut off")
	}
	c.add(time.Minute)
	pass()
	if !prof.stopped(target) || !o.Any() || has(m, display) {
		t.Fatalf("frozen %v, noted %v, display %v", prof.stopped(target), o.Any(), has(m, display))
	}
	n := asked()
	c.add(9 * time.Minute)
	pass()
	if asked() != n {
		t.Fatal("asked again within ten minutes")
	}
	prof.closing = nil
	c.add(time.Minute)
	pass()
	if asked() != n+1 || o.Any() {
		t.Fatal("not closed once the service ended")
	}
}

func TestAServiceOnTheMainScreenIsNotFrozen(t *testing.T) {
	t.Parallel()
	m, prof, _, c, _ := keeper(t, "service")
	prof.open = map[string][]int{target: {0}}
	c.add(time.Hour)
	m.Tidy(t.Context())
	if prof.stopped(target) {
		t.Fatal("frozen")
	}
}

func TestADisplayTheOwnerTookStaysTheirsAfterTheRun(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		then func(m *Manager, prof *fakeProfiles, c *clock, display int)
		want bool
	}{
		"at once":       {func(*Manager, *fakeProfiles, *clock, int) {}, true},
		"given back":    {func(m *Manager, _ *fakeProfiles, _ *clock, d int) { _ = m.OwnerAction(d, ActionRelease) }, false},
		"after a while": {func(_ *Manager, _ *fakeProfiles, c *clock, _ int) { c.add(ownerPresence) }, false},
		"touched in the while": {func(m *Manager, _ *fakeProfiles, c *clock, d int) {
			c.add(time.Minute)
			m.Touched(d)
			c.add(90 * time.Second)
		}, true},
		"looked at until just now": {func(m *Manager, prof *fakeProfiles, c *clock, d int) {
			prof.looks = []int{d}
			c.add(time.Hour)
			m.Sweep(context.Background())
			prof.looks = nil
			c.add(time.Minute)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, prof, o := closer(t)
			clk := &clock{t: t0}
			m.now = clk.now
			h := take(t, m, "a", SurfaceAny, target)
			l, _ := h.Lease()
			if err := m.OwnerAction(l.Display, ActionTakeover); err != nil {
				t.Fatal(err)
			}
			c.then(m, prof, clk, l.Display)
			o.add(target)
			h.Release()
			if len(prof.watched) != 1 || slices.Contains(prof.watched[0], l.Display) != c.want {
				t.Fatalf("watched %v, display %d", prof.watched, l.Display)
			}
		})
	}
}

func TestWhoOpensAnAppWaitsForItsClosing(t *testing.T) {
	t.Parallel()
	m, prof, o := closer(t)
	o.add(target)
	in, out := make(chan struct{}), make(chan struct{})
	prof.closing = func(string) (string, error) { close(in); <-out; return "", nil }
	done := make(chan struct{})
	go func() { m.Tidy(context.Background()); close(done) }()
	<-in
	m.Settled(t.Context(), "com.example.other")
	opens := make(chan struct{})
	go func() { m.Settled(context.Background(), target); close(opens) }()
	select {
	case <-opens:
		t.Fatal("opened while it is being closed")
	case <-time.After(30 * time.Millisecond):
	}
	close(out)
	<-opens
	<-done
}
