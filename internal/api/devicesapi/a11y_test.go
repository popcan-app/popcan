package devicesapi

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/fixes"
	"github.com/popcan-app/popcan/internal/mirror"
)

type a11yMsg struct {
	Type     string               `json:"type"`
	Source   string               `json:"source"`
	ReadOnly bool                 `json:"readOnly"`
	Agent    string               `json:"agent"`
	Seq      int                  `json:"seq"`
	Code     string               `json:"code"`
	Paused   string               `json:"paused"`
	App      string               `json:"app"`
	Text     string               `json:"text"`
	ID       string               `json:"id"`
	Commands []fixes.VoiceCommand `json:"commands"`
	Windows  []struct {
		Kind  string `json:"kind"`
		App   string `json:"app"`
		Nodes []struct {
			ID   string `json:"id"`
			Role string `json:"role"`
			Name string `json:"name"`
		} `json:"nodes"`
	} `json:"windows"`
}

type a11yConn struct {
	t  *testing.T
	ws *websocket.Conn
}

func dialA11y(t *testing.T, e *env) *a11yConn {
	t.Helper()
	ws, err := dialStream(t, e, "/api/v1/device/displays/0/a11y", http.Header{"Authorization": {"Bearer " + e.Token}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	return &a11yConn{t: t, ws: ws}
}

func (c *a11yConn) until(typ string) a11yMsg {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 10*time.Second)
	defer cancel()
	for {
		_, b, err := c.ws.Read(ctx)
		if err != nil {
			c.t.Fatalf("waiting for %s: %v", typ, err)
		}
		var m a11yMsg
		if err := json.Unmarshal(b, &m); err != nil {
			c.t.Fatal(err)
		}
		if m.Type == typ {
			return m
		}
	}
}

func (c *a11yConn) send(v string) {
	c.t.Helper()
	if err := c.ws.Write(c.t.Context(), websocket.MessageText, []byte(v)); err != nil {
		c.t.Fatal(err)
	}
}

func a11yEnv(t *testing.T, o Options, features ...string) (*env, string) {
	t.Helper()
	o.MaxStreams = 2
	if o.A11yOn == nil {
		o.A11yOn = func(context.Context) bool { return true }
	}
	e := newEnvWith(t, o)
	if len(features) > 0 {
		withFeatures(e, features...)
	}
	return e, e.running()
}

func TestA11yMirrorsTheTreeAndChecksEveryAct(t *testing.T) {
	t.Parallel()
	e, id := a11yEnv(t, Options{})
	c := dialA11y(t, e)
	if st := c.until("state"); st.Source != "tree" || st.ReadOnly {
		t.Fatalf("state %+v", st)
	}
	s := c.until("screen")
	if len(s.Windows) != 1 || s.Windows[0].Kind != "app" || len(s.Windows[0].Nodes) != 2 || s.Windows[0].Nodes[0].Name != "Notes" {
		t.Fatalf("screen %+v", s)
	}
	c.send(`{"type":"act","seq":1,"id":"w1:0.0","role":"button","name":"Notes","action":"click"}`)
	if m := c.until("done"); m.Seq != 1 {
		t.Fatalf("%+v", m)
	}
	if !slices.Contains(e.p.Device(id).Calls(), "ui.act") {
		t.Fatal("no ui.act")
	}
	c.send(`{"type":"act","seq":2,"id":"w1:0.0","role":"button","name":"Delete all","action":"click"}`)
	if m := c.until("error"); m.Seq != 2 || m.Code != "stale" {
		t.Fatalf("%+v", m)
	}
	c.send(`{"type":"act","seq":3,"id":"w1:9","role":"button","name":"Notes","action":"click"}`)
	if m := c.until("error"); m.Code != "not_found" {
		t.Fatalf("%+v", m)
	}
	c.send(`{"type":"act","seq":4,"id":"w1:0.0","role":"button","name":"Notes","action":"expand"}`)
	if m := c.until("error"); m.Code != "unsupported" {
		t.Fatalf("%+v", m)
	}
	c.send(`{"type":"act","seq":5,"id":"w1:0.0","action":"eval"}`)
	if m := c.until("error"); m.Code != "bad_input" {
		t.Fatalf("%+v", m)
	}
	c.send(`{"type":"global","seq":6,"action":"home"}`)
	if m := c.until("done"); m.Seq != 6 || !slices.Contains(e.p.Device(id).Calls(), "input.key") {
		t.Fatalf("%+v", m)
	}
}

func TestA11yOnlyReadsWhileAnAgentHoldsTheDisplay(t *testing.T) {
	t.Parallel()
	var held atomic.Bool
	held.Store(true)
	var present atomic.Int32
	e, _ := a11yEnv(t, Options{
		Holder:  func(int) (string, bool) { return "Helper", held.Load() },
		Present: func(int) { present.Add(1) },
	})
	c := dialA11y(t, e)
	if st := c.until("state"); !st.ReadOnly || st.Agent != "Helper" {
		t.Fatalf("state %+v", st)
	}
	c.until("screen")
	c.send(`{"type":"act","seq":1,"id":"w1:0.0","role":"button","name":"Notes","action":"click"}`)
	if m := c.until("error"); m.Code != "read_only" {
		t.Fatalf("%+v", m)
	}
	c.send(`{"type":"presence","focused":true}`)
	held.Store(false)
	if st := c.until("state"); st.ReadOnly {
		t.Fatalf("state %+v", st)
	}
	if present.Load() == 0 {
		t.Fatal("presence not heard")
	}
}

func TestA11yShowsNothingOfExcludedAppsAndNeedsTheMode(t *testing.T) {
	t.Parallel()
	e, _ := a11yEnv(t, Options{Excluded: func(context.Context) []string { return []string{"app.popcan.device"} }, Repair: fakeRepair{}})
	c := dialA11y(t, e)
	if s := c.until("screen"); s.Paused != "excluded" || s.App != "app.popcan.device" || len(s.Windows) != 0 {
		t.Fatalf("%+v", s)
	}
	c.send(`{"type":"act","seq":1,"id":"w1:0.0","role":"button","name":"Notes","action":"click"}`)
	if m := c.until("error"); m.Code != "read_only" {
		t.Fatalf("%+v", m)
	}
	c.send(`{"type":"recognize","seq":2}`)
	if m := c.until("error"); m.Seq != 2 || m.Code != "read_only" {
		t.Fatalf("an excluded app's screen went to a model: %+v", m)
	}

	off, _ := a11yEnv(t, Options{A11yOn: func(context.Context) bool { return false }})
	if _, err := dialStream(t, off, "/api/v1/device/displays/0/a11y", http.Header{"Authorization": {"Bearer " + off.Token}}); err == nil {
		t.Fatal("socket open while accessibility mode is off")
	}
}

func TestA11yUsesTheBridgeWhenThePhoneHasIt(t *testing.T) {
	t.Parallel()
	e, id := a11yEnv(t, Options{}, deviceapi.FeatureUIBridge)
	dev := e.p.Device(id)
	var acted atomic.Value
	dev.Handle("ui.subscribe", func(call *deviceapitest.Call) (any, error) {
		var p struct {
			Display int  `json:"display"`
			On      bool `json:"on"`
		}
		_ = json.Unmarshal(call.Params, &p)
		if p.On {
			call.After(func() {
				dev.Emit("ui.snapshot", map[string]any{
					"display": 0, "seq": 1, "truncated": false,
					"windows": []any{map[string]any{"windowId": 1, "display": 0, "type": "application", "layer": 1, "package": "com.example.notes"}},
					"nodes": []any{
						map[string]any{"nodeId": "w1:a", "windowId": 1, "role": "textbox", "name": "Password", "password": true, "textLength": 6, "text": "secret"},
						map[string]any{"nodeId": "w1:b", "windowId": 1, "role": "button", "name": "Sign in\u202e"},
					},
				})
				dev.Emit("ui.announce", map[string]any{"display": 0, "kind": "toast", "politeness": "polite", "text": "Saved"})
			})
		}
		return map[string]any{"displays": []int{0}}, nil
	})
	dev.Handle("ui.act", func(call *deviceapitest.Call) (any, error) {
		acted.Store(string(call.Params))
		return map[string]string{"nodeId": "w1:b", "via": "accessibility"}, nil
	})
	c := dialA11y(t, e)
	if st := c.until("state"); st.Source != "bridge" {
		t.Fatalf("%+v", st)
	}
	if a := c.until("announce"); a.Text != "Saved" {
		t.Fatalf("%+v", a)
	}
	s := c.until("screen")
	if len(s.Windows) != 1 || s.Windows[0].App != "Notes" || len(s.Windows[0].Nodes) != 2 || s.Windows[0].Nodes[1].Name != "Sign in" {
		t.Fatalf("%+v", s)
	}
	c.send(`{"type":"act","seq":1,"id":"w1:b","role":"button","name":"Sign in","action":"click"}`)
	c.until("done")
	if a, _ := acted.Load().(string); !strings.Contains(a, `"nodeId":"w1:b"`) || strings.Contains(a, `"ref"`) {
		t.Fatalf("act %s", a)
	}
	_ = c.ws.Close(websocket.StatusNormalClosure, "")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if n := len(slices.DeleteFunc(dev.Calls(), func(s string) bool { return s != "ui.subscribe" })); n >= 2 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the subscription was not ended")
}

func TestA11yFocusMovesTheAccessibilityFocusAndShowsTheElement(t *testing.T) {
	t.Parallel()
	e, id := a11yEnv(t, Options{}, deviceapi.FeatureUIBridge)
	dev := e.p.Device(id)
	dev.Handle("ui.subscribe", func(call *deviceapitest.Call) (any, error) {
		var p struct {
			On bool `json:"on"`
		}
		_ = json.Unmarshal(call.Params, &p)
		if p.On {
			call.After(func() {
				dev.Emit("ui.snapshot", map[string]any{
					"display": 0, "seq": 1, "truncated": false,
					"windows": []any{map[string]any{"windowId": 1, "display": 0, "type": "application", "layer": 1, "package": "com.example.notes"}},
					"nodes":   []any{map[string]any{"nodeId": "w1:b", "windowId": 1, "role": "button", "name": "Send"}},
				})
			})
		}
		return map[string]any{"displays": []int{0}}, nil
	})
	var mu sync.Mutex
	var acts []string
	dev.Handle("ui.act", func(call *deviceapitest.Call) (any, error) {
		var p struct {
			NodeID string `json:"nodeId"`
			Action string `json:"action"`
		}
		_ = json.Unmarshal(call.Params, &p)
		mu.Lock()
		acts = append(acts, p.NodeID+" "+p.Action)
		mu.Unlock()
		return map[string]string{"nodeId": p.NodeID, "via": "accessibility"}, nil
	})
	c := dialA11y(t, e)
	c.until("screen")
	c.send(`{"type":"act","seq":1,"id":"w1:b","role":"button","name":"Send","action":"focus"}`)
	c.until("done")
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(acts, []string{"w1:b accessibilityFocus", "w1:b showOnScreen"}) {
		t.Fatalf("%v", acts)
	}
}

func TestA11yRenewsTheLeaseAndPassesNotificationChanges(t *testing.T) {
	t.Parallel()
	if renewEvery(0) != 0 || renewEvery(30*time.Second) != 10*time.Second || renewEvery(time.Hour) != a11yRenewMax || renewEvery(time.Millisecond) != a11yRenewMin {
		t.Fatal("renew interval")
	}
	e, id := a11yEnv(t, Options{}, deviceapi.FeatureUIBridge)
	dev := e.p.Device(id)
	var renewed atomic.Int32
	dev.Handle("ui.subscribe", func(call *deviceapitest.Call) (any, error) {
		var p struct {
			On    bool `json:"on"`
			Renew bool `json:"renew"`
		}
		_ = json.Unmarshal(call.Params, &p)
		if p.Renew {
			renewed.Add(1)
		}
		return map[string]any{"displays": []int{0}, "leaseMs": 3000}, nil
	})
	c := dialA11y(t, e)
	c.until("state")
	deadline := time.Now().Add(5 * time.Second)
	for renewed.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("renewed %d times", renewed.Load())
		}
		time.Sleep(50 * time.Millisecond)
	}
	dev.Emit("notification.posted", map[string]any{"key": "k1", "package": "com.example.chat", "postTime": 1})
	c.until("notifications")
	_ = c.ws.Close(websocket.StatusNormalClosure, "")
}

