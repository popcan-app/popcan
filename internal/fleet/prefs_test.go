package fleet

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/store"
)

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *testClock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

func clocked(t *testing.T) (*Manager, *fake.Provider, *testClock) {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	c := &testClock{t: time.Unix(1_700_000_000, 0)}
	p := fake.New(c.now)
	m := New(Options{Provider: p, Queries: st.Q, Now: c.now})
	t.Cleanup(func() {
		_ = m.Close()
		_ = p.Close()
		_ = st.Close()
	})
	return m, p, c
}

func TestPrefs(t *testing.T) {
	m, _, _ := clocked(t)
	ctx := context.Background()
	if p, err := m.Prefs(ctx); err != nil || p != DefaultPrefs() {
		t.Fatalf("defaults %+v %v", p, err)
	}
	for _, tc := range []struct {
		name  string
		patch PrefsPatch
		want  error
	}{
		{"mode", PrefsPatch{Mode: new(ModeOnDemand), IdleMinutes: new(5)}, nil},
		{"keyboard", PrefsPatch{KeyboardMode: new("passthrough")}, nil},
		{"camera", PrefsPatch{Camera: new("front"), CameraMode: new("file")}, nil},
		{"bad mode", PrefsPatch{Mode: new(Mode("turbo"))}, devices.ErrInvalid},
		{"bad keyboard", PrefsPatch{KeyboardMode: new("raw")}, devices.ErrInvalid},
		{"negative idle", PrefsPatch{IdleMinutes: new(-1)}, devices.ErrInvalid},
		{"huge idle", PrefsPatch{IdleMinutes: new(100000)}, devices.ErrInvalid},
		{"bad camera", PrefsPatch{Camera: new("side")}, devices.ErrInvalid},
		{"grants", PrefsPatch{Grants: new("off")}, nil},
		{"bad grants", PrefsPatch{Grants: new("some")}, devices.ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := m.SetPrefs(ctx, tc.patch); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
	got, _ := m.Prefs(ctx)
	want := Prefs{Mode: ModeOnDemand, IdleMinutes: 5, KeyboardMode: "passthrough", Camera: "front", CameraMode: "file", WakeForPush: WakeEvery30, WakeMinutes: 3, Grants: "off"}
	if got != want {
		t.Fatalf("stored %+v", got)
	}
}

func TestIdleExpired(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	on := Prefs{Mode: ModeOnDemand, IdleMinutes: 10}
	for _, tc := range []struct {
		name    string
		p       Prefs
		last    time.Time
		viewers int
		leases  int
		want    bool
	}{
		{"idle long enough", on, now.Add(-10 * time.Minute), 0, 0, true},
		{"eco sleeps too", Prefs{Mode: ModeEco, IdleMinutes: 10}, now.Add(-11 * time.Minute), 0, 0, true},
		{"not yet", on, now.Add(-9 * time.Minute), 0, 0, false},
		{"always on", Prefs{Mode: ModeAlwaysOn, IdleMinutes: 10}, now.Add(-time.Hour), 0, 0, false},
		{"never", Prefs{Mode: ModeOnDemand}, now.Add(-time.Hour), 0, 0, false},
		{"watched", on, now.Add(-time.Hour), 1, 0, false},
		{"leased", on, now.Add(-time.Hour), 0, 1, false},
		{"never seen", on, time.Time{}, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := IdleExpired(tc.p, tc.last, tc.viewers, tc.leases, now); got != tc.want {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestSleepIdle(t *testing.T) {
	m, _, c := clocked(t)
	ctx := context.Background()
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	m.reconcile(ctx)
	if _, err := m.SetPrefs(ctx, PrefsPatch{Mode: new(ModeOnDemand), IdleMinutes: new(5)}); err != nil {
		t.Fatal(err)
	}
	leases := 0
	count := func() int { return leases }
	stop := m.Watch()
	if m.Viewers() != 1 {
		t.Fatal("a viewer is not seen")
	}
	c.add(time.Hour)
	if m.SleepIdle(ctx, count) {
		t.Fatal("stopped a watched device")
	}
	stop()
	stop()
	if m.Viewers() != 0 {
		t.Fatal("a stopped watch still counts")
	}
	leases = 1
	c.add(time.Hour)
	if m.SleepIdle(ctx, count) {
		t.Fatal("stopped a leased device")
	}
	leases = 0
	m.Touch()
	c.add(4 * time.Minute)
	if m.SleepIdle(ctx, count) {
		t.Fatal("stopped too early")
	}
	c.add(time.Minute)
	if !m.SleepIdle(ctx, count) {
		t.Fatal("idle device not stopped")
	}
	if g, _ := m.Get(ctx); g.State != devices.Stopped || g.Desired != desiredStopped {
		t.Fatalf("after sleep %+v", g)
	}
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPrefs(ctx, PrefsPatch{Mode: new(ModeAlwaysOn), IdleMinutes: new(1)}); err != nil {
		t.Fatal(err)
	}
	c.add(time.Hour)
	if m.SleepIdle(ctx, count) {
		t.Fatal("always-on device stopped")
	}
}
