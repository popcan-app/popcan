package browsers_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/browsers"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type env struct {
	t   *testing.T
	p   *fake.Provider
	m   *fleet.Manager
	w   *browsers.Watcher
	clk *clock
}

func newEnv(t *testing.T, o browsers.Options) *env {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	p := fake.New(time.Now)
	p.SetInitial(func() deviceapitest.State {
		s := deviceapitest.Default()
		s.Features = append(s.Features, deviceapi.FeatureBrowserClosed)
		return s
	})
	m := fleet.New(fleet.Options{Provider: p, Queries: st.Q})
	clk := &clock{t: time.Unix(1_765_263_600, 0)}
	o.Fleet, o.Now = m, clk.now
	w := browsers.New(o)
	t.Cleanup(func() {
		_ = w.Close()
		_ = m.Close()
		_ = p.Close()
		_ = st.Close()
	})
	return &env{t: t, p: p, m: m, w: w, clk: clk}
}

func (e *env) device() string {
	e.t.Helper()
	ctx := e.t.Context()
	d, err := e.m.Create(ctx, fleet.CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.m.Start(ctx, d.ID); err != nil {
		e.t.Fatal(err)
	}
	e.eventually("connected", func() bool {
		got, err := e.m.Get(ctx, d.ID)
		return err == nil && got.Connected
	})
	return d.ID
}

func (e *env) eventually(what string, f func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			e.t.Fatal("timed out waiting for " + what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (e *env) opens(id string) int {
	n := 0
	for _, c := range e.p.Device(id).Calls() {
		if c == "browser.open" {
			n++
		}
	}
	return n
}

func TestOpenRejectsHostileInput(t *testing.T) {
	e := newEnv(t, browsers.Options{})
	id := e.device()
	for _, c := range []struct {
		url     string
		display int
	}{
		{"javascript:alert(1)", 0},
		{"file:///data/data", 0},
		{"about:blank", 0},
		{"ftp://example.com/", 0},
		{"https://example.com/" + strings.Repeat("a", 2100), 0},
		{"https://user:pass@example.com/", 0},
		{"https://example.com/\u202e", 0},
		{"https://example.com/a b", 0},
		{"", 0},
		{"https://example.com/", -1},
		{"https://example.com/", deviceapi.MaxDisplayID + 1},
	} {
		if _, _, err := e.w.OpenWindow(t.Context(), id, c.display, c.url, false); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("%q on %d: %v", c.url, c.display, err)
		}
	}
	if n := e.opens(id); n != 0 {
		t.Fatalf("%d opens reached the device", n)
	}
}

func TestReopensGoneWindows(t *testing.T) {
	e := newEnv(t, browsers.Options{})
	id := e.device()
	ctx := t.Context()
	o, watched, err := e.w.OpenWindow(ctx, id, 0, "https://example.com/start", false)
	if err != nil || !watched || !o.Created {
		t.Fatalf("%+v %v %v", o, watched, err)
	}
	dev := e.p.Device(id)
	dev.BrowserGone(0)
	e.eventually("reopen", func() bool { return e.opens(id) == 2 })
	e.eventually("window back", func() bool {
		tab, ok := dev.State().Browsers[0]
		return ok && tab.URL == "https://example.com/start"
	})
	e.eventually("new task remembered", func() bool {
		ws := e.w.Windows(id)
		return len(ws) == 1 && ws[0].TaskID == dev.State().Browsers[0].TaskID && ws[0].TaskID != o.TaskID
	})
}

func TestReopensAtMostThreeTimesAMinute(t *testing.T) {
	e := newEnv(t, browsers.Options{})
	id := e.device()
	ctx := t.Context()
	dev := e.p.Device(id)
	for _, d := range []int{0, 1} {
		if _, _, err := e.w.OpenWindow(ctx, id, d, "https://example.com/", false); err != nil {
			t.Fatal(err)
		}
	}
	gone := func(d, want int) {
		t.Helper()
		dev.BrowserGone(d)
		e.eventually("reopen", func() bool { return e.opens(id) == want })
		e.eventually("window back", func() bool { _, ok := dev.State().Browsers[d]; return ok })
	}
	for i := range 3 {
		gone(0, 3+i)
	}
	dev.BrowserGone(0)
	e.eventually("given up", func() bool { return len(e.w.Windows(id)) == 1 })
	if n := e.opens(id); n != 5 {
		t.Fatalf("a fourth reopen within a minute: %d opens", n)
	}
	for i := range 3 {
		gone(1, 6+i)
	}
	e.clk.add(browsers.ReopenWindow)
	gone(1, 9)
}

func TestForgetsClosedAndForeignWindows(t *testing.T) {
	e := newEnv(t, browsers.Options{})
	id := e.device()
	ctx := t.Context()
	dev := e.p.Device(id)
	if _, _, err := e.w.OpenWindow(ctx, id, 0, "https://example.com/", false); err != nil {
		t.Fatal(err)
	}
	if err := e.w.CloseWindow(ctx, id, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Do(ctx, id, func(c *deviceapi.Client) error {
		_, err := c.OpenBrowser(ctx, 3, "https://example.org/", false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	dev.BrowserGone(3)
	dev.Emit(deviceapi.EventBrowserClosed, map[string]any{"display": 0, "taskId": 99, "reason": "gone"})
	dev.Emit(deviceapi.EventBrowserClosed, map[string]any{"display": "0", "reason": "gone"})
	dev.Emit(deviceapi.EventBrowserClosed, strings.Repeat("x", 8000))
	if _, _, err := e.w.OpenWindow(ctx, id, 5, "https://example.net/", false); err != nil {
		t.Fatal(err)
	}
	dev.BrowserGone(5)
	e.eventually("the barrier window reopened", func() bool { return e.opens(id) >= 4 })
	if n := e.opens(id); n != 4 {
		t.Fatalf("reopened a window Popcan did not open or the owner closed: %d opens", n)
	}
	if ws := e.w.Windows(id); len(ws) != 1 || ws[0].Display != 5 {
		t.Fatalf("%+v", ws)
	}
}

func TestForgetsOnStopAndDelete(t *testing.T) {
	e := newEnv(t, browsers.Options{})
	ctx := t.Context()
	for _, stop := range []func(context.Context, string) error{e.m.Stop, e.m.Delete} {
		id := e.device()
		if _, _, err := e.w.OpenWindow(ctx, id, 0, "https://example.com/", false); err != nil {
			t.Fatal(err)
		}
		if err := stop(ctx, id); err != nil {
			t.Fatal(err)
		}
		e.eventually("forgotten", func() bool { return len(e.w.Windows(id)) == 0 })
	}
}

func TestBounded(t *testing.T) {
	e := newEnv(t, browsers.Options{MaxDevices: 1, MaxDisplays: 2})
	ctx := t.Context()
	a, b := e.device(), e.device()
	for d, want := range []bool{true, true, false} {
		_, watched, err := e.w.OpenWindow(ctx, a, d, "https://example.com/", false)
		if err != nil || watched != want {
			t.Fatalf("display %d: %v %v", d, watched, err)
		}
	}
	if _, watched, err := e.w.OpenWindow(ctx, a, 0, "https://example.com/again", true); err != nil || !watched {
		t.Fatalf("a remembered display must stay watched: %v %v", watched, err)
	}
	if _, watched, err := e.w.OpenWindow(ctx, b, 0, "https://example.com/", false); err != nil || watched {
		t.Fatalf("second device: %v %v", watched, err)
	}
	if ws := e.w.Windows(a); len(ws) != 2 || ws[0].URL != "https://example.com/again" {
		t.Fatalf("%+v", ws)
	}
}
