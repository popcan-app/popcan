package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/agenttoolstest"
	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestAgentDevicesConformance(t *testing.T) {
	t.Parallel()
	agenttoolstest.Run(t, func(t *testing.T) agenttools.Devices {
		ctx := context.Background()
		st, err := store.Open(ctx, ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		p := fake.New(time.Now)
		m := fleet.New(fleet.Options{Provider: p, Queries: st.Q, Now: time.Now})
		t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = st.Close() })
		if _, err := m.EnsurePhone(ctx); err != nil {
			t.Fatal(err)
		}
		if err := m.Start(ctx); err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			if x, err := m.Get(ctx); err == nil && x.Connected {
				break
			}
			if time.Now().After(end) {
				t.Fatal("the phone did not connect")
			}
		}
		return agentDevices{m: m}
	})
}

type notesInFront struct{ slots.ProfileOps }

func (notesInFront) Shown(context.Context, int) (string, int, bool) {
	return "com.example.notes", 0, true
}

func TestAgentDevicesHonourAppPolicy(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	p := fake.New(time.Now)
	m := fleet.New(fleet.Options{Provider: p, Queries: st.Q, Now: time.Now})
	t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = st.Close() })
	if _, err := m.EnsurePhone(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	pol := apppolicy.New(st.Q, time.Now)
	ad := agentDevices{m: m, policy: pol}
	if _, err := ad.Screenshot(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if err := pol.SetAgentsAllowed(ctx, "com.example.notes", false); err != nil {
		t.Fatal(err)
	}
	if err := ad.LaunchApp(ctx, 0, "com.example.notes", 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("launch: %v", err)
	}
	phone := p.Device(fleet.PhoneID)
	if err := ad.RestartApp(ctx, 0, "com.example.notes", 0); !errors.Is(err, agenttools.ErrDenied) || slices.Contains(phone.Calls(), "apps.stop") {
		t.Fatalf("an app agents may not open was stopped: %v", err)
	}
	if err := (agentDevices{m: m}).RestartApp(ctx, 0, agenttools.Browser, 0); !errors.Is(err, agenttools.ErrInvalid) || slices.Contains(phone.Calls(), "apps.stop") {
		t.Fatalf("restart of the browser: %v", err)
	}
	if err := (agentDevices{m: m}).RestartApp(ctx, 0, "com.example.notes", 0); err != nil {
		t.Fatal(err)
	}
	if c := phone.Calls(); slices.Index(c, "apps.stop") < 0 || slices.Index(c, "display.launch") < slices.Index(c, "apps.stop") {
		t.Fatalf("a fresh start asked the phone for %v", c)
	}
	sm := slots.NewManager(nil, time.Now)
	sm.SetProfileOps(notesInFront{})
	sm.OwnerActivity()
	stops := func() (n int) {
		for _, c := range phone.Calls() {
			if c == "apps.stop" {
				n++
			}
		}
		return n
	}
	before := stops()
	if err := (agentDevices{m: m, slots: sm}).RestartApp(ctx, 4, "com.example.notes", 0); !errors.Is(err, agenttools.ErrUnavailable) || stops() != before {
		t.Fatalf("the app the owner is using was stopped: %v", err)
	}
	if _, err := ad.Screenshot(ctx, 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("screenshot: %v", err)
	}
	if _, err := ad.UITree(ctx, 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("tree: %v", err)
	}
	if err := ad.Tap(ctx, 0, 10, 10); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("tap: %v", err)
	}
	if err := ad.Text(ctx, 5, "secret"); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("text on another display: %v", err)
	}
	if err := ad.Act(ctx, 0, agenttools.Selector{Text: "Notes"}, agenttools.Action{Kind: "click"}); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("act: %v", err)
	}
	p.Device(fleet.PhoneID).Handle("tasks.list", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "internal"} })
	if err := ad.Key(ctx, 0, "back"); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("unknown top must deny: %v", err)
	}
	if err := pol.SetAgentsAllowed(ctx, "com.example.notes", true); err != nil {
		t.Fatal(err)
	}
	if err := ad.Key(ctx, 0, "back"); err != nil {
		t.Fatal(err)
	}
}

