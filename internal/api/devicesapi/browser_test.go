package devicesapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

type unwiredBrowsers struct{}

func (unwiredBrowsers) OpenWindow(context.Context, string, int, string, bool) (deviceapi.BrowserWindow, bool, error) {
	return deviceapi.BrowserWindow{}, false, nil
}

func (unwiredBrowsers) CloseWindow(context.Context, string, int) error { return nil }

func TestBrowserWindows(t *testing.T) {
	e := newEnv(t)
	withFeatures(e, deviceapi.FeatureBrowserClosed)
	id := e.running()
	e.connected(id)
	path := "/api/v1/devices/" + id + "/displays/0/browser"
	var o BrowserOpened
	e.json(http.MethodPost, path, `{"url":"https://example.com/start"}`, http.StatusOK, &o)
	if !o.Created || !o.Watched || o.Display != 0 {
		t.Fatalf("%+v", o)
	}
	dev := e.p.Device(id)
	if tab := dev.State().Browsers[0]; tab.URL != "https://example.com/start" {
		t.Fatalf("%+v", tab)
	}
	dev.BrowserGone(0)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, ok := dev.State().Browsers[0]; ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("window not reopened")
		}
		time.Sleep(5 * time.Millisecond)
	}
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
	} {
		if code, b := e.Do(http.MethodPost, path, body); code != http.StatusUnprocessableEntity {
			t.Fatalf("%.60s: %d %s", body, code, b)
		}
	}
	e.json(http.MethodPost, "/api/v1/devices/"+id+"/displays/-1/browser", `{"url":"https://example.com/"}`, http.StatusUnprocessableEntity, nil)
	e.json(http.MethodPost, "/api/v1/devices/dnosuch/displays/0/browser", `{"url":"https://example.com/"}`, http.StatusNotFound, nil)
	e.json(http.MethodPost, "/api/v1/devices/"+id+"/stop", "", http.StatusOK, nil)
	e.json(http.MethodPost, path, `{"url":"https://example.com/"}`, http.StatusConflict, nil)
}

func TestBrowserWindowsUnwired(t *testing.T) {
	e := newEnvWith(t, Options{MaxStreams: 1, Browsers: unwiredBrowsers{}})
	id := e.running()
	path := "/api/v1/devices/" + id + "/displays/0/browser"
	e.json(http.MethodPost, path, `{"url":"https://example.com/"}`, http.StatusNotImplemented, nil)
	e.json(http.MethodDelete, path, "", http.StatusNotImplemented, nil)
}

func TestBrowserWindowsNeedWriteScope(t *testing.T) {
	e := newEnv(t)
	id := e.running()
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "reader", []string{"devices.read"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	path := "/api/v1/devices/" + id + "/displays/0/browser"
	if code, _ := e.Do(http.MethodPost, path, `{"url":"https://example.com/"}`); code != http.StatusForbidden {
		t.Fatal(code)
	}
	if code, _ := e.Do(http.MethodDelete, path, ""); code != http.StatusForbidden {
		t.Fatal(code)
	}
	if code, _ := e.Do(http.MethodGet, "/api/v1/devices/"+id+"/logs", ""); code == http.StatusForbidden {
		t.Fatal("logs need only devices.read")
	}
}
