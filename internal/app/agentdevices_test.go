package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/agenttoolstest"
	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestAgentDevicesConformance(t *testing.T) {
	agenttoolstest.Run(t, func(t *testing.T) agenttools.Devices {
		ctx := context.Background()
		st, err := store.Open(ctx, ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		p := fake.New(time.Now)
		m := fleet.New(fleet.Options{Provider: p, Queries: st.Q, Now: time.Now})
		t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = st.Close() })
		d, err := m.Create(ctx, fleet.CreateInput{Name: "Phone", Kind: devices.Phone})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Start(ctx, d.ID); err != nil {
			t.Fatal(err)
		}
		return agentDevices{m: m}
	})
}

func TestAgentDevicesHonourAppPolicy(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	p := fake.New(time.Now)
	m := fleet.New(fleet.Options{Provider: p, Queries: st.Q, Now: time.Now})
	t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = st.Close() })
	d, err := m.Create(ctx, fleet.CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	pol := apppolicy.New(st.Q, time.Now)
	ad := agentDevices{m: m, policy: pol}
	if _, err := ad.Screenshot(ctx, d.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := pol.SetAgentsAllowed(ctx, d.ID, "com.example.notes", false); err != nil {
		t.Fatal(err)
	}
	if err := ad.LaunchApp(ctx, d.ID, 0, "com.example.notes"); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("launch: %v", err)
	}
	if err := (agentDevices{m: m}).LaunchApp(ctx, d.ID, 0, "com.example.notes"); err != nil {
		t.Fatal(err)
	}
	if _, err := ad.Screenshot(ctx, d.ID, 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("screenshot: %v", err)
	}
	if _, err := ad.UITree(ctx, d.ID, 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("tree: %v", err)
	}
	if err := ad.Tap(ctx, d.ID, 0, 10, 10); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("tap: %v", err)
	}
	if err := ad.Text(ctx, d.ID, 5, "secret"); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("text on another display: %v", err)
	}
	if err := ad.Act(ctx, d.ID, 0, agenttools.Selector{Text: "Notes"}, agenttools.Action{Kind: "click"}); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("act: %v", err)
	}
	p.Device(d.ID).Handle("tasks.list", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "internal"} })
	if err := ad.Key(ctx, d.ID, 0, "back"); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("unknown top must deny: %v", err)
	}
	if err := pol.SetAgentsAllowed(ctx, d.ID, "com.example.notes", true); err != nil {
		t.Fatal(err)
	}
	if err := ad.Key(ctx, d.ID, 0, "back"); err != nil {
		t.Fatal(err)
	}
}

func TestSettleWaitsForQuietDisplayAndNetwork(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	p := fake.New(time.Now)
	m := fleet.New(fleet.Options{Provider: p, Queries: st.Q, Now: time.Now})
	t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = st.Close() })
	d, err := m.Create(ctx, fleet.CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	ring := traffic.NewRing(10)
	ad := agentDevices{m: m, ring: ring, times: settleTimes{first: 80 * time.Millisecond, quiet: 60 * time.Millisecond, net: 50 * time.Millisecond, max: 2 * time.Second}}
	if got := ad.Settle(ctx, d.ID, 0); got < 80*time.Millisecond || got > time.Second {
		t.Fatalf("quiet display settled after %v", got)
	}
	dev := p.Device(d.ID)
	go func() {
		for range 5 {
			time.Sleep(40 * time.Millisecond)
			dev.Emit(deviceapi.EventUIChanged, map[string]any{"display": 0, "windowId": 1, "kind": "content"})
			dev.Emit(deviceapi.EventUIChanged, map[string]any{"display": 3, "windowId": 2, "kind": "content"})
		}
		ring.Add(traffic.Flow{Device: d.ID})
	}()
	if got := ad.Settle(ctx, d.ID, 0); got < 240*time.Millisecond || got >= 2*time.Second {
		t.Fatalf("busy display settled after %v", got)
	}
	if !slices.Contains(dev.Calls(), "ui.watch") {
		t.Fatalf("ui.watch never called: %v", dev.Calls())
	}
}

func startedPhone(t *testing.T) (agentDevices, string, *deviceapitest.Server) {
	t.Helper()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	p := fake.New(time.Now)
	m := fleet.New(fleet.Options{Provider: p, Queries: st.Q, Now: time.Now})
	t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = st.Close() })
	d, err := m.Create(ctx, fleet.CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	return agentDevices{m: m}, d.ID, p.Device(d.ID)
}

