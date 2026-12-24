package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/settings"
)

func (d *door) set(cookie *http.Cookie, address, key, value string) int {
	d.t.Helper()
	return d.ask(http.MethodPut, address+"/api/v1/settings/"+key, `{"value":"`+value+`"}`, map[string]string{"X-Popcan": "1"}, cookie).StatusCode
}

func TestThePortForPagesNeverAcceptsASession(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	c := d.setUp("http://panel.example", map[string]string{"Origin": "https://panel.example"}).Cookies()[0]
	_, token, err := d.a.Auth.CreateAPIToken(t.Context(), "client", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	link, err := d.a.Auth.NewSetupToken(t.Context(), "recover", 1<<40)
	if err != nil {
		t.Fatal(err)
	}
	pages := &door{t: t, a: d.a, h: d.a.PagesHandler()}
	routes := []string{"GET /", "GET /index.html", "GET /settings", "GET /mcp", "POST /mcp", "GET /api/openapi.json", "GET /media/x", "GET /.well-known/popcan/dns", "GET /.well-known/popcan/check", "GET /oauth/mcp-client.json"}
	for path, item := range d.a.API.API.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodPut: item.Put, http.MethodPatch: item.Patch, http.MethodDelete: item.Delete} {
			if op != nil {
				routes = append(routes, method+" "+pathParam.ReplaceAllString(path, "1"))
			}
		}
	}
	for _, route := range routes {
		method, path, _ := strings.Cut(route, " ")
		for name, head := range map[string]map[string]string{"nobody": {}, "the owner": {"X-Popcan": "1", "Cookie": c.Name + "=" + c.Value}, "a token": {"Authorization": "Bearer " + token}} {
			for _, host := range []string{"https://pages.example", "http://panel.example", "http://127.0.0.1:8081"} {
				res := pages.ask(method, host+path, "", head)
				if res.StatusCode != http.StatusNotFound || len(res.Cookies()) != 0 {
					t.Fatalf("%s for %s at %s: %d", route, name, host, res.StatusCode)
				}
			}
		}
	}
	for path, body := range map[string]string{"/api/v1/session/password": `{"password":"` + hostsPassword + `"}`, "/api/v1/session/setup": `{"token":"` + link + `","name":"x","password":"` + hostsPassword + `"}`} {
		if res := pages.ask(http.MethodPost, "https://pages.example"+path, body, nil); res.StatusCode != http.StatusNotFound || len(res.Cookies()) != 0 {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
}

func TestThePanelIsNotShownUnderTheNameOfPages(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	c := d.setUp("http://192.0.2.10:8080", nil).Cookies()[0]
	at := "http://192.0.2.10:8080"
	if code := d.set(c, at, "server.pagesOrigin", "https://pages.lan"); code != http.StatusNoContent {
		t.Fatal(code)
	}
	for _, path := range []string{"/", "/api/v1/session", "/mcp"} {
		if code := d.ask(http.MethodGet, "http://pages.lan"+path, "", nil, c).StatusCode; code != http.StatusMisdirectedRequest {
			t.Errorf("%s: %d", path, code)
		}
	}
	if code := d.ask(http.MethodGet, at+"/api/v1/settings", "", nil, c).StatusCode; code != http.StatusOK {
		t.Errorf("the panel itself: %d", code)
	}
}

func TestPanelAndPagesKeepDifferentNames(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	c := d.setUp("http://popcan.lan:8080", nil).Cookies()[0]
	at := "http://popcan.lan:8080"
	for _, tt := range []struct {
		key, value string
		want       int
	}{
		{"server.pagesOrigin", "https://popcan.lan", 422},
		{"server.pagesOrigin", "https://POPCAN.lan:8443", 422},
		{"server.origin", "https://panel.example", 204},
		{"server.pagesOrigin", "https://panel.example:8443", 422},
		{"server.pagesOrigin", "https://pages.example", 204},
		{"server.origin", "https://Pages.example/", 422},
		{"server.origin", "https://pages.example.org", 204},
		{"server.pagesOrigin", "", 204},
		{"server.origin", "https://pages.example", 204},
	} {
		if code := d.set(c, at, tt.key, tt.value); code != tt.want {
			t.Errorf("%s %q: %d", tt.key, tt.value, code)
		}
	}
}

func TestOnlyTheProxyTheOwnerSetNamesVisitors(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	d.setUp("http://192.0.2.10:8080", nil)
	secure := func(peer string) bool {
		r := httptest.NewRequestWithContext(context.WithoutCancel(t.Context()), http.MethodPost, "http://192.0.2.10:8080/api/v1/session/password", strings.NewReader(`{"password":"`+hostsPassword+`"}`))
		r.RemoteAddr = peer
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Forwarded-Proto", "https")
		r.Header.Set("X-Forwarded-For", "198.51.100.1")
		w := httptest.NewRecorder()
		d.h.ServeHTTP(w, r)
		cs := w.Result().Cookies()
		if len(cs) != 1 {
			t.Fatal(w.Code)
		}
		return cs[0].Secure
	}
	if secure("192.0.2.7:1") {
		t.Fatal("a proxy nobody set is believed")
	}
	if err := d.a.Settings.Set(t.Context(), "server.proxy", "192.0.2.7"); err != nil {
		t.Fatal(err)
	}
	if !secure("192.0.2.7:1") || !secure("[::ffff:192.0.2.7]:1") {
		t.Error("the proxy that was set is not believed")
	}
	if secure("192.0.2.8:1") {
		t.Error("its neighbour is believed")
	}
}

func TestTheCheckIsTheOwnersAndPassesAForeignName(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	at := "http://192.0.2.10:8080"
	c := d.setUp(at, nil).Cookies()[0]
	head := map[string]string{"X-Popcan": "1"}
	start := func(kind string, cookies ...*http.Cookie) (int, reach.Check) {
		res := d.ask(http.MethodPost, at+"/api/v1/address/checks", `{"kind":"`+kind+`"}`, head, cookies...)
		var ck reach.Check
		_ = json.NewDecoder(res.Body).Decode(&ck)
		return res.StatusCode, ck
	}
	if code, _ := start(reach.Pages, c); code != http.StatusConflict {
		t.Errorf("without an address: %d", code)
	}
	if code := d.set(c, at, "server.pagesOrigin", "https://pages.example"); code != http.StatusNoContent {
		t.Fatal(code)
	}
	if code, _ := start(reach.Pages); code != http.StatusUnauthorized {
		t.Errorf("a stranger: %d", code)
	}
	_, token, err := d.a.Auth.CreateAPIToken(t.Context(), "client", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	if code := d.ask(http.MethodPost, at+"/api/v1/address/checks", `{"kind":"pages"}`, map[string]string{"Authorization": "Bearer " + token}).StatusCode; code != http.StatusForbidden {
		t.Errorf("a token: %d", code)
	}
	code, ck := start(reach.Pages, c)
	path, ok := strings.CutPrefix(ck.URL, "wss://pages.example")
	if code != http.StatusOK || !ok {
		t.Fatal(code, ck.URL)
	}
	if code := d.ask(http.MethodGet, "http://pages.example"+path, "", nil).StatusCode; code != http.StatusNoContent {
		t.Errorf("the check at the panel's port: %d", code)
	}
	res := d.ask(http.MethodGet, at+"/api/v1/address/checks/"+ck.Ticket, "", nil, c)
	var r reach.Result
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil || len(r.Problems) == 0 || r.Problems[0] != reach.OtherPort {
		t.Errorf("%d %+v %v", res.StatusCode, r, err)
	}
}

func TestATakenPortForPagesLeavesThePanelUp(t *testing.T) {
	t.Parallel()
	taken, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = taken.Close() }()
	d := openDoor(t)
	_, port, _ := net.SplitHostPort(taken.Addr().String())
	n, err := net.LookupPort("tcp", port)
	if err != nil {
		t.Fatal(err)
	}
	d.a.Config = config.Config{Listen: net.JoinHostPort("127.0.0.1", strconv.Itoa(n-1))}
	done := make(chan struct{})
	go func() { d.a.servePages(t.Context()); close(done) }()
	<-done
}

type pagesAddr chan string

func (pagesAddr) Enabled(context.Context, slog.Level) bool { return true }
func (h pagesAddr) WithAttrs([]slog.Attr) slog.Handler     { return h }
func (h pagesAddr) WithGroup(string) slog.Handler          { return h }

func (h pagesAddr) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "published pages" {
		r.Attrs(func(a slog.Attr) bool { h <- a.Value.String(); return false })
	}
	return nil
}

func TestThePortForPagesOpensBesideThePanel(t *testing.T) {
	t.Parallel()
	opened := make(pagesAddr, 1)
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: "127.0.0.1:0"}, ":memory:", slog.New(opened))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { a.servePages(ctx); close(done) }()
	var addr string
	select {
	case addr = <-opened:
	case <-done:
		t.Fatal("the port did not open")
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api/v1/session", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Error(res.StatusCode)
	}
	cancel()
	<-done
}

func TestGitStaysOffThePortForPages(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	d.a.Config = config.Config{Listen: ":8080"}
	if err := d.a.Settings.Set(t.Context(), "git.port", "8081"); !errors.Is(err, settings.ErrInvalid) {
		t.Error(err)
	}
	if err := d.a.Settings.Set(t.Context(), "git.port", "2223"); err != nil {
		t.Error(err)
	}
}