func TestSettleWaitsForQuietDisplayAndNetwork(t *testing.T) {
	t.Parallel()
	times := settleTimes{first: 500 * time.Millisecond, quiet: 300 * time.Millisecond, net: 50 * time.Millisecond, max: 10 * time.Second}
	changed := func(display int) deviceapi.Event {
		return deviceapi.Event{Name: deviceapi.EventUIChanged, Data: fmt.Appendf(nil, `{"display":%d,"windowId":1,"kind":"content"}`, display)}
	}
	for _, c := range []struct {
		name  string
		speak func(events chan<- deviceapi.Event, flows chan<- traffic.Flow)
		want  time.Duration
	}{
		{"nothing", func(chan<- deviceapi.Event, chan<- traffic.Flow) {}, 500 * time.Millisecond},
		{"another display", func(events chan<- deviceapi.Event, _ chan<- traffic.Flow) {
			time.Sleep(400 * time.Millisecond)
			events <- changed(3)
		}, 500 * time.Millisecond},
		{"the display", func(events chan<- deviceapi.Event, _ chan<- traffic.Flow) {
			for range 5 {
				time.Sleep(200 * time.Millisecond)
				events <- changed(0)
			}
		}, 1300 * time.Millisecond},
		{"the network", func(_ chan<- deviceapi.Event, flows chan<- traffic.Flow) {
			time.Sleep(480 * time.Millisecond)
			flows <- traffic.Flow{}
		}, 530 * time.Millisecond},
		{"no end", func(events chan<- deviceapi.Event, _ chan<- traffic.Flow) {
			for range 60 {
				time.Sleep(200 * time.Millisecond)
				events <- changed(0)
			}
		}, 10 * time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), times.max)
				defer cancel()
				events, flows := make(chan deviceapi.Event, 64), make(chan traffic.Flow, 64)
				start := time.Now()
				said := make(chan struct{})
				go func() { defer close(said); c.speak(events, flows) }()
				times.wait(ctx, 0, events, flows)
				if got := time.Since(start); got != c.want {
					t.Errorf("settled after %v, want %v", got, c.want)
				}
				<-said
			})
		})
	}
}

func TestSettleAsksThePhoneToWatch(t *testing.T) {
	t.Parallel()
	ad, dev := startedPhone(t)
	ad.ring = traffic.NewRing(10)
	ad.times = settleTimes{first: 20 * time.Millisecond, quiet: 20 * time.Millisecond, net: 10 * time.Millisecond, max: time.Hour}
	if got := ad.Settle(t.Context(), 0); got < 20*time.Millisecond {
		t.Fatalf("settled after %v", got)
	}
	if !slices.Contains(dev.Calls(), "ui.watch") {
		t.Fatalf("ui.watch never called: %v", dev.Calls())
	}
}

func startedPhone(t *testing.T) (agentDevices, *deviceapitest.Server) {
	t.Helper()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	p := fake.New(time.Now)
	m := fleet.New(fleet.Options{Provider: p, Queries: st.Q, Now: time.Now})
	t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = st.Close() })
	if _, err := m.EnsurePhone(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	return agentDevices{m: m}, p.Device(fleet.PhoneID)
}

