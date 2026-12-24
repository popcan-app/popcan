package devicesapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/browsers"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
)

type env struct {
	*apitest.Env
	p *fake.Provider
	m *fleet.Manager
	h *Handler
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvWith(t, Options{MaxStreams: 1})
}

func newEnvWith(t *testing.T, o Options) *env {
	t.Helper()
	e := apitest.New(t)
	p := fake.New(func() time.Time { return time.Unix(1_700_000_000, 0) })
	m := fleet.New(fleet.Options{Provider: p, Queries: e.Store.Q})
	t.Cleanup(func() {
		_ = m.Close()
		_ = p.Close()
	})
	if o.Policy == nil {
		o.Policy = apppolicy.New(e.Store.Q, time.Now)
	}
	if o.AppForwarding == nil {
		o.AppForwarding = &fakeForwarding{off: map[string]bool{}}
	}
	switch o.Browsers.(type) {
	case nil:
		w := browsers.New(browsers.Options{Fleet: m})
		t.Cleanup(func() { _ = w.Close() })
		o.Browsers = w
	case unwiredBrowsers:
		o.Browsers = nil
	}
	h := Register(e.API, m, o)
	e.Start()
	e.Owner()
	return &env{Env: e, p: p, m: m, h: h}
}

func (e *env) json(method, path, body string, want int, out any) {
	e.T.Helper()
	code, b := e.Do(method, path, body)
	if code != want {
		e.T.Fatalf("%s %s: %d %s", method, path, code, b)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(b), out); err != nil {
			e.T.Fatalf("%s %s: %v", method, path, err)
		}
	}
}

func (e *env) running() string {
	e.T.Helper()
	var d fleet.Device
	e.json(http.MethodPost, "/api/v1/device/start", "", http.StatusOK, &d)
	if d.State != devices.Running {
		e.T.Fatalf("not running: %+v", d)
	}
	return d.ID
}

func (e *env) raw(method, path string, body []byte) (int, http.Header, []byte) {
	e.T.Helper()
	req, _ := http.NewRequestWithContext(e.T.Context(), method, e.Server.URL+path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+e.Token)
	req.ContentLength = int64(len(body))
	res, err := e.Server.Client().Do(req)
	if err != nil {
		e.T.Fatal(err)
	}
	defer res.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(res.Body)
	return res.StatusCode, res.Header, buf.Bytes()
}

func TestDeviceLifecycle(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var d fleet.Device
	e.json(http.MethodGet, "/api/v1/device", "", http.StatusOK, &d)
	if d.ID != fleet.PhoneID {
		t.Fatalf("%+v", d)
	}
	e.json(http.MethodPost, "/api/v1/device/start", "", http.StatusOK, &d)
	if d.State != devices.Running {
		t.Fatal(d.State)
	}
	e.json(http.MethodPost, "/api/v1/device/restart", "", http.StatusOK, nil)
	e.json(http.MethodPatch, "/api/v1/device", `{"name":"Renamed"}`, http.StatusOK, &d)
	if d.Name != "Renamed" {
		t.Fatal(d.Name)
	}
	e.json(http.MethodPost, "/api/v1/device/snapshots", `{"name":"clean"}`, http.StatusConflict, nil)
	e.json(http.MethodPost, "/api/v1/device/stop", "", http.StatusOK, nil)
	var s Snapshot
	e.json(http.MethodPost, "/api/v1/device/snapshots", `{"name":"clean"}`, http.StatusOK, &s)
	var snaps []Snapshot
	e.json(http.MethodGet, "/api/v1/device/snapshots", "", http.StatusOK, &snaps)
	if len(snaps) != 1 || snaps[0].ID != s.ID {
		t.Fatalf("%+v", snaps)
	}
	e.json(http.MethodPost, "/api/v1/device/snapshots/"+s.ID+"/restore", "", http.StatusNoContent, nil)
	e.json(http.MethodDelete, "/api/v1/device/snapshots/"+s.ID, "", http.StatusNoContent, nil)
	e.json(http.MethodGet, "/api/v1/device/displays", "", http.StatusConflict, nil)
}

