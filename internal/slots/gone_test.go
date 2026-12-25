package slots

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type gone struct {
	*fakeProfiles
	asked  atomic.Int32
	absent atomic.Bool
}

func (g *gone) Shown(ctx context.Context, display int) (string, int, bool) {
	g.asked.Add(1)
	return g.fakeProfiles.Shown(ctx, display)
}

func (g *gone) FreezeApp(ctx context.Context, pkg string, user int, frozen bool) error {
	if g.absent.Load() {
		return ErrGone
	}
	return g.fakeProfiles.FreezeApp(ctx, pkg, user, frozen)
}

func watched(t *testing.T) (*Manager, *gone) {
	t.Helper()
	m, prof := freezer(t)
	g := &gone{fakeProfiles: prof}
	m.SetProfileOps(g)
	return m, g
}

func TestARemovedAppIsNotFrozenAnyMore(t *testing.T) {
	t.Parallel()
	for name, remove := range map[string]func(*Manager, *gone){
		"the phone lists its apps": func(m *Manager, _ *gone) { m.Keep(func(string, int) bool { return false }) },
		"it is to be thawed":       func(m *Manager, g *gone) { g.absent.Store(true); take(t, m, "a", SurfaceAny, target) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, g := watched(t)
			take(t, m, "a", SurfaceAny, target).Release()
			if m.Keep(func(string, int) bool { return true }); !m.Resting() {
				t.Fatal("an app on the phone is forgotten")
			}
			remove(m, g)
			if m.Resting() {
				t.Fatal("a removed app is still kept as frozen")
			}
		})
	}
	m, g := watched(t)
	g.absent.Store(true)
	take(t, m, "a", SurfaceAny, target).Release()
	if m.Resting() {
		t.Fatal("an app removed before its freeze is kept as frozen")
	}
}

func TestATouchAsksThePhoneAFewTimes(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, g := watched(t)
		take(t, m, "a", SurfaceAny, target).Release()
		m.Touched(0)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if n := g.asked.Load(); n != 3 {
			t.Errorf("one touch asked %d times", n)
		}
		g.asked.Store(0)
		for range 100 {
			m.Touched(0)
			time.Sleep(100 * time.Millisecond)
		}
		if n := g.asked.Load(); n < 9 || n > 11 {
			t.Errorf("10 s of touches asked %d times", n)
		}
		g.show(target)
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if g.stopped(target) || m.Resting() {
			t.Error("the app opened with the last touch is still frozen")
		}
	})
}