func TestScreenshotIsInDisplayPixels(t *testing.T) {
	t.Parallel()
	ad, dev := startedPhone(t)
	asked := shotSizes(dev, 1080, 2400)
	img, err := ad.Screenshot(t.Context(), 0)
	if err != nil || img.Width != 1080 || img.Height != 2400 || asked() != 2400 {
		t.Fatalf("%dx%d, asked for %d: %v", img.Width, img.Height, asked(), err)
	}
	if err := ad.m.Do(t.Context(), func(c *deviceapi.Client) error {
		if c.MaxLine() != deviceapi.FrameMaxLine {
			t.Errorf("a line takes %d bytes", c.MaxLine())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The line is a short one, since the race detector looks at every pixel of a screen that is larger than it.
func TestAScreenAboveTheLineIsAskedForSmaller(t *testing.T) {
	t.Parallel()
	const maxLine = 1 << 20
	dev := deviceapitest.New(deviceapitest.Default())
	asked := shotSizes(dev, 420, 600)
	c, err := deviceapi.New(t.Context(), dev.Pipe(), deviceapi.Options{MaxLine: maxLine})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	img, err := agentDevices{}.shoot(t.Context(), c, 0)
	if side := asked(); err != nil || img.Width != 420 || img.Height != 600 || side >= 600 || side*side*7/10*16/3 > maxLine {
		t.Fatalf("%dx%d, asked for %d: %v", img.Width, img.Height, side, err)
	}
	if pic, _, err := images.Decode(img.Data); err != nil || pic.Bounds().Dx() != 420 || pic.Bounds().Dy() != 600 {
		t.Fatalf("the picture itself has another size: %v", err)
	}
}

func shotSizes(dev *deviceapitest.Server, w, h int) (asked func() int) {
	var size atomic.Int64
	draw := dev.Handler("display.screenshot")
	dev.Handle("display.screenshot", func(c *deviceapitest.Call) (any, error) {
		var p struct {
			MaxSize int64 `json:"maxSize"`
		}
		_ = json.Unmarshal(c.Params, &p)
		size.Store(p.MaxSize)
		return draw(c)
	})
	dev.Update(func(s *deviceapitest.State) { s.Displays[0].Width, s.Displays[0].Height = w, h })
	return func() int { return int(size.Load()) }
}

func TestShotSideFitsTheLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ w, h, line, want int }{
		{0, 0, deviceapi.DefaultMaxLine, maxShotSide},
		{1080, 2400, deviceapi.FrameMaxLine, 2400},
		{1440, 3200, deviceapi.FrameMaxLine, 3200},
		{1080, 2400, deviceapi.DefaultMaxLine, 1862},
		{8000, 8000, deviceapi.FrameMaxLine, 2505},
	} {
		got := shotSide(tc.w, tc.h, tc.line)
		if got != tc.want {
			t.Fatalf("%dx%d in %d: %d, want %d", tc.w, tc.h, tc.line, got, tc.want)
		}
		long, short := max(tc.w, tc.h), min(tc.w, tc.h)
		if long > 0 && (got*got*short/long)*4*4/3+shotLineSlack > tc.line {
			t.Fatalf("%dx%d: side %d overflows the line", tc.w, tc.h, got)
		}
	}
}

func TestScrollFallsBackToASwipe(t *testing.T) {
	t.Parallel()
	ad, dev := startedPhone(t)
	yes := true
	dev.Update(func(s *deviceapitest.State) {
		s.Windows[0].Nodes = append(s.Windows[0].Nodes, deviceapi.Node{Ref: "w1:1", Role: "list", Class: "android.widget.FrameLayout", ID: "com.example.notes:id/offers", Bounds: []int{0, 1000, 1000, 1400}, Visible: &yes})
	})
	var swipes []deviceapi.Swipe
	dev.Handle("input.swipe", func(c *deviceapitest.Call) (any, error) {
		var s deviceapi.Swipe
		_ = json.Unmarshal(c.Params, &s)
		swipes = append(swipes, s)
		return nil, nil
	})
	acts := 0
	dev.Handle("ui.act", func(*deviceapitest.Call) (any, error) {
		acts++
		return nil, &deviceapi.Error{Code: "rejected"}
	})
	sel := agenttools.Selector{Resource: "com.example.notes:id/offers"}
	for _, tc := range []struct {
		dir  string
		want deviceapi.Swipe
		acts int
	}{
		{"down", deviceapi.Swipe{X1: 500, Y1: 1340, X2: 500, Y2: 1060}, 1},
		{"", deviceapi.Swipe{X1: 500, Y1: 1340, X2: 500, Y2: 1060}, 1},
		{"up", deviceapi.Swipe{X1: 500, Y1: 1060, X2: 500, Y2: 1340}, 1},
		{"right", deviceapi.Swipe{X1: 850, Y1: 1200, X2: 150, Y2: 1200}, 0},
		{"left", deviceapi.Swipe{X1: 150, Y1: 1200, X2: 850, Y2: 1200}, 0},
	} {
		swipes, acts = nil, 0
		if err := ad.Act(t.Context(), 0, sel, agenttools.Action{Kind: "scroll", Direction: tc.dir}); err != nil {
			t.Fatalf("%q: %v", tc.dir, err)
		}
		tc.want.MS, tc.want.Wait = scrollSwipeMs, true
		if len(swipes) != 1 || swipes[0] != tc.want || acts != tc.acts {
			t.Fatalf("%q: swipes %+v, %d accessibility tries", tc.dir, swipes, acts)
		}
	}
	err := ad.Act(t.Context(), 0, agenttools.Selector{Text: "Notes"}, agenttools.Action{Kind: "click"})
	if !errors.Is(err, agenttools.ErrRejected) || errors.Is(err, agenttools.ErrUnavailable) || !strings.Contains(err.Error(), "refused click") {
		t.Fatalf("click: %v", err)
	}
	dev.Handle("input.swipe", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "rejected"} })
	dev.Handle("input.tap", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "rejected"} })
	if err := ad.Tap(t.Context(), 0, 1, 1); !errors.Is(err, agenttools.ErrRejected) || errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatalf("tap: %v", err)
	}
	if err := ad.Act(t.Context(), 0, sel, agenttools.Action{Kind: "scroll", Direction: "left"}); !errors.Is(err, agenttools.ErrRejected) || errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatalf("refused swipe: %v", err)
	}
	for _, tc := range []struct {
		o    deviceapi.Obscured
		want string
	}{
		{deviceapi.Obscured{UID: 1000, Window: "Dim Layer for - Task=42#153"}, `because the system window "Dim Layer for - Task=42#153" (uid 1000) covers that point`},
		{deviceapi.Obscured{UID: 1000}, "because a system window (uid 1000) covers that point"},
		{deviceapi.Obscured{UID: 1001000, Window: "Dim Layer for - Task=7#9"}, `because the system window "Dim Layer for - Task=7#9" (uid 1001000) covers that point`},
		{deviceapi.Obscured{UID: 10090, Package: "com.example.bubble", Window: "Bubble"}, "because a window of com.example.bubble (uid 10090) covers that point"},
		{deviceapi.Obscured{UID: 10090, Window: "Do this"}, "because a window of uid 10090 covers that point"},
	} {
		dev.Handle("input.tap", func(*deviceapitest.Call) (any, error) {
			return nil, &deviceapi.Error{Code: "rejected", Obscured: &tc.o}
		})
		err := ad.Tap(t.Context(), 0, 1, 1)
		if !errors.Is(err, agenttools.ErrRejected) || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "nothing on the display") {
			t.Fatalf("obscured %+v: %v", tc.o, err)
		}
		if tc.o.UID%100000 >= 10000 && tc.o.Window != "" && strings.Contains(err.Error(), tc.o.Window) {
			t.Fatalf("an app's window name reached the error: %v", err)
		}
	}
	dim := deviceapi.Obscured{UID: 1000, Window: "Dim Layer for - Task=42#153"}
	covered := func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "rejected", Obscured: &dim} }
	dev.Handle("ui.act", covered)
	dev.Handle("input.swipe", covered)
	for _, act := range []agenttools.Action{{Kind: "click"}, {Kind: "scroll", Direction: "left"}, {Kind: "scroll"}} {
		err := ad.Act(t.Context(), 0, sel, act)
		if !errors.Is(err, agenttools.ErrRejected) || !strings.Contains(err.Error(), `the system window "Dim Layer for - Task=42#153"`) || strings.Contains(err.Error(), "the element refused") {
			t.Fatalf("%s %s under a cover: %v", act.Kind, act.Direction, err)
		}
	}
}