func TestHostileInput(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.running()
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPatch, "/api/v1/device", `{"name":"` + strings.Repeat("a", 65) + `"}`, http.StatusUnprocessableEntity},
		{http.MethodPost, "/api/v1/device/displays/0/tap", `{"x":-1,"y":5}`, http.StatusUnprocessableEntity},
		{http.MethodPost, "/api/v1/device/displays/0/key", `{"code":0}`, http.StatusUnprocessableEntity},
		{http.MethodGet, "/api/v1/device/apps/..%2Fetc/icon", "", http.StatusUnprocessableEntity},
		{http.MethodPost, "/api/v1/device/packages", `{"uploads":["../x"]}`, http.StatusUnprocessableEntity},
		{http.MethodPost, "/api/v1/device/ui/find", `{"selector":{"has":{"has":{"has":{"has":{"text":"x"}}}}}}`, http.StatusUnprocessableEntity},
		{http.MethodDelete, "/api/v1/device/displays/0", "", http.StatusConflict},
		{http.MethodGet, "/api/v1/device/displays/77/screenshot", "", http.StatusNotFound},
		{http.MethodPost, "/api/v1/device/notifications/missing/open", "", http.StatusNotFound},
		{http.MethodPost, "/api/v1/device/apps/com.example.notes/stop?user=1000", "", http.StatusUnprocessableEntity},
		{http.MethodDelete, "/api/v1/device/profiles/0", "", http.StatusUnprocessableEntity},
		{http.MethodPost, "/api/v1/device/profiles/0/apps", `{"package":"com.example.notes"}`, http.StatusUnprocessableEntity},
	} {
		if code, b := e.Do(c.method, c.path, c.body); code != c.want {
			t.Errorf("%s %s: %d %s", c.method, c.path, code, b)
		}
	}
}

func TestControl(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := e.running()
	dev := e.p.Device(id)
	base := "/api/v1/device"

	var st deviceapi.DeviceState
	e.json(http.MethodGet, base+"/state", "", http.StatusOK, &st)
	if st.Locales != "en-US" {
		t.Fatalf("%+v", st)
	}
	e.json(http.MethodPatch, base+"/settings", `{"rotation":"1","theme":{"dark":true},"wifi":false,"reset":["battery"]}`, http.StatusNoContent, nil)
	var disp deviceapi.Display
	e.json(http.MethodPost, base+"/displays", `{"width":720,"height":1280,"dpi":320}`, http.StatusOK, &disp)
	if disp.ID == 0 || !disp.Popcan {
		t.Fatalf("%+v", disp)
	}
	var displays []deviceapi.Display
	e.json(http.MethodGet, base+"/displays", "", http.StatusOK, &displays)
	if len(displays) != 2 {
		t.Fatalf("%+v", displays)
	}
	d := strconv.Itoa(disp.ID)
	code, hdr, png := e.raw(http.MethodGet, base+"/displays/"+d+"/screenshot", nil)
	if code != http.StatusOK || hdr.Get("Content-Type") != "image/png" || !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Fatalf("png: %d %s", code, hdr.Get("Content-Type"))
	}
	code, hdr, jpg := e.raw(http.MethodGet, base+"/displays/"+d+"/screenshot?format=jpeg&quality=50", nil)
	if code != http.StatusOK || hdr.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("jpeg: %d", code)
	}
	if _, err := jpeg.Decode(bytes.NewReader(jpg)); err != nil {
		t.Fatal(err)
	}
	e.json(http.MethodPost, base+"/displays/"+d+"/tap", `{"x":10,"y":20}`, http.StatusNoContent, nil)
	e.json(http.MethodPost, base+"/displays/"+d+"/swipe", `{"x1":10,"y1":20,"x2":10,"y2":800,"ms":200}`, http.StatusNoContent, nil)
	e.json(http.MethodPost, base+"/displays/"+d+"/key", `{"code":4}`, http.StatusNoContent, nil)
	e.json(http.MethodPost, base+"/text", `{"text":"hello"}`, http.StatusNoContent, nil)
	var tree deviceapi.Tree
	e.json(http.MethodGet, base+"/ui?compact=true", "", http.StatusOK, &tree)
	if len(tree.Windows) == 0 {
		t.Fatal("empty tree")
	}
	var nodes []deviceapi.Node
	e.json(http.MethodPost, base+"/ui/find", `{"selector":{"text":"Notes"}}`, http.StatusOK, &nodes)
	if len(nodes) == 0 {
		t.Fatal("not found")
	}
	e.json(http.MethodPost, base+"/ui/act", `{"text":"Notes","action":"click"}`, http.StatusOK, nil)
	var notes []deviceapi.Notification
	e.json(http.MethodGet, base+"/notifications", "", http.StatusOK, &notes)
	if len(notes) != 1 {
		t.Fatalf("%+v", notes)
	}
	key := url.PathEscape(notes[0].Key)
	e.json(http.MethodPost, base+"/notifications/"+key+"/action", `{"index":1,"inputs":{"text":"ok"}}`, http.StatusNoContent, nil)
	e.json(http.MethodDelete, base+"/notifications/"+key, "", http.StatusNoContent, nil)
	e.json(http.MethodDelete, base+"/displays/"+d, "", http.StatusNoContent, nil)
	var h Health
	e.json(http.MethodGet, base+"/health", "", http.StatusOK, &h)

	calls := dev.Calls()
	for _, m := range []string{"device.rotation", "display.create", "input.tap", "input.swipe", "input.key", "ime.commit", "ui.find", "notifications.action", "notifications.dismiss", "display.remove"} {
		if !slices.Contains(calls, m) {
			t.Errorf("device never saw %s (calls %v)", m, calls)
		}
	}
}

