package fleet

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/store"
)

func TestNextSlot(t *testing.T) {
	every := 30 * time.Minute
	for _, tc := range []struct {
		name string
		t    int64
		off  int64
		want int64
	}{
		{"on a boundary goes to the next", 1800, 0, 3600},
		{"inside a slot", 1801, 0, 3600},
		{"offset shifts the boundary", 1801, 60, 1860},
		{"just before an offset boundary", 1859, 60, 1860},
		{"on an offset boundary", 1860, 60, 3660},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := nextSlot(time.Unix(tc.t, 0), every, tc.off).Unix(); got != tc.want {
				t.Fatalf("got %d want %d", got, tc.want)
			}
		})
	}
	if off := wakeOffset("dabcdefghij", every); off < 0 || off >= int64(every/time.Second) {
		t.Fatalf("offset %d", off)
	}
}

func waitReady(t *testing.T, m *Manager, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !m.ready(id) {
		if time.Now().After(deadline) {
			t.Fatal("device never became ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func state(t *testing.T, m *Manager, id string) devices.State {
	t.Helper()
	d, err := m.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d.State
}

func TestWakeForPush(t *testing.T) {
	m, _, c := clocked(t)
	ctx := context.Background()
	d, err := m.Create(ctx, CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPrefs(ctx, d.ID, PrefsPatch{Mode: new(ModeEco), WakeForPush: new(WakeEvery15), WakeMinutes: new(3), IdleMinutes: new(1)}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.List(ctx); err != nil {
		t.Fatal(err)
	}
	leases := 0
	count := func(string) int { return leases }

	m.WakeForPush(ctx, count)
	next := m.WakeStatus(d.ID).Next
	if next.IsZero() || state(t, m, d.ID) != devices.Stopped {
		t.Fatalf("first pass must only schedule: %+v", m.WakeStatus(d.ID))
	}
	if gap := next.Sub(c.now()); gap <= 0 || gap > 15*time.Minute {
		t.Fatalf("next wake in %v", gap)
	}
	c.add(next.Sub(c.now()) - time.Second)
	m.WakeForPush(ctx, count)
	if state(t, m, d.ID) != devices.Stopped {
		t.Fatal("woke before its slot")
	}

	c.add(time.Second)
	leases = 1
	m.WakeForPush(ctx, count)
	if state(t, m, d.ID) != devices.Stopped || !m.WakeStatus(d.ID).Next.After(c.now()) {
		t.Fatal("a leased device must not be woken, only rescheduled")
	}
	leases = 0
	c.add(m.WakeStatus(d.ID).Next.Sub(c.now()))
	m.WakeForPush(ctx, count)
	if state(t, m, d.ID) != devices.Running || !m.WakeStatus(d.ID).Active {
		t.Fatalf("not woken: %+v", m.WakeStatus(d.ID))
	}

	waitReady(t, m, d.ID)
	m.WakeForPush(ctx, count)
	c.add(2*time.Minute + 50*time.Second)
	if got := m.SleepIdle(ctx, count); len(got) != 0 {
		t.Fatalf("idle sleep must leave a wake window alone: %v", got)
	}
	m.Noted(d.ID)
	c.add(20 * time.Second)
	m.WakeForPush(ctx, count)
	if state(t, m, d.ID) != devices.Running {
		t.Fatal("closed while notifications were still coming")
	}
	c.add(15 * time.Second)
	m.WakeForPush(ctx, count)
	if state(t, m, d.ID) != devices.Stopped {
		t.Fatal("window not closed after it went quiet")
	}
	st := m.WakeStatus(d.ID)
	if st.Active || st.LastNotes != 1 || !st.Last.Equal(c.now()) {
		t.Fatalf("status after the window %+v", st)
	}

	m.WakeForPush(ctx, count)
	next = m.WakeStatus(d.ID).Next
	if gap := next.Sub(c.now()); gap <= 7*time.Minute+30*time.Second || gap > 22*time.Minute+30*time.Second {
		t.Fatalf("next wake %v after the device was last up", gap)
	}
	if (next.Unix()-wakeOffset(d.ID, 15*time.Minute))%int64(15*60) != 0 {
		t.Fatal("next wake is off the device's slot")
	}
}

func TestWakeScheduleAfterUp(t *testing.T) {
	every := 30 * time.Minute
	up := time.Unix(1_700_000_000, 0)
	for _, tc := range []struct {
		name string
		id   string
		now  time.Time
	}{
		{"right after the stop", "dfirstdevice", up},
		{"another device stopped together", "dseconddevice", up},
		{"a third", "dthirddevice", up},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWakeState()
			w.up[tc.id] = up
			got := w.schedule(tc.id, every, tc.now)
			if gap := got.Sub(up); gap <= every/2 || gap > every+every/2 {
				t.Fatalf("gap %v", gap)
			}
			if (got.Unix()-wakeOffset(tc.id, every))%int64(every/time.Second) != 0 {
				t.Fatal("not on the device's slot")
			}
		})
	}
	w := newWakeState()
	w.up["dlate"] = up
	if now := up.Add(3 * every); !w.schedule("dlate", every, now).Equal(now) {
		t.Fatal("an overdue wake must be now")
	}
}

type hookedProvider struct {
	*fake.Provider
	before func()
}

func (h hookedProvider) UpdateImage(ctx context.Context, id, ref string) (devices.ImageChange, error) {
	if h.before != nil {
		h.before()
	}
	return h.Provider.UpdateImage(ctx, id, ref)
}

func TestWakeDuringImageUpdate(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	c := &testClock{t: time.Unix(1_700_000_000, 0)}
	p := fake.New(c.now)
	h := &hookedProvider{Provider: p}
	m := New(Options{Provider: h, Queries: st.Q, Now: c.now})
	t.Cleanup(func() {
		_ = m.Close()
		_ = p.Close()
		_ = st.Close()
	})
	ctx := context.Background()
	d, err := m.Create(ctx, CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPrefs(ctx, d.ID, PrefsPatch{Mode: new(ModeEco), WakeForPush: new(WakeEvery15)}); err != nil {
		t.Fatal(err)
	}
	_, _ = m.List(ctx)
	m.WakeForPush(ctx, nil)
	c.add(16 * time.Minute)
	woke := false
	h.before = func() {
		m.WakeForPush(ctx, nil)
		woke = m.WakeStatus(d.ID).Active
	}
	p.PublishImage(fake.DefaultImage, "sha256:fake0009", true)
	if _, err := m.UpdateImage(ctx, d.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if woke {
		t.Fatal("woke a device in the middle of its image update")
	}
}

func TestWakeWindowLimits(t *testing.T) {
	for _, tc := range []struct {
		name     string
		during   func(m *Manager, id string, c *testClock) func()
		leases   int
		wantUp   bool
		wantLast bool
	}{
		{"notifications that never stop end at twice the window", func(m *Manager, id string, c *testClock) func() {
			for range 12 {
				c.add(30 * time.Second)
				m.Noted(id)
			}
			return nil
		}, 0, false, true},
		{"a viewer keeps the device up", func(m *Manager, id string, _ *testClock) func() { return m.Watch(id) }, 0, true, true},
		{"a lease keeps the device up", nil, 1, true, true},
		{"input keeps the device up", func(m *Manager, id string, _ *testClock) func() { m.Touch(id); return nil }, 0, true, true},
		{"a hold delays the stop", func(m *Manager, id string, _ *testClock) func() { return m.Hold(id) }, 0, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, c := clocked(t)
			ctx := context.Background()
			d, err := m.Create(ctx, CreateInput{Name: "Phone", Kind: devices.Phone})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.SetPrefs(ctx, d.ID, PrefsPatch{Mode: new(ModeOnDemand), WakeForPush: new(WakeEvery60), WakeMinutes: new(3)}); err != nil {
				t.Fatal(err)
			}
			_, _ = m.List(ctx)
			leases := 0
			count := func(string) int { return leases }
			m.WakeForPush(ctx, count)
			c.add(m.WakeStatus(d.ID).Next.Sub(c.now()))
			m.WakeForPush(ctx, count)
			waitReady(t, m, d.ID)
			m.WakeForPush(ctx, count)
			c.add(time.Second)
			var release func()
			if tc.during != nil {
				release = tc.during(m, d.ID, c)
			}
			leases = tc.leases
			c.add(6*time.Minute + time.Second)
			m.WakeForPush(ctx, count)
			if up := state(t, m, d.ID) == devices.Running; up != tc.wantUp {
				t.Fatalf("running %v", up)
			}
			if last := !m.WakeStatus(d.ID).Last.IsZero(); last != tc.wantLast {
				t.Fatalf("window ended %v: %+v", last, m.WakeStatus(d.ID))
			}
			if release != nil {
				release()
			}
		})
	}
}

func TestWakeSkips(t *testing.T) {
	for _, tc := range []struct {
		name  string
		patch PrefsPatch
	}{
		{"always-on", PrefsPatch{Mode: new(ModeAlwaysOn), WakeForPush: new(WakeEvery15)}},
		{"off", PrefsPatch{Mode: new(ModeEco), WakeForPush: new(WakeOff)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, c := clocked(t)
			ctx := context.Background()
			d, err := m.Create(ctx, CreateInput{Name: "Phone", Kind: devices.Phone})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.SetPrefs(ctx, d.ID, tc.patch); err != nil {
				t.Fatal(err)
			}
			_, _ = m.List(ctx)
			for range 10 {
				m.WakeForPush(ctx, nil)
				c.add(15 * time.Minute)
			}
			if state(t, m, d.ID) != devices.Stopped || !m.WakeStatus(d.ID).Next.IsZero() {
				t.Fatalf("woken: %+v", m.WakeStatus(d.ID))
			}
		})
	}
}

func TestWakeHeldDevice(t *testing.T) {
	m, _, c := clocked(t)
	ctx := context.Background()
	d, err := m.Create(ctx, CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPrefs(ctx, d.ID, PrefsPatch{Mode: new(ModeEco), WakeForPush: new(WakeEvery15)}); err != nil {
		t.Fatal(err)
	}
	_, _ = m.List(ctx)
	m.WakeForPush(ctx, nil)
	release := m.Hold(d.ID)
	c.add(16 * time.Minute)
	m.WakeForPush(ctx, nil)
	if state(t, m, d.ID) != devices.Stopped {
		t.Fatal("woke a held device")
	}
	release()
	release()
	c.add(16 * time.Minute)
	m.WakeForPush(ctx, nil)
	if state(t, m, d.ID) != devices.Running {
		t.Fatal("not woken after the hold ended")
	}
}

func TestWakePrefsValid(t *testing.T) {
	m, _, _ := clocked(t)
	ctx := context.Background()
	d, err := m.Create(ctx, CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		patch PrefsPatch
		ok    bool
	}{
		{"every hour", PrefsPatch{WakeForPush: new(WakeEvery60)}, true},
		{"unknown interval", PrefsPatch{WakeForPush: new(Wake("every5"))}, false},
		{"zero minutes", PrefsPatch{WakeMinutes: new(0)}, false},
		{"too long", PrefsPatch{WakeMinutes: new(31)}, false},
		{"ten minutes", PrefsPatch{WakeMinutes: new(10)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := m.SetPrefs(ctx, d.ID, tc.patch)
			if (err == nil) != tc.ok {
				t.Fatalf("got %v", err)
			}
		})
	}
	if p, _ := m.Prefs(ctx, d.ID); p.WakeForPush != WakeEvery60 || p.WakeMinutes != 10 {
		t.Fatalf("stored %+v", p)
	}
}
