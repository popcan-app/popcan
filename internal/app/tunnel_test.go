package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/tunnel"
)

func TestTheTunnelIsForTheOwnerAlone(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	at := "http://192.0.2.10:8080"
	owner := d.setUp(at, nil).Cookies()[0]
	_, token, err := d.a.Auth.CreateAPIToken(t.Context(), "client", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []struct{ method, path, body string }{
		{http.MethodGet, "", ""},
		{http.MethodPost, "/zones", `{"token":"x"}`},
		{http.MethodPost, "/connect", `{"token":"x","zone":"x","panel":"x"}`},
		{http.MethodPost, "/disconnect", `{}`},
	} {
		if code := d.ask(route.method, at+"/api/v1/tunnel"+route.path, route.body, map[string]string{"Authorization": "Bearer " + token}).StatusCode; code != http.StatusForbidden {
			t.Errorf("%s for a token: %d", route.path, code)
		}
		if code := d.ask(route.method, at+"/api/v1/tunnel"+route.path, route.body, nil).StatusCode; code != http.StatusUnauthorized {
			t.Errorf("%s for nobody: %d", route.path, code)
		}
	}
	res := d.ask(http.MethodGet, at+"/api/v1/tunnel", "", nil, owner)
	if b, _ := io.ReadAll(res.Body); res.StatusCode != http.StatusOK || !strings.Contains(string(b), `"state":"off"`) {
		t.Fatalf("%d %s", res.StatusCode, b)
	}
	for path, want := range map[string]string{"/zones": `"code":"token"`, "/disconnect": `"code":"none"`} {
		body := map[string]string{"/zones": `{"token":"no token"}`, "/disconnect": `{}`}[path]
		res := d.ask(http.MethodPost, at+"/api/v1/tunnel"+path, body, map[string]string{"X-Popcan": "1"}, owner)
		if b, _ := io.ReadAll(res.Body); !strings.Contains(string(b), want) {
			t.Errorf("%s: %d %s", path, res.StatusCode, b)
		}
	}
}

func TestVisitorsThroughTheTunnel(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	d.setUp("http://192.0.2.10:8080", nil)
	if slices.Contains(d.a.pinnedImages(t.Context()), tunnel.Image) {
		t.Error("the helper's image is kept without a tunnel")
	}
	if err := d.a.Store.Q.TunnelAdd(t.Context(), db.TunnelAddParams{Account: "a", Zone: "z", ZoneName: "example.com", Name: "n", Panel: "panel.example.com", Pages: "pages.example.com", TokenSecret: "s"}); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"server.origin": "https://panel.example.com", "server.pagesOrigin": "https://pages.example.com"} {
		if err := d.a.Settings.Set(t.Context(), key, value); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Contains(d.a.pinnedImages(t.Context()), tunnel.Image) {
		t.Error("the helper's image is not kept")
	}
	panel, pages := d.h, d.a.PagesHandler()
	for _, tt := range []struct {
		h           http.Handler
		host, proto string
		want        int
	}{
		{panel, "panel.example.com", "https", http.StatusOK},
		{panel, "panel.example.com", "http", http.StatusPermanentRedirect},
		{panel, "pages.example.com", "https", http.StatusMisdirectedRequest},
		{panel, "other.example.com", "https", http.StatusMisdirectedRequest},
		{pages, "pages.example.com", "http", http.StatusPermanentRedirect},
		{pages, "pages.example.com", "https", http.StatusNotFound},
		{pages, "panel.example.com", "https", http.StatusNotFound},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+tt.host+"/", nil)
		r.RemoteAddr = "127.0.0.1:40000"
		r.Header.Set("X-Forwarded-Proto", tt.proto)
		r.Header.Set("X-Forwarded-For", "203.0.113.9")
		r.Header.Set("Cf-Ray", "1")
		w := httptest.NewRecorder()
		if tt.h.ServeHTTP(w, r); w.Code != tt.want {
			t.Errorf("%s over %s: %d, not %d", tt.host, tt.proto, w.Code, tt.want)
		}
	}
}

func TestOwnPorts(t *testing.T) {
	t.Parallel()
	for listen, want := range map[string]string{":8080": "127.0.0.1:8080", "0.0.0.0:8080": "127.0.0.1:8080", "[::]:8081": "127.0.0.1:8081", "192.0.2.3:80": "192.0.2.3:80", "localhost:1": "localhost:1", "": ""} {
		if got := ownPort(listen); got != want {
			t.Errorf("%q: %q", listen, got)
		}
	}
}

func TestAResetWaitsForTheTunnel(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	at := "http://192.0.2.10:8080"
	owner := d.setUp(at, nil).Cookies()[0]
	if err := d.a.Store.Q.TunnelAdd(t.Context(), db.TunnelAddParams{Account: "a", Zone: "z", ZoneName: "example.com", Name: "n", Panel: "panel.example.com", TokenSecret: "s"}); err != nil {
		t.Fatal(err)
	}
	reset := func() (int, string) {
		res := d.ask(http.MethodPost, at+"/api/v1/system/reset", `{"confirm":"reset"}`, map[string]string{"X-Popcan": "1"}, owner)
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, body := reset(); code != http.StatusConflict || !strings.Contains(body, `"code":"tunnel"`) || !d.a.tunnel.On(t.Context()) {
		t.Fatalf("%d %s", code, body)
	}
	if err := d.a.Store.Q.TunnelDrop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if code, body := reset(); code >= 300 {
		t.Fatalf("%d %s", code, body)
	}
}