func TestMainScreenUnsupported(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := e.running()
	e.p.Device(id).Handle("display.screenshot", func(*deviceapitest.Call) (any, error) {
		return nil, &deviceapi.Error{Code: "not_found"}
	})
	if code, b := e.Do(http.MethodGet, "/api/v1/device/displays/0/screenshot", ""); code != http.StatusNotImplemented {
		t.Fatalf("%d %s", code, b)
	}
}

func TestAppsAndPackages(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.running()
	base := "/api/v1/device"
	var apps []deviceapi.App
	e.json(http.MethodGet, base+"/apps", "", http.StatusOK, &apps)
	if len(apps) != 2 {
		t.Fatalf("%+v", apps)
	}
	code, hdr, _ := e.raw(http.MethodGet, base+"/apps/com.example.notes/icon", nil)
	if code != http.StatusOK || hdr.Get("Content-Type") != "image/png" {
		t.Fatalf("icon %d", code)
	}
	e.json(http.MethodPost, base+"/apps/com.example.notes/launch", `{"display":0}`, http.StatusOK, nil)
	runs := func() bool {
		var list []deviceapi.App
		e.json(http.MethodGet, base+"/apps", "", http.StatusOK, &list)
		return slices.ContainsFunc(list, func(a deviceapi.App) bool { return a.Package == "com.example.notes" && a.Running })
	}
	if !runs() {
		t.Fatal("launched app does not run")
	}
	for _, a := range []string{"stop", "clear-cache", "clear-data"} {
		e.json(http.MethodPost, base+"/apps/com.example.notes/"+a, "", http.StatusNoContent, nil)
	}
	if runs() {
		t.Fatal("stopped app runs")
	}
	e.json(http.MethodPost, base+"/apps/com.example.gone/stop", "", http.StatusNotFound, nil)

	apk := bytes.Repeat([]byte{1}, 4096)
	code, _, b := e.raw(http.MethodPut, base+"/packages/uploads/tool?name=Tool.apk", apk)
	if code != http.StatusOK {
		t.Fatalf("upload %d %s", code, b)
	}
	var r InstallResult
	e.json(http.MethodPost, base+"/packages", `{"uploads":["tool"]}`, http.StatusOK, &r)
	if !r.Installed || r.Package != "com.example.tool" {
		t.Fatalf("%+v", r)
	}
	var pkgs []deviceapi.Package
	e.json(http.MethodGet, base+"/packages", "", http.StatusOK, &pkgs)
	if !slices.ContainsFunc(pkgs, func(p deviceapi.Package) bool { return p.Package == "com.example.tool" }) {
		t.Fatalf("%+v", pkgs)
	}
	e.json(http.MethodDelete, base+"/packages/com.example.tool", "", http.StatusNoContent, nil)

	if code, _, _ := e.raw(http.MethodPut, base+"/packages/uploads/bad%20id?name=x", apk); code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", code)
	}
	if code, _, _ := e.raw(http.MethodPut, base+"/packages/uploads/x?name=a%2Fb", apk); code != http.StatusBadRequest {
		t.Fatalf("slash name: %d", code)
	}
	if code, _, _ := e.raw(http.MethodPut, base+"/packages/uploads/x?name=x", nil); code != http.StatusBadRequest {
		t.Fatalf("empty: %d", code)
	}
	e.json(http.MethodPost, base+"/apps/com.example.notes/freeze", `{"frozen":true}`, http.StatusNotImplemented, nil)
	e.json(http.MethodGet, base+"/profiles", "", http.StatusNotImplemented, nil)
}

