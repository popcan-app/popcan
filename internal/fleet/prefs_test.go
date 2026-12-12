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
	d, err := m.Create(ctx, CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	if p, err := m.Prefs(ctx, d.ID); err != nil || p != DefaultPrefs() {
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
			if _, err := m.SetPrefs(ctx, d.ID, tc.patch); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
	got, _ := m.Prefs(ctx, d.ID)
	want := Prefs{Mode: ModeOnDemand, IdleMinutes: 5, KeyboardMode: "passthrough", Camera: "front", CameraMode: "file", WakeForPush: WakeEvery30, WakeMinutes: 3, Grants: "off"}
	if got != want {
		t.Fatalf("stored %+v", got)
	}
	if _, err := m.Prefs(ctx, "dnosuch"); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
	if err := m.Delete(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if rows, _ := m.q.ListDevicePrefs(ctx); len(rows) != 0 {
		t.Fatal("prefs outlived the device")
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
	d, err := m.Create(ctx, CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	always, err := m.Create(ctx, CreateInput{Name: "Always", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{d.ID, always.ID} {
		if err := m.Start(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.SetPrefs(ctx, d.ID, PrefsPatch{Mode: new(ModeOnDemand), IdleMinutes: new(5)}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPrefs(ctx, always.ID, PrefsPatch{IdleMinutes: new(1)}); err != nil {
		t.Fatal(err)
	}
	leases := 0
	count := func(string) int { return leases }
	stop := m.Watch(d.ID)
	c.add(time.Hour)
	if got := m.SleepIdle(ctx, count); len(got) != 0 {
		t.Fatalf("stopped a watched device: %v", got)
	}
	stop()
	stop()
	leases = 1
	c.add(time.Hour)
	if got := m.SleepIdle(ctx, count); len(got) != 0 {
		t.Fatalf("stopped a leased device: %v", got)
	}
	leases = 0
	m.Touch(d.ID)
	c.add(4 * time.Minute)
	if got := m.SleepIdle(ctx, count); len(got) != 0 {
		t.Fatalf("stopped too early: %v", got)
	}
	c.add(time.Minute)
	if got := m.SleepIdle(ctx, count); len(got) != 1 || got[0] != d.ID {
		t.Fatalf("idle device not stopped: %v", got)
	}
	if g, _ := m.Get(ctx, d.ID); g.State != devices.Stopped || g.Desired != desiredStopped {
		t.Fatalf("after sleep %+v", g)
	}
	if g, _ := m.Get(ctx, always.ID); g.State != devices.Running {
		t.Fatal("always-on device stopped")
	}
}
