package browsers_test

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/browsers"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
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

func (e *env) start() *deviceapitest.Server {
	e.t.Helper()
	ctx := e.t.Context()
	if err := e.m.Start(ctx); err != nil {
		e.t.Fatal(err)
	}
	e.eventually("connected", func() bool {
		got, err := e.m.Get(ctx)
		return err == nil && got.Connected
	})
	return e.p.Device(fleet.PhoneID)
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

func (e *env) opens() int {
	n := 0
	for _, c := range e.p.Device(fleet.PhoneID).Calls() {
		if c == "browser.open" {
			n++
		}
	}
	return n
}

func TestOpenRejectsHostileInput(t *testing.T) {
	e := newEnv(t, browsers.Options{})
	e.start()
	for _, c := range []struct {
		url     string
		display int
		slot    string
	}{
		{"javascript:alert(1)", 0, ""},
		{"file:///data/data", 0, ""},
		{"about:blank", 0, ""},
		{"ftp://example.com/", 0, ""},
		{"https://example.com/" + strings.Repeat("a", 2100), 0, ""},
		{"https://user:pass@example.com/", 0, ""},
		{"https://example.com/\u202e", 0, ""},
		{"https://example.com/a b", 0, ""},
		{"", 0, ""},
		{"https://example.com/", -1, ""},
		{"https://example.com/", deviceapi.MaxDisplayID + 1, ""},
		{"https://example.com/", 0, "bad slot"},
	} {
		if _, _, err := e.w.OpenWindow(t.Context(), c.display, c.url, false, c.slot); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("%q on %d (%q): %v", c.url, c.display, c.slot, err)
		}
	}
	if n := e.opens(); n != 0 {
		t.Fatalf("%d opens reached the device", n)
	}
}

func TestReopensGoneWindows(t *testing.T) {
	e := newEnv(t, browsers.Options{})
	dev := e.start()
	ctx := t.Context()
	o, watched, err := e.w.OpenWindow(ctx, 0, "https://example.com/start", false, "work-1")
	if err != nil || !watched || !o.Created || o.Slot != "work-1" {
		t.Fatalf("%+v %v %v", o, watched, err)
	}
	dev.BrowserGone(0)
	e.eventually("reopen", func() bool { return e.opens() == 2 })
	e.eventually("window back", func() bool {
		tab, ok := dev.State().Browsers[0]
		return ok && tab.URL == "https://example.com/start" && tab.Slot == "work-1"
	})
	e.eventually("new task remembered", func() bool {
		ws := e.w.Windows()
		return len(ws) == 1 && ws[0].TaskID == dev.State().Browsers[0].TaskID && ws[0].TaskID != o.TaskID && ws[0].Slot == "work-1"
	})
}

func TestReopensAtMostThreeTimesAMinute(t *testing.T) {
	e := newEnv(t, browsers.Options{})
	dev := e.start()
	ctx := t.Context()
	for _, d := range []int{0, 1} {
		if _, _, err := e.w.OpenWindow(ctx, d, "https://example.com/", false); err != nil {
			t.Fatal(err)
		}
	}
	gone := func(d, want int) {
		t.Helper()
		dev.BrowserGone(d)
		e.eventually("reopen", func() bool { return e.opens() == want })
		e.eventually("window back", func() bool { _, ok := dev.State().Browsers[d]; return ok })
	}
	for i := range 3 {
		gone(0, 3+i)
	}
	dev.BrowserGone(0)
	e.eventually("given up", func() bool { return len(e.w.Windows()) == 1 })
	if n := e.opens(); n != 5 {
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
	dev := e.start()
	ctx := t.Context()
	if _, _, err := e.w.OpenWindow(ctx, 0, "https://example.com/", false); err != nil {
		t.Fatal(err)
	}
	if err := e.w.CloseWindow(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Do(ctx, func(c *deviceapi.Client) error {
		_, err := c.OpenBrowser(ctx, 3, "https://example.org/", false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	dev.BrowserGone(3)
	dev.Emit(deviceapi.EventBrowserClosed, map[string]any{"display": 0, "taskId": 99, "reason": "gone"})
	dev.Emit(deviceapi.EventBrowserClosed, map[string]any{"display": "0", "reason": "gone"})
	dev.Emit(deviceapi.EventBrowserClosed, strings.Repeat("x", 8000))
	if _, _, err := e.w.OpenWindow(ctx, 5, "https://example.net/", false); err != nil {
		t.Fatal(err)
	}
	dev.BrowserGone(5)
	e.eventually("the barrier window reopened", func() bool { return e.opens() >= 4 })
	if n := e.opens(); n != 4 {
		t.Fatalf("reopened a window Popcan did not open or the owner closed: %d opens", n)
	}
	if ws := e.w.Windows(); len(ws) != 1 || ws[0].Display != 5 {
		t.Fatalf("%+v", ws)
	}
}

func TestForgetsOnStop(t *testing.T) {
	e := newEnv(t, browsers.Options{})
	ctx := t.Context()
	e.start()
	if _, _, err := e.w.OpenWindow(ctx, 0, "https://example.com/", false); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	e.eventually("forgotten", func() bool { return len(e.w.Windows()) == 0 })
}

func TestBounded(t *testing.T) {
	e := newEnv(t, browsers.Options{MaxDisplays: 2})
	ctx := t.Context()
	e.start()
	for d, want := range []bool{true, true, false} {
		_, watched, err := e.w.OpenWindow(ctx, d, "https://example.com/", false)
		if err != nil || watched != want {
			t.Fatalf("display %d: %v %v", d, watched, err)
		}
	}
	if _, watched, err := e.w.OpenWindow(ctx, 0, "https://example.com/again", true); err != nil || !watched {
		t.Fatalf("a remembered display must stay watched: %v %v", watched, err)
	}
	if ws := e.w.Windows(); len(ws) != 2 || ws[0].URL != "https://example.com/again" {
		t.Fatalf("%+v", ws)
	}
}