func TestProfilesAndFreeze(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	withFeatures(e, deviceapi.FeatureProfiles, deviceapi.FeatureAppFreeze)
	e.running()
	e.connected()
	base := "/api/v1/device"
	var prof deviceapi.AndroidProfile
	e.json(http.MethodPost, base+"/profiles", `{"name":"agent-1"}`, http.StatusOK, &prof)
	if prof.User <= 0 || !prof.Created || prof.Name != "agent-1" {
		t.Fatalf("%+v", prof)
	}
	var list []deviceapi.AndroidProfile
	e.json(http.MethodGet, base+"/profiles", "", http.StatusOK, &list)
	if len(list) < 2 {
		t.Fatalf("%+v", list)
	}
	u := strconv.Itoa(prof.User)
	e.json(http.MethodPost, base+"/profiles/"+u+"/apps", `{"package":"com.example.notes"}`, http.StatusNoContent, nil)
	e.json(http.MethodPost, base+"/apps/com.example.notes/stop?user="+u, "", http.StatusNoContent, nil)
	var frozen struct {
		PIDs []int `json:"pids"`
	}
	e.json(http.MethodPost, base+"/apps/com.example.notes/freeze?user="+u, `{"frozen":true}`, http.StatusOK, &frozen)
	e.json(http.MethodDelete, base+"/profiles/"+u, "", http.StatusNoContent, nil)
}

func TestScopes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.running()
	_, tok, err := e.Auth.CreateAPIToken(context.Background(), "reader", []string{"devices.read"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	if code, _ := e.Do(http.MethodGet, "/api/v1/device/state", ""); code != http.StatusOK {
		t.Fatalf("read: %d", code)
	}
	if code, _ := e.Do(http.MethodPost, "/api/v1/device/stop", ""); code != http.StatusForbidden {
		t.Fatalf("write: %d", code)
	}
	if code, _, _ := e.raw(http.MethodPut, "/api/v1/device/packages/uploads/x?name=x", []byte{1}); code != http.StatusForbidden {
		t.Fatalf("raw write: %d", code)
	}
	_, _, err = websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(e.Server.URL, "http")+"/api/v1/device/displays/0/stream", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + tok}}})
	if err == nil {
		t.Fatal("stream with read-only token")
	}
}

func dialStream(t *testing.T, e *env, path string, hdr http.Header) (*websocket.Conn, error) {
	t.Helper()
	ws, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(e.Server.URL, "http")+path, &websocket.DialOptions{HTTPHeader: hdr})
	return ws, err
}

