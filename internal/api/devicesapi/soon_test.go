package devicesapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
)

type farProvider struct{ *fake.Provider }

type farVolumes struct{ devices.VolumeKeeper }

func (farVolumes) DataVolume(string) string { return "" }

func (p farProvider) Volumes(context.Context) (devices.VolumeKeeper, error) {
	return farVolumes{p.Provider}, nil
}

func readAt(e *env, path string) string {
	e.T.Helper()
	req, _ := http.NewRequestWithContext(e.T.Context(), http.MethodGet, e.Server.URL+path, nil)
	req.Header.Set("Authorization", "Bearer "+e.Token)
	res, err := e.Server.Client().Do(req)
	if err != nil {
		e.T.Fatal(err)
	}
	_ = res.Body.Close()
	return res.Header.Get("X-Popcan-Read-At")
}

func TestThePanelReadsWhatWasKnownWhileTheLineBreaks(t *testing.T) {
	t.Parallel()
	reads := map[string]string{
		"/api/v1/device/apps": "apps.list", "/api/v1/device/packages?thirdParty=true": "packages.list", "/api/v1/device/state": "device.state",
		"/api/v1/device/storage": "device.storage", "/api/v1/device/notifications": "notifications.list",
	}
	for path, method := range reads {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			e := newEnvOn(t, Options{MaxStreams: 1}, func(p *fake.Provider) devices.Provider { return farProvider{p} })
			withFeatures(e, deviceapi.FeatureStorage)
			dev := e.p.Device(e.running())
			e.connected()
			healthy, broken := dev.Handler(method), make(chan struct{})
			hang := func(call *deviceapitest.Call) (any, error) {
				<-broken
				return healthy(call)
			}
			t.Cleanup(func() { close(broken) })
			e.h.soon = 50 * time.Millisecond
			dev.Handle(method, hang)
			if code, b := e.Do(http.MethodGet, path, ""); code != http.StatusGatewayTimeout || !strings.Contains(b, "does not answer at the moment") {
				t.Fatalf("nothing known: %d %s", code, b)
			}
			dev.Handle(method, healthy)
			e.h.soon = 20 * time.Second
			code, known := e.Do(http.MethodGet, path, "")
			if code != http.StatusOK {
				t.Fatal(code, known)
			}
			dev.Handle(method, hang)
			e.h.soon = 50 * time.Millisecond
			if code, b := e.Do(http.MethodGet, path, ""); code != http.StatusOK || b != known {
				t.Fatalf("%d %s, want %s", code, b, known)
			}
			if at, err := strconv.ParseInt(readAt(e, path), 10, 64); err != nil || time.Since(time.Unix(at, 0)) > time.Minute {
				t.Fatalf("the panel cannot tell that this is old: %d %v", at, err)
			}
			dev.Handle(method, healthy)
			e.h.soon = 20 * time.Second
			if at := readAt(e, path); at != "" {
				t.Fatalf("a fresh answer is called old: %s", at)
			}
		})
	}
}

func TestWhatWasKnownIsForgottenOnceThePhoneIsOff(t *testing.T) {
	t.Parallel()
	e := newEnvOn(t, Options{MaxStreams: 1}, func(p *fake.Provider) devices.Provider { return farProvider{p} })
	e.running()
	e.json(http.MethodGet, "/api/v1/device/apps", "", http.StatusOK, nil)
	if _, ok := e.h.lately.known("apps false"); !ok {
		t.Fatal("nothing was kept")
	}
	e.json(http.MethodPost, "/api/v1/device/stop", "", http.StatusOK, nil)
	e.json(http.MethodGet, "/api/v1/device/apps", "", http.StatusConflict, nil)
	if _, ok := e.h.lately.known("apps false"); ok {
		t.Fatal("the list of a phone that is off stays")
	}
}

func TestAnOlderReadDoesNotReplaceANewerOne(t *testing.T) {
	t.Parallel()
	var l lately
	a, b := l.begin(), l.begin()
	l.keep("apps", b, "new")
	l.keep("apps", a, "old")
	if a, _ := l.known("apps"); a.v != "new" {
		t.Fatal(a)
	}
}

func TestOnlyThePanelIsToldWhatWasKnown(t *testing.T) {
	t.Parallel()
	for name, on := range map[string]func(*fake.Provider) devices.Provider{
		"here": func(p *fake.Provider) devices.Provider { return p },
		"far":  func(p *fake.Provider) devices.Provider { return farProvider{p} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnvOn(t, Options{MaxStreams: 1}, on)
			e.running()
			ctx := t.Context()
			if _, err := soon(ctx, e.h, "x", func(context.Context) (string, error) { return "old", nil }); err != nil {
				t.Fatal(err)
			}
			if _, ok := e.h.lately.known("x"); ok {
				t.Fatal("kept for somebody else than the panel")
			}
			if _, err := soon(ctx, e.h, "x", func(context.Context) (string, error) { return "", fleet.ErrAway }); err == nil {
				t.Fatal("no reason")
			}
		})
	}
}