func TestScreenshotIsInDisplayPixels(t *testing.T) {
	ad, id, dev := startedPhone(t)
	var asked int
	h := dev.Handler("display.screenshot")
	dev.Handle("display.screenshot", func(c *deviceapitest.Call) (any, error) {
		var p struct {
			MaxSize int `json:"maxSize"`
		}
		_ = json.Unmarshal(c.Params, &p)
		asked = p.MaxSize
		return h(c)
	})
	img, err := ad.Screenshot(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if img.Width != 1080 || img.Height != 2400 || asked != 2400 {
		t.Fatalf("%dx%d, asked for %d", img.Width, img.Height, asked)
	}
	dev.Update(func(s *deviceapitest.State) { s.Displays[0].Width, s.Displays[0].Height = 4000, 6000 })
	if img, err = ad.Screenshot(t.Context(), id, 0); err != nil {
		t.Fatal(err)
	}
	if img.Width != 4000 || img.Height != 6000 || asked >= 4096 || asked*asked*2/3*16/3 > deviceapi.FrameMaxLine {
		t.Fatalf("%dx%d, asked for %d", img.Width, img.Height, asked)
	}
}

func TestShotSideFitsTheLine(t *testing.T) {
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
	ad, id, dev := startedPhone(t)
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
		if err := ad.Act(t.Context(), id, 0, sel, agenttools.Action{Kind: "scroll", Direction: tc.dir}); err != nil {
			t.Fatalf("%q: %v", tc.dir, err)
		}
		tc.want.MS, tc.want.Wait = scrollSwipeMs, true
		if len(swipes) != 1 || swipes[0] != tc.want || acts != tc.acts {
			t.Fatalf("%q: swipes %+v, %d accessibility tries", tc.dir, swipes, acts)
		}
	}
	err := ad.Act(t.Context(), id, 0, agenttools.Selector{Text: "Notes"}, agenttools.Action{Kind: "click"})
	if !errors.Is(err, agenttools.ErrRejected) || errors.Is(err, agenttools.ErrUnavailable) || !strings.Contains(err.Error(), "refused click") {
		t.Fatalf("click: %v", err)
	}
	dev.Handle("input.swipe", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "rejected"} })
	dev.Handle("input.tap", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "rejected"} })
	if err := ad.Tap(t.Context(), id, 0, 1, 1); !errors.Is(err, agenttools.ErrRejected) || errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatalf("tap: %v", err)
	}
	if err := ad.Act(t.Context(), id, 0, sel, agenttools.Action{Kind: "scroll", Direction: "left"}); !errors.Is(err, agenttools.ErrRejected) || errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatalf("refused swipe: %v", err)
	}
	for _, tc := range []struct {
		o    deviceapi.Obscured
		want string
	}{
		{deviceapi.Obscured{UID: 1000, Window: "Dim Layer for - Task=42#153"}, `because the system window "Dim Layer for - Task=42#153" (uid 1000) still covered`},
		{deviceapi.Obscured{UID: 1000}, "because a system window (uid 1000) still covered"},
		{deviceapi.Obscured{UID: 1001000, Window: "Dim Layer for - Task=7#9"}, `because the system window "Dim Layer for - Task=7#9" (uid 1001000) still covered`},
		{deviceapi.Obscured{UID: 10090, Package: "com.example.bubble", Window: "Bubble"}, "because a window of com.example.bubble (uid 10090) covers that point; the device does not wait"},
		{deviceapi.Obscured{UID: 10090, Window: "Do this"}, "because a window of uid 10090 covers that point; the device does not wait"},
	} {
		dev.Handle("input.tap", func(*deviceapitest.Call) (any, error) {
			return nil, &deviceapi.Error{Code: "rejected", Obscured: &tc.o}
		})
		err := ad.Tap(t.Context(), id, 0, 1, 1)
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
		err := ad.Act(t.Context(), id, 0, sel, act)
		if !errors.Is(err, agenttools.ErrRejected) || !strings.Contains(err.Error(), `the system window "Dim Layer for - Task=42#153"`) || strings.Contains(err.Error(), "the element refused") {
			t.Fatalf("%s %s under a cover: %v", act.Kind, act.Direction, err)
		}
	}
}

func TestScrollWithoutAMatchIsNotFound(t *testing.T) {
	ad, id, dev := startedPhone(t)
	dev.Handle("ui.act", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "rejected"} })
	err := ad.Act(t.Context(), id, 0, agenttools.Selector{Resource: "com.example.notes:id/none"}, agenttools.Action{Kind: "scroll", Direction: "left"})
	if !errors.Is(err, agenttools.ErrNotFound) || errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatalf("%v", err)
	}
}

func TestUITreeOrdersWindowsWithTheirBounds(t *testing.T) {
	ad, id, dev := startedPhone(t)
	dev.Update(func(s *deviceapitest.State) {
		app := s.Windows[0]
		s.Windows = []deviceapi.Window{
			{WindowID: 7, Display: 0, Type: "system", Bounds: []int{0, 0, 1080, 80}, Package: "com.android.systemui", Nodes: []deviceapi.Node{{Ref: "w7:0", Class: "android.view.View", Bounds: []int{0, 0, 1080, 80}}}},
			{WindowID: 8, Display: 0, Type: "application", Bounds: []int{0, 0, 1080, 2400}, Package: "com.example.other"},
			app,
			{WindowID: 9, Display: 0, Type: "input_method", Bounds: []int{0, 1600, 1080, 2400}, Package: "app.popcan.device"},
		}
		s.Windows[2].Bounds = []int{0, 80, 1080, 2320}
	})
	dev.Handle("ui.tree", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"windows": dev.State().Windows, "truncated": true}, nil
	})
	root, err := ad.UITree(t.Context(), id, 0)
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
}