func TestStream(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := e.running()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ws, err := dialStream(t, e, "/api/v1/device/displays/0/stream?fps=15&maxSize=640", http.Header{"Authorization": {"Bearer " + e.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	typ, b, err := ws.Read(ctx)
	if err != nil || typ != websocket.MessageText || !strings.Contains(string(b), `"size"`) {
		t.Fatalf("first: %v %s", err, b)
	}
	typ, b, err = ws.Read(ctx)
	if err != nil || typ != websocket.MessageBinary {
		t.Fatalf("frame: %v", err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(b)); err != nil {
		t.Fatal(err)
	}
	if _, err := dialStream(t, e, "/api/v1/device/displays/0/stream", http.Header{"Authorization": {"Bearer " + e.Token}}); err == nil {
		t.Fatal("second stream over the limit")
	}
	for _, m := range []string{`{"type":"tap","x":5,"y":6}`, `{"type":"rm -rf"}`, `{"type":"key","code":3}`} {
		if err := ws.Write(ctx, websocket.MessageText, []byte(m)); err != nil {
			t.Fatal(err)
		}
	}
	sawBad := false
	for !sawBad {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		sawBad = typ == websocket.MessageText && strings.Contains(string(b), "bad_input")
	}
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Contains(e.p.Device(id).Calls(), "input.key") {
		if time.Now().After(deadline) {
			t.Fatal("input never reached the device")
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = ws.Close(websocket.StatusNormalClosure, "")
}

func TestStreamAuth(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.running()
	path := "/api/v1/device/displays/0/stream"
	if _, err := dialStream(t, e, path, nil); err == nil {
		t.Fatal("anonymous stream")
	}
	cookie := "popcan_session=" + e.Token
	if _, err := dialStream(t, e, path, http.Header{"Cookie": {cookie}, "Origin": {"https://evil.example"}}); err == nil {
		t.Fatal("cross-origin stream")
	}
	if _, err := dialStream(t, e, path+"?fps=1000", http.Header{"Authorization": {"Bearer " + e.Token}}); err == nil {
		t.Fatal("fps over the cap")
	}
	ws, err := dialStream(t, e, path, http.Header{"Cookie": {cookie}, "Origin": {e.Server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	_ = ws.CloseNow()
}

func TestStreamUnsupportedMain(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := e.running()
	e.p.Device(id).Handle("display.screenshot", func(*deviceapitest.Call) (any, error) {
		return nil, &deviceapi.Error{Code: "unsupported"}
	})
	ws, err := dialStream(t, e, "/api/v1/device/displays/0/stream", http.Header{"Authorization": {"Bearer " + e.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	_, b, err := ws.Read(t.Context())
	if err != nil || !strings.Contains(string(b), `"unsupported"`) {
		t.Fatalf("%v %s", err, b)
	}
}

func TestErrMapping(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err  error
		want int
	}{
		{&deviceapi.Error{Code: "not_found"}, 404},
		{&deviceapi.Error{Code: "bad_params"}, 400},
		{&deviceapi.Error{Code: "unsupported"}, 501},
		{&deviceapi.Error{Code: "busy"}, 409},
		{&deviceapi.Error{Code: "not_ready"}, 503},
		{&deviceapi.Error{Code: "timeout"}, 504},
		{&deviceapi.Error{Code: "internal"}, 502},
		{devices.ErrNotFound, 404},
		{devices.ErrInvalid, 422},
		{devices.ErrState, 409},
		{fleet.ErrNotRunning, 409},
		{fleet.ErrBusy, 503},
		{deviceapi.ErrClosed, 502},
		{context.DeadlineExceeded, 504},
		{errors.New("secret path /x"), 500},
	} {
		var se huma.StatusError
		if !errors.As(Err(c.err), &se) || se.GetStatus() != c.want {
			t.Errorf("%v: %v", c.err, Err(c.err))
		}
	}
	if Err(nil) != nil {
		t.Fatal("nil")
	}
}

func TestParseStreamParams(t *testing.T) {
	t.Parallel()
	p, err := ParseStreamParams(url.Values{})
	if err != nil || p.FPS != 5 || p.Use != UseViewer {
		t.Fatal(p, err)
	}
	if p, _ := ParseStreamParams(url.Values{"fps": {"15"}, "use": {"agent"}}); p.Capped(FrameRates{Agent: 5}).FPS != 5 {
		t.Fatal(p)
	}
	if p.Capped(FrameRates{Viewer: 24}).FPS != 5 {
		t.Fatal(p)
	}
	for _, q := range []string{"fps=0", "use=x", "fps=16", "maxSize=-1", "maxSize=5000", "quality=5", "fps=x"} {
		v, _ := url.ParseQuery(q)
		if _, err := ParseStreamParams(v); err == nil {
			t.Errorf("%s accepted", q)
		}
	}
}

func FuzzDecodeInput(f *testing.F) {
	for _, s := range []string{`{"type":"tap","x":1,"y":2}`, `{"type":"touch","touch":[{"type":"down","pointers":[{"id":0,"x":1,"y":1}]}]}`, "{\"type\":\"text\",\"text\":\"\u202e\"}", `{}`, `[`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := DecodeInput(b)
		if err == nil {
			if _, err := DecodeInput(must(json.Marshal(m))); err != nil {
				t.Fatalf("round trip: %v", err)
			}
		}
	})
}

func FuzzParseStreamParams(f *testing.F) {
	for _, s := range []string{"fps=5", "use=agent", "maxSize=0&quality=95", "fps=-1", "fps=99999999999999999999"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := url.ParseQuery(s)
		if err != nil {
			return
		}
		p, err := ParseStreamParams(v)
		if err == nil && (p.FPS < 1 || p.FPS > maxFPS || p.MaxSize < 0 || p.Quality < 10 || p.Quality > 95 || (p.Use != UseViewer && p.Use != UseAgent) || p.Capped(FrameRates{}).FPS > p.FPS) {
			t.Fatalf("%+v", p)
		}
	})
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func TestAStartThatTheHostRefusesSaysWhy(t *testing.T) {
	t.Parallel()
	for err, want := range map[error]struct {
		status int
		says   string
	}{
		devices.ErrShared: {http.StatusConflict, "another phone"},
		devices.ErrHost:   {http.StatusServiceUnavailable, "binder"},
	} {
		se, ok := errors.AsType[huma.StatusError](Err(err))
		if !ok || se.GetStatus() != want.status || !strings.Contains(se.Error(), want.says) {
			t.Errorf("%v: %v", err, se)
		}
	}
}

func readSize(t *testing.T, ws *websocket.Conn) (w, h int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var n streamNotice
		if typ == websocket.MessageText && json.Unmarshal(b, &n) == nil && n.Type == "size" {
			return n.Width, n.Height
		}
	}
}

func TestStreamTellsDisplayPixels(t *testing.T) {
	t.Parallel()
	e := newEnvWith(t, Options{MaxStreams: 2})
	id := e.running()
	dev := e.p.Device(id)
	taps := make(chan string, 1)
	dev.Handle("input.tap", func(c *deviceapitest.Call) (any, error) {
		taps <- string(c.Params)
		return nil, nil
	})
	resize := func(w, h int) {
		dev.Update(func(s *deviceapitest.State) { s.Displays[0].Width, s.Displays[0].Height = w, h })
	}
	resize(1080, 2400)
	serve := map[string]func() *websocket.Conn{
		"panel": func() *websocket.Conn {
			ws, err := dialStream(t, e, "/api/v1/device/displays/0/stream?fps=15&maxSize=1280", http.Header{"Authorization": {"Bearer " + e.Token}})
			if err != nil {
				t.Fatal(err)
			}
			return ws
		},
		"help link": func() *websocket.Conn {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				e.h.Helper(r.Context(), w, r, 0, true, func() {})
			}))
			t.Cleanup(srv.Close)
			ws, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
			if err != nil {
				t.Fatal(err)
			}
			return ws
		},
	}
	for _, name := range []string{"panel", "help link"} {
		t.Run(name, func(t *testing.T) {
			resize(1080, 2400)
			ws := serve[name]()
			defer func() { _ = ws.Close(websocket.StatusNormalClosure, "") }()
			w, h := readSize(t, ws)
			if w != 1080 || h != 2400 {
				t.Fatalf("size %dx%d, want the display's 1080x2400", w, h)
			}
			if err := ws.Write(t.Context(), websocket.MessageText, fmt.Appendf(nil, `{"type":"tap","x":%d,"y":%d}`, w-1, h-1)); err != nil {
				t.Fatal(err)
			}
			if got := <-taps; !strings.Contains(got, `"x":1079`) || !strings.Contains(got, `"y":2399`) {
				t.Fatalf("tap %s", got)
			}
			resize(2400, 1080)
			if w, h := readSize(t, ws); w != 2400 || h != 1080 {
				t.Fatalf("turned: %dx%d", w, h)
			}
			resize(1200, 540)
			if w, h := readSize(t, ws); w != 1200 || h != 540 {
				t.Fatalf("same shape, other pixels: %dx%d", w, h)
			}
		})
	}
}
