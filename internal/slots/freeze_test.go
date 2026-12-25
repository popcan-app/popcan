package slots

import (
	"context"
	"testing"
)

const target = "com.example.app"

func freezer(t *testing.T) (*Manager, *fakeProfiles) {
	t.Helper()
	prof := &fakeProfiles{}
	m := NewManager(&fakeOps{}, (&clock{t: t0}).now)
	m.SetProfileOps(prof)
	m.SetBudget(HeadlessProfile(0, 0, 2))
	return m, prof
}

func take(t *testing.T, m *Manager, id, surface string, apps ...string) *Handle {
	t.Helper()
	h, err := m.Acquire(t.Context(), req(KindAgent, id, surface, apps...))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestANewLeaseWakesTheApp(t *testing.T) {
	t.Parallel()
	for name, again := range map[string]struct {
		surface string
		apps    []string
	}{
		"the same app": {SurfaceAny, []string{target}},
		"its display":  {"display:1", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, prof := freezer(t)
			h := take(t, m, "a", SurfaceAny, target)
			h.Release()
			if !prof.stopped(target) {
				t.Fatal("the app runs without a lease")
			}
			h = take(t, m, "a", again.surface, again.apps...)
			if prof.stopped(target) {
				t.Fatal("the app is frozen under a lease")
			}
			h.Release()
			if !prof.stopped(target) {
				t.Fatal("the app runs after the second lease")
			}
		})
	}
}

func TestAnAppHandedOnStaysAwake(t *testing.T) {
	t.Parallel()
	m, prof := freezer(t)
	m.SetBudget(DefaultProfile(0, 0))
	for range 50 {
		h := take(t, m, "a", SurfaceAny, target)
		next, err := m.Enqueue(req(KindAgent, "b", SurfaceAny, target))
		if err != nil {
			t.Fatal(err)
		}
		got := make(chan *Handle, 1)
		go func() {
			h, _ := next.Wait(context.Background())
			got <- h
		}()
		h.Release()
		h = <-got
		if prof.stopped(target) {
			t.Fatal("the app is frozen under the next lease")
		}
		h.Release()
	}
}

func TestOnlyTheCopyOfTheLeaseIsWoken(t *testing.T) {
	t.Parallel()
	m, prof := freezer(t)
	take(t, m, "a", "new", target).Release()
	take(t, m, "b", "new", target+"@10").Release()
	_ = m.DisplaysPresent([]int{0})
	take(t, m, "c", "new", target+"@10")
	if !prof.stopped(target) || prof.stopped(target+"@10") {
		t.Fatalf("%v", prof.state)
	}
}

func TestWhatTheOwnerOpensRuns(t *testing.T) {
	t.Parallel()
	m, prof := freezer(t)
	take(t, m, "a", SurfaceAny, target).Release()
	m.Touched(0)
	prof.show(target)
	waitFor(t, func() bool { return !prof.stopped(target) })
	h := take(t, m, "a", SurfaceAny, target)
	h.Release()
	if prof.stopped(target) {
		t.Fatal("the app on the main screen was frozen")
	}
}

func TestAnAppFrozenBeforeTheStartIsWoken(t *testing.T) {
	t.Parallel()
	m, prof := freezer(t)
	prof.state = map[string]bool{target: true}
	m.Frozen(target, 0)
	take(t, m, "a", SurfaceAny, target)
	if prof.stopped(target) {
		t.Fatal("still frozen")
	}
}
