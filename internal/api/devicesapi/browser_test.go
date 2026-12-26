package devicesapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

type unwiredBrowsers struct{}

func (unwiredBrowsers) OpenWindow(context.Context, int, string, bool, ...string) (deviceapi.BrowserWindow, bool, error) {
	return deviceapi.BrowserWindow{}, false, nil
}

func (unwiredBrowsers) CloseWindow(context.Context, int) error { return nil }

func TestBrowserWindows(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	withFeatures(e, deviceapi.FeatureBrowserClosed)
	id := e.running()
	e.connected()
	path := "/api/v1/device/displays/0/browser"
	var o BrowserOpened
	e.json(http.MethodPost, path, `{"url":"https://example.com/start","slot":"work-1"}`, http.StatusOK, &o)
	if !o.Created || !o.Watched || o.Display != 0 || o.Slot != "work-1" {
		t.Fatalf("%+v", o)
	}
	dev := e.p.Device(id)
	if tab := dev.State().Browsers[0]; tab.URL != "https://example.com/start" || tab.Slot != "work-1" {
		t.Fatalf("%+v", tab)
	}
	dev.BrowserGone(0)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if tab, ok := dev.State().Browsers[0]; ok && tab.Slot == "work-1" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("window not reopened")
		}
		time.Sleep(5 * time.Millisecond)
	}
	full := func(on bool) { dev.Update(func(st *deviceapitest.State) { st.BrowserFull = on }) }
	full(true)
	e.json(http.MethodPost, path, `{"url":"https://example.com/more","newWindow":true}`, http.StatusOK, &o)
	if o.Created || dev.State().Browsers[0].URL != "https://example.com/more" {
		t.Fatalf("%+v", o)
	}
	if code, b := e.Do(http.MethodPost, "/api/v1/device/displays/3/browser", `{"url":"https://example.com/"}`); code != http.StatusConflict || !strings.Contains(b, "takes no more windows") {
		t.Fatal(code, b)
	}
	full(false)
	e.json(http.MethodDelete, path, "", http.StatusNoContent, nil)
	if _, ok := dev.State().Browsers[0]; ok {
		t.Fatal("window not closed")
	}
	for _, body := range []string{
		`{"url":"javascript:alert(1)"}`,
		`{"url":"file:///sdcard/x"}`,
		`{"url":"about:blank"}`,
		`{"url":"https://example.com/` + strings.Repeat("a", 2100) + `"}`,
		`{"url":""}`,
		`{}`,
		`{"url":"https://example.com/\u0000"}`,
		`{"url":"https://example.com/","slot":"bad slot"}`,
	} {
		if code, b := e.Do(http.MethodPost, path, body); code != http.StatusUnprocessableEntity {
			t.Fatalf("%.60s: %d %s", body, code, b)
		}
	}
	e.json(http.MethodPost, "/api/v1/device/displays/-1/browser", `{"url":"https://example.com/"}`, http.StatusUnprocessableEntity, nil)
	e.json(http.MethodPost, "/api/v1/device/stop", "", http.StatusOK, nil)
	e.json(http.MethodPost, path, `{"url":"https://example.com/"}`, http.StatusConflict, nil)
}

func TestBrowserWindowsUnwired(t *testing.T) {
	t.Parallel()
	e := newEnvWith(t, Options{MaxStreams: 1, Browsers: unwiredBrowsers{}})
	e.running()
	path := "/api/v1/device/displays/0/browser"
	e.json(http.MethodPost, path, `{"url":"https://example.com/"}`, http.StatusNotImplemented, nil)
	e.json(http.MethodDelete, path, "", http.StatusNotImplemented, nil)
}

func TestBrowserWindowsNeedWriteScope(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.running()
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "reader", []string{"devices.read"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	path := "/api/v1/device/displays/0/browser"
	if code, _ := e.Do(http.MethodPost, path, `{"url":"https://example.com/"}`); code != http.StatusForbidden {
		t.Fatal(code)
	}
	if code, _ := e.Do(http.MethodDelete, path, ""); code != http.StatusForbidden {
		t.Fatal(code)
	}
	if code, _ := e.Do(http.MethodGet, "/api/v1/device/logs", ""); code == http.StatusForbidden {
		t.Fatal("logs need only devices.read")
	}
}