func TestScrollWithoutAMatchIsNotFound(t *testing.T) {
	t.Parallel()
	ad, dev := startedPhone(t)
	dev.Handle("ui.act", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "rejected"} })
	err := ad.Act(t.Context(), 0, agenttools.Selector{Resource: "com.example.notes:id/none"}, agenttools.Action{Kind: "scroll", Direction: "left"})
	if !errors.Is(err, agenttools.ErrNotFound) || errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatalf("%v", err)
	}
}

func TestUITreeOrdersWindowsWithTheirBounds(t *testing.T) {
	t.Parallel()
	ad, dev := startedPhone(t)
	dev.Update(func(s *deviceapitest.State) {
		app := s.Windows[0]
		s.Windows = []deviceapi.Window{
			{WindowID: 7, Display: 0, Type: "system", Bounds: []int{0, 0, 1080, 80}, Package: "com.android.systemui", Nodes: []deviceapi.Node{{Ref: "w7:0", Class: "android.view.View", Bounds: []int{0, 0, 1080, 80}, Visible: new(false), Focused: true, Selected: true}}},
			{WindowID: 8, Display: 0, Type: "application", Bounds: []int{0, 0, 1080, 2400}, Package: "com.example.other"},
			app,
			{WindowID: 9, Display: 0, Type: "input_method", Bounds: []int{0, 1600, 1080, 2400}, Package: "app.popcan.device"},
		}
		s.Windows[2].Bounds = []int{0, 80, 1080, 2320}
	})
	dev.Handle("ui.tree", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"windows": dev.State().Windows, "truncated": true}, nil
	})
	root, err := ad.UITree(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, w := range root.Children {
		order = append(order, w.Package)
	}
	if !slices.Equal(order, []string{"app.popcan.device", "com.example.other", "app.popcan.device", "com.android.systemui"}) || !root.Children[0].Focused {
		t.Fatalf("order %v", order)
	}
	if root.Children[0].Bounds != [4]int{0, 80, 1080, 2320} || root.Children[3].Bounds != [4]int{0, 0, 1080, 80} || !root.Truncated {
		t.Fatalf("%+v", root)
	}
	if n := root.Children[3].Children[0]; !n.Hidden || !n.Focused || !n.Selected {
		t.Fatalf("%+v", n)
	}
}

