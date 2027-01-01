package fleet

import (
	"context"
	"errors"
	"slices"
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
		{"keyboard device", PrefsPatch{KeyboardMode: new("device")}, nil},
		{"keyboard", PrefsPatch{KeyboardMode: new("passthrough")}, nil},
		{"camera", PrefsPatch{Camera: new("front"), CameraMode: new("file")}, nil},
		{"bad keyboard", PrefsPatch{KeyboardMode: new("raw")}, devices.ErrInvalid},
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
	want := Prefs{KeyboardMode: "passthrough", Camera: "front", CameraMode: "file", Grants: "off"}
	if got != want {
		t.Fatalf("stored %+v", got)
	}
}

func TestUsedWhileWatchedAndAWhileAfter(t *testing.T) {
	m, _, c := clocked(t)
	if m.Used(time.Hour) {
		t.Fatal("used by nobody")
	}
	stop := m.Watch()
	c.add(time.Hour)
	if m.Viewers() != 1 || !m.Used(time.Minute) {
		t.Fatal("a viewer is not seen")
	}
	stop()
	stop()
	if m.Viewers() != 0 || !m.Used(time.Minute) {
		t.Fatal("a watch that just ended")
	}
	c.add(time.Minute)
	if m.Used(time.Minute) {
		t.Fatal("still used")
	}
	m.Touch()
	if !m.Used(time.Minute) {
		t.Fatal("input is not seen")
	}
}

func TestWatchedDisplays(t *testing.T) {
	m := New(Options{Now: time.Now})
	a, b, c := m.WatchDisplay(2), m.WatchDisplay(2), m.WatchDisplay(0)
	if got := m.Watched(); !slices.Equal(got, []int{0, 2}) || m.Viewers() != 3 {
		t.Fatal(got, m.Viewers())
	}
	a()
	a()
	if got := m.Watched(); !slices.Equal(got, []int{0, 2}) || m.Viewers() != 2 {
		t.Fatal(got, m.Viewers())
	}
	b()
	c()
	if got := m.Watched(); len(got) != 0 || m.Viewers() != 0 {
		t.Fatal(got)
	}
}
