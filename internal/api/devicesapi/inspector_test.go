package devicesapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
)

type fwd struct {
	mu  sync.Mutex
	off map[string]bool
}

func (f *fwd) DeviceForwarding(_ context.Context, id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.off[id]
}

func (f *fwd) SetDeviceForwarding(_ context.Context, id string, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.off[id] = !on
	return nil
}

var (
	jpegBytes = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F'}
	pngBytes  = []byte("\x89PNG\r\n\x1a\n\x00\x00")
)

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func withFeatures(e *env, features ...string) {
	e.p.SetInitial(func() deviceapitest.State {
		s := deviceapitest.Default()
		s.Features = append(s.Features, features...)
		s.Storage = &deviceapi.Storage{DataBytes: 3 << 30, DataTotal: 32 << 30}
		return s
	})
}

func (e *env) connected(id string) {
	e.T.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var h Health
		e.json(http.MethodGet, "/api/v1/devices/"+id+"/health", "", http.StatusOK, &h)
		if h.Connected {
			return
		}
		if time.Now().After(deadline) {
			e.T.Fatal("device never connected")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPrefs(t *testing.T) {
	f := &fwd{off: map[string]bool{}}
	e := newEnvWith(t, Options{MaxStreams: 2, Forwarding: f})
	withFeatures(e, deviceapi.FeatureSuppress)
	id := e.running()
	e.connected(id)
	base := "/api/v1/devices/" + id + "/prefs"
	var p Prefs
	e.json(http.MethodGet, base, "", http.StatusOK, &p)
	if p.Mode != fleet.ModeAlwaysOn || p.KeyboardMode != "device" || !p.ForwardNotifications || p.CameraMode != "test-card" || p.WakeForPush != fleet.WakeEvery30 || p.WakeMinutes != 3 || p.Wake.Active {
		t.Fatalf("defaults %+v", p)
	}
	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{"mode and idle", `{"mode":"on-demand","idleMinutes":15}`, http.StatusOK},
		{"keyboard passthrough", `{"keyboardMode":"passthrough"}`, http.StatusOK},
		{"notifications off", `{"forwardNotifications":false}`, http.StatusOK},
		{"camera", `{"camera":"front","cameraMode":"none"}`, http.StatusOK},
		{"wake every hour for five minutes", `{"wakeForPush":"every60","wakeMinutes":5}`, http.StatusOK},
		{"unknown wake interval", `{"wakeForPush":"every5"}`, http.StatusUnprocessableEntity},
		{"wake window too long", `{"wakeMinutes":45}`, http.StatusUnprocessableEntity},
		{"unknown mode", `{"mode":"turbo"}`, http.StatusUnprocessableEntity},
		{"idle too long", `{"idleMinutes":100000}`, http.StatusUnprocessableEntity},
		{"negative idle", `{"idleMinutes":-5}`, http.StatusUnprocessableEntity},
		{"bad keyboard", `{"keyboardMode":"raw"}`, http.StatusUnprocessableEntity},
		{"malformed", `{"mode":`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e.json(http.MethodPatch, base, tc.body, tc.want, nil)
		})
	}
	e.json(http.MethodGet, base, "", http.StatusOK, &p)
	want := Prefs{Mode: fleet.ModeOnDemand, IdleMinutes: 15, KeyboardMode: "passthrough", Camera: "front", CameraMode: "none", WakeForPush: fleet.WakeEvery60, WakeMinutes: 5, GrantPermissions: "default"}
	if p != want {
		t.Fatalf("stored %+v", p)
	}
	if s := e.p.Device(id).State().Suppressed; s == nil || !*s {
		t.Fatal("passthrough did not suppress the on-screen keyboard")
	}
	e.json(http.MethodPatch, base, `{"keyboardMode":"device"}`, http.StatusOK, nil)
	if s := e.p.Device(id).State().Suppressed; s == nil || *s {
		t.Fatal("device mode did not bring the on-screen keyboard back")
	}
	e.json(http.MethodGet, "/api/v1/devices/dnosuch/prefs", "", http.StatusNotFound, nil)
}

func TestPrefsWithoutSuppressFeature(t *testing.T) {
	e := newEnv(t)
	id := e.running()
	e.json(http.MethodPatch, "/api/v1/devices/"+id+"/prefs", `{"keyboardMode":"passthrough"}`, http.StatusOK, nil)
	if e.p.Device(id).State().Suppressed != nil {
		t.Fatal("ime.suppress sent to an image without the feature")
	}
	e.json(http.MethodPatch, "/api/v1/devices/"+id+"/prefs", `{"forwardNotifications":true}`, http.StatusNotImplemented, nil)
}