func TestAWatchedScreenTellsOfItsOwnChanges(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	p := fake.New(time.Now)
	m := fleet.New(fleet.Options{Provider: p, Queries: st.Q, Now: time.Now})
	t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = st.Close() })
	if _, err := m.EnsurePhone(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	var phone agenttools.Devices = agentDevices{m: m}
	w, ok := phone.(agenttools.ScreenWatcher)
	if !ok {
		t.Fatal("skills cannot watch the screen of the phone")
	}
	changed, stop, err := w.WatchScreen(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	dev := p.Device(fleet.PhoneID)
	if !slices.Contains(dev.Calls(), "ui.watch") {
		t.Fatal("the phone was not asked to tell of changes")
	}
	dev.Emit(deviceapi.EventUIChanged, map[string]any{"display": 0, "windowId": 1, "kind": "content"})
	select {
	case <-changed:
		t.Fatal("a change on another display was told")
	case <-time.After(100 * time.Millisecond):
	}
	for range 3 {
		dev.Emit(deviceapi.EventUIChanged, map[string]any{"display": 3, "windowId": 2, "kind": "window"})
	}
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Fatal("no word of a change")
	}
	stop()
	for {
		select {
		case _, ok := <-changed:
			if !ok {
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a stopped watch goes on")
		}
	}
}

func TestTheCauseOfARefusalIsLogged(t *testing.T) {
	t.Parallel()
	m, dev := fleetDevice(t)
	var log bytes.Buffer
	ad := agentDevices{m: m, log: slog.New(slog.NewTextHandler(&log, nil))}
	dev.Handle("tasks.list", func(*deviceapitest.Call) (any, error) {
		return nil, &deviceapi.Error{Code: "internal", Message: "window manager gone"}
	})
	_, err := ad.top(t.Context(), 0, false, true)
	if !errors.Is(err, agenttools.ErrDenied) || !strings.Contains(err.Error(), "try again") || strings.Contains(err.Error(), "window manager") {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "window manager gone") && !strings.Contains(log.String(), "internal") {
		t.Fatal(log.String())
	}
}

func TestOpeningChromiumShowsThePageItHas(t *testing.T) {
	t.Parallel()
	m, dev := fleetDevice(t)
	there := true
	var asked []int
	ad := agentDevices{m: m, front: func(_ context.Context, display int, _ func(agenttools.WebPage) bool) (bool, error) {
		asked = append(asked, display)
		return there, nil
	}}
	launches := func() int {
		n := 0
		for _, c := range dev.Calls() {
			if c == "display.launch" {
				n++
			}
		}
		return n
	}
	ctx := t.Context()
	for _, open := range []func() error{
		func() error { return ad.LaunchApp(ctx, 0, agenttools.Browser, 0) },
		func() error { return ad.Open(ctx, 0, agenttools.Open{Package: agenttools.Browser}) },
	} {
		asked, there = nil, true
		before := launches()
		if err := open(); err != nil || launches() != before || len(asked) != 1 {
			t.Fatal("an empty tab was opened over the page", err, asked)
		}
		there = false
		if err := open(); err != nil || launches() != before+1 {
			t.Fatal("Chromium without a page was not started", err)
		}
	}
	asked = nil
	if err := ad.LaunchApp(ctx, 0, "com.example.notes", 0); err != nil || len(asked) != 0 {
		t.Fatal(err, asked)
	}
}