func TestA11yInputIsChecked(t *testing.T) {
	t.Parallel()
	v := 1.0
	for _, bad := range []string{
		`{"type":"eval"}`, `{"type":"global","action":"powerDialog"}`, `{"type":"act","id":"","action":"click"}`,
		`{"type":"act","id":"a","action":"setProgress"}`, `{"type":"act","id":"a","action":"click","customId":1}`, `{"type":"act","seq":-1,"id":"a","action":"click"}`,
	} {
		if _, err := DecodeA11yIn([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	m, err := DecodeA11yIn([]byte(`{"type":"act","id":"w1:2","role":"slider","name":"Volume","action":"setProgress","value":1}`))
	if err != nil || m.Value == nil || *m.Value != v {
		t.Fatalf("%+v %v", m, err)
	}
}

type fakeRepair struct {
	fixes []fixes.Fix
}

func (f fakeRepair) Of(context.Context, string) ([]fixes.Fix, error) { return f.fixes, nil }
func (fakeRepair) Guesses(context.Context, string, int64) map[string]string {
	return nil
}
func (fakeRepair) Guess(context.Context, fixes.GuessRequest) {}
func (fakeRepair) Recognize(_ context.Context, _ []byte, w, h int) ([]mirror.Node, error) {
	return []mirror.Node{{ID: "s:1", Role: "button", Name: "Play", Bounds: []int{0, 0, w / 2, h / 2}, Origin: mirror.OriginSynthetic}}, nil
}
func (fakeRepair) Guessing(context.Context) bool    { return true }
func (fakeRepair) Recognizing(context.Context) bool { return true }

func TestA11yRepairsScreensTheOwnerFixed(t *testing.T) {
	t.Parallel()
	r := fakeRepair{fixes: []fixes.Fix{
		{ID: "fix_1", Kind: fixes.Rename, Target: "t:button:Notes", Name: "My notes"},
		{ID: "fix_2", Kind: fixes.Command, Phrase: "next", Gesture: &fixes.Gesture{Kind: "swipe", X: 0.9, Y: 0.5, X2: 0.1, Y2: 0.5}},
	}}
	e, id := a11yEnv(t, Options{Repair: r})
	c := dialA11y(t, e)
	s := c.until("screen")
	if s.Windows[0].Nodes[0].Name != "My notes" || len(s.Commands) != 1 || s.Commands[0].Phrase != "next" {
		t.Fatalf("screen %+v", s)
	}
	c.send(`{"type":"act","seq":1,"id":"w1:0.0","role":"button","name":"My notes","action":"click"}`)
	if m := c.until("done"); m.Seq != 1 {
		t.Fatalf("%+v", m)
	}
	c.send(`{"type":"gesture","seq":2,"gesture":{"kind":"swipe","x":0.9,"y":0.5,"x2":0.1,"y2":0.5}}`)
	if m := c.until("done"); m.Seq != 2 || !slices.Contains(e.p.Device(id).Calls(), "input.swipe") {
		t.Fatalf("%+v", m)
	}
	c.send(`{"type":"recognize","seq":3}`)
	if m := c.until("done"); m.Seq != 3 {
		t.Fatalf("%+v", m)
	}
	for {
		s = c.until("screen")
		if n := s.Windows[0].Nodes; len(n) > 2 && n[len(n)-1].ID == "s:1" {
			break
		}
	}
	c.send(`{"type":"act","seq":4,"id":"s:1","role":"button","name":"Play","action":"click"}`)
	if m := c.until("done"); m.Seq != 4 || !slices.Contains(e.p.Device(id).Calls(), "input.tap") {
		t.Fatalf("%+v", m)
	}
	for _, bad := range []string{`{"type":"gesture","gesture":{"kind":"tap","x":3,"y":0}}`, `{"type":"gesture"}`} {
		if _, err := DecodeA11yIn([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestABlackScreenIsProtectedOnlyOnAnOlderPhone(t *testing.T) {
	t.Parallel()
	var black bytes.Buffer
	if err := png.Encode(&black, image.NewGray(image.Rect(0, 0, 90, 200))); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		features []string
		want     string
	}{
		"older": {[]string{"screenshots"}, "error"},
		"newer": {[]string{"screenshots", deviceapi.FeatureProtectedWindows}, "done"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, id := a11yEnv(t, Options{Repair: fakeRepair{}}, c.features...)
			e.p.Device(id).Handle("display.screenshot", func(*deviceapitest.Call) (any, error) {
				return map[string]any{"id": 0, "width": 90, "height": 200, "png": black.Bytes()}, nil
			})
			s := dialA11y(t, e)
			s.until("screen")
			s.send(`{"type":"recognize","seq":1}`)
			if m := s.until(c.want); m.Seq != 1 || c.want == "error" && m.Code != "secure" {
				t.Fatalf("%+v", m)
			}
		})
	}
}