func TestCamera(t *testing.T) {
	e := newEnv(t)
	id := e.running()
	path := "/api/v1/devices/" + id + "/camera"
	for _, tc := range []struct {
		name   string
		body   string
		want   int
		source string
	}{
		{"picture", `{"camera":"back","source":"image","data":"` + b64(pngBytes) + `"}`, http.StatusNoContent, "image"},
		{"bars", `{"camera":"back","source":"bars"}`, http.StatusNoContent, "none"},
		{"black", `{"camera":"back","source":"black"}`, http.StatusNoContent, "image"},
		{"not an image", `{"camera":"back","source":"image","data":"` + b64([]byte("<svg onload=alert(1)>")) + `"}`, http.StatusUnprocessableEntity, ""},
		{"empty picture", `{"camera":"back","source":"image"}`, http.StatusUnprocessableEntity, ""},
		{"data with bars", `{"camera":"back","source":"bars","data":"` + b64(jpegBytes) + `"}`, http.StatusUnprocessableEntity, ""},
		{"unknown camera", `{"camera":"side","source":"bars"}`, http.StatusUnprocessableEntity, ""},
		{"unknown source", `{"camera":"back","source":"video"}`, http.StatusUnprocessableEntity, ""},
		{"bad base64", `{"camera":"back","source":"image","data":"%%%"}`, http.StatusUnprocessableEntity, ""},
		{"oversized", `{"camera":"back","source":"image","data":"` + b64(append(jpegBytes, make([]byte, maxCameraUpload)...)) + `"}`, http.StatusUnprocessableEntity, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, body := e.Do(http.MethodPost, path, tc.body)
			if code != tc.want && (tc.name != "oversized" || code != http.StatusRequestEntityTooLarge) {
				t.Fatalf("%d %s", code, body)
			}
			if tc.source == "" {
				return
			}
			var cams []deviceapi.Camera
			e.json(http.MethodGet, path, "", http.StatusOK, &cams)
			if cams[0].Camera != "back" || cams[0].Source != tc.source {
				t.Fatalf("%+v", cams)
			}
		})
	}
}

func TestStorage(t *testing.T) {
	e := newEnv(t)
	id := e.running()
	var st Storage
	e.json(http.MethodGet, "/api/v1/devices/"+id+"/storage", "", http.StatusOK, &st)
	if st.Source != "provider" || st.DataBytes != 1<<30 || st.DataTotal != 0 {
		t.Fatalf("provider %+v", st)
	}
	withFeatures(e, deviceapi.FeatureStorage)
	id2 := e.running()
	e.connected(id2)
	e.json(http.MethodGet, "/api/v1/devices/"+id2+"/storage", "", http.StatusOK, &st)
	if st.Source != "device" || st.DataTotal != 32<<30 {
		t.Fatalf("device %+v", st)
	}
	e.json(http.MethodGet, "/api/v1/devices/dnosuch/storage", "", http.StatusNotFound, nil)
}

func TestImageUpdate(t *testing.T) {
	e := newEnvWith(t, Options{MaxStreams: 1, UpdateHealth: 5 * time.Second})
	id := e.running()
	path := "/api/v1/devices/" + id + "/image/update"
	var u fleet.ImageUpdate
	e.json(http.MethodPost, path, "", http.StatusOK, &u)
	if u.Changed {
		t.Fatalf("nothing new %+v", u)
	}
	e.p.PublishImage(fake.DefaultImage, "sha256:fake0002", true)
	e.json(http.MethodPost, path, "", http.StatusOK, &u)
	if !u.Changed || u.To != "sha256:fake0002" || u.Snapshot == "" {
		t.Fatalf("update %+v", u)
	}
	e.p.PublishImage(fake.DefaultImage, "sha256:fake0003", false)
	e.json(http.MethodPost, path, "", http.StatusBadGateway, nil)
	var d fleet.Device
	e.json(http.MethodGet, "/api/v1/devices/"+id, "", http.StatusOK, &d)
	if d.ImageID != "sha256:fake0002" || d.State != "running" {
		t.Fatalf("after rollback %+v", d)
	}
}

func TestCameraFeed(t *testing.T) {
	e := newEnv(t)
	id := e.running()
	hdr := http.Header{"Authorization": {"Bearer " + e.Token}}
	if _, err := dialStream(t, e, "/api/v1/devices/"+id+"/camera/feed?camera=side", hdr); err == nil {
		t.Fatal("unknown camera accepted")
	}
	ws, err := dialStream(t, e, "/api/v1/devices/"+id+"/camera/feed?camera=back", hdr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	ctx := t.Context()
	if err := ws.Write(ctx, websocket.MessageBinary, pngBytes); err != nil {
		t.Fatal(err)
	}
	_, b, err := ws.Read(ctx)
	var n streamNotice
	if err != nil || json.Unmarshal(b, &n) != nil || n.Code != "bad_input" {
		t.Fatalf("png frame: %s %v", b, err)
	}
	if err := ws.Write(ctx, websocket.MessageBinary, jpegBytes); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for e.p.Device(id).State().FeedFrames < 1 {
		if time.Now().After(deadline) {
			t.Fatal("frame did not reach the device")
		}
		time.Sleep(time.Millisecond)
	}
	if err := ws.Write(ctx, websocket.MessageBinary, make([]byte, maxFeedFrame+1)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.Read(ctx); err == nil {
		t.Fatal("oversized frame kept the feed open")
	}
}

func TestInspectorScopes(t *testing.T) {
	e := newEnv(t)
	id := e.running()
	_, tok, err := e.Auth.CreateAPIToken(context.Background(), "reader", []string{"devices.read"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPatch, "/prefs", `{"mode":"eco"}`},
		{http.MethodPost, "/camera", `{"camera":"back","source":"bars"}`},
		{http.MethodPost, "/image/update", ""},
	} {
		if code, _ := e.Do(c.method, "/api/v1/devices/"+id+c.path, c.body); code != http.StatusForbidden {
			t.Fatalf("%s %s: %d", c.method, c.path, code)
		}
	}
	for _, p := range []string{"/prefs", "/camera", "/storage"} {
		if code, _ := e.Do(http.MethodGet, "/api/v1/devices/"+id+p, ""); code != http.StatusOK {
			t.Fatalf("read %s: %d", p, code)
		}
	}
	if _, err := dialStream(t, e, "/api/v1/devices/"+id+"/camera/feed?camera=back", http.Header{"Authorization": {"Bearer " + tok}}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("feed with a read-only token: %v", err)
	}
}
