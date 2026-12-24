package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
)

const hostsPassword = "correct horse battery"

type door struct {
	t *testing.T
	a *App
	h http.Handler
}

func openDoor(t *testing.T) *door {
	t.Helper()
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return &door{t: t, a: a, h: a.Handler()}
}

func (d *door) ask(method, address, body string, head map[string]string, cookies ...*http.Cookie) *http.Response {
	d.t.Helper()
	r := httptest.NewRequestWithContext(context.WithoutCancel(d.t.Context()), method, address, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range head {
		r.Header.Set(k, v)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	d.h.ServeHTTP(w, r)
	return w.Result()
}

func (d *door) setUp(address string, head map[string]string) *http.Response {
	d.t.Helper()
	tok, err := d.a.Auth.NewSetupToken(d.t.Context(), auth.PurposeSetup, time.Hour)
	if err != nil {
		d.t.Fatal(err)
	}
	res := d.ask(http.MethodPost, address+"/api/v1/session/setup", `{"token":"`+tok+`","name":"Me","password":"`+hostsPassword+`"}`, head)
	if res.StatusCode != http.StatusOK || len(res.Cookies()) != 1 {
		d.t.Fatalf("setup at %s: %d", address, res.StatusCode)
	}
	return res
}

func TestTheServerAnswersOnlyUnderItsOwnNames(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	cookie := d.setUp("http://192.0.2.10:8080", map[string]string{"Origin": "http://192.0.2.10:8080"}).Cookies()[0]
	if got := d.a.origin(t.Context()); got != "" {
		t.Fatalf("an IP address became the public address: %q", got)
	}
	if err := d.a.Settings.Set(t.Context(), "server.origin", "https://Panel.example/"); err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{
		"192.0.2.10:8080", "10.0.0.7", "[2001:db8::1]:8080", "[fd00::7]", "localhost:8080", "127.0.0.1:2222", "popcan", "popcan.local:8080", "Popcan.LAN",
		"popcan.home.arpa", "panel.example", "panel.example:443", "PANEL.example.", "panel.example:8443",
	} {
		for _, path := range []string{"/", "/api/v1/session"} {
			if code := d.ask(http.MethodGet, "http://"+host+path, "", nil).StatusCode; code != http.StatusOK {
				t.Errorf("%s%s: %d", host, path, code)
			}
		}
	}
	r := httptest.NewRequestWithContext(context.WithoutCancel(t.Context()), http.MethodGet, "https://w2n8c5t4rb.cans.page/api/v1/session", nil)
	w := httptest.NewRecorder()
	if d.h.ServeHTTP(w, r); w.Code != http.StatusOK {
		t.Errorf("through the listener of DDNS: %d", w.Code)
	}
	_, token, err := d.a.Auth.CreateAPIToken(t.Context(), "client", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"rebound.example", "panel.example.rebound.example", "xpanel.example", "192.0.2.10.rebound.example", "local.example:8080", "a@b.example"} {
		at := "http://192.0.2.10:8080"
		for name, tt := range map[string]struct {
			path string
			head map[string]string
			want int
		}{
			"page":        {"/", nil, http.StatusMisdirectedRequest},
			"public":      {"/api/v1/session", nil, http.StatusMisdirectedRequest},
			"mcp":         {"/mcp", nil, http.StatusMisdirectedRequest},
			"bad token":   {"/api/v1/session", map[string]string{"Authorization": "Bearer pc_guess"}, http.StatusMisdirectedRequest},
			"good token":  {"/api/v1/settings", map[string]string{"Authorization": "Bearer " + token}, http.StatusOK},
			"signed in":   {"/api/v1/settings", map[string]string{"Cookie": cookie.Name + "=" + cookie.Value}, http.StatusOK},
			"mail hook":   {"/api/v1/hooks/mail/unknown", nil, http.StatusMethodNotAllowed},
			"number hook": {"/api/v1/hooks/numbers/unknown", nil, http.StatusNotFound},
		} {
			r := httptest.NewRequestWithContext(context.WithoutCancel(t.Context()), http.MethodGet, at+tt.path, nil)
			r.Host = host
			for k, v := range tt.head {
				r.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			d.h.ServeHTTP(w, r)
			if w.Code != tt.want {
				t.Errorf("%s under %s: %d", name, host, w.Code)
			}
		}
	}
}

func TestTheNameOfTheSetupLinkBecomesThePublicAddress(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		address, page, origin string
		secure                bool
	}{
		"behind a proxy elsewhere": {"http://panel.example", "https://panel.example", "https://panel.example", true},
		"plain":                    {"http://panel.example:8080", "http://panel.example:8080", "http://panel.example:8080", false},
		"another page":             {"http://192.0.2.10:8080", "", "", false},
		"local name":               {"http://popcan.local:8080", "http://popcan.local:8080", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := openDoor(t)
			if code := d.ask(http.MethodGet, tt.address+"/setup", "", nil).StatusCode; code != http.StatusOK {
				t.Fatalf("the setup page: %d", code)
			}
			head := map[string]string{}
			if tt.page != "" {
				head["Origin"] = tt.page
			}
			c := d.setUp(tt.address, head).Cookies()[0]
			if got := d.a.origin(t.Context()); got != tt.origin {
				t.Errorf("public address %q", got)
			}
			if c.Secure != tt.secure || strings.HasPrefix(c.Name, "__Host-") != tt.secure {
				t.Errorf("cookie %s, secure %v", c.Name, c.Secure)
			}
			if code := d.ask(http.MethodGet, tt.address+"/api/v1/settings", "", nil, c).StatusCode; code != http.StatusOK {
				t.Errorf("signed out right after the setup: %d", code)
			}
			if code := d.ask(http.MethodGet, "http://rebound.example/api/v1/session", "", nil).StatusCode; code != http.StatusMisdirectedRequest {
				t.Errorf("a foreign name after the setup: %d", code)
			}
		})
	}
}

func TestANeighbourCannotReplaceTheSessionCookie(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	c := d.setUp("http://panel.example", map[string]string{"Origin": "https://panel.example"}).Cookies()[0]
	if c.Name != "__Host-popcan_session" || !c.Secure || !c.HttpOnly || c.Path != "/" || c.Domain != "" || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("%s %+v", c.Name, c.Path)
	}
	planted := &http.Cookie{Name: "popcan_session", Value: c.Value}
	if code := d.ask(http.MethodGet, "http://panel.example/api/v1/settings", "", nil, planted).StatusCode; code != http.StatusUnauthorized {
		t.Errorf("a cookie any neighbour can set signs in: %d", code)
	}
	if code := d.ask(http.MethodGet, "http://panel.example/api/v1/settings", "", nil, &http.Cookie{Name: "popcan_session", Value: "x"}, c).StatusCode; code != http.StatusOK {
		t.Errorf("a planted cookie signs the owner out: %d", code)
	}
	out := d.ask(http.MethodDelete, "http://panel.example/api/v1/session", "", map[string]string{"X-Popcan": "1"}, c)
	if len(out.Cookies()) != 1 || out.Cookies()[0].Name != c.Name || out.Cookies()[0].MaxAge >= 0 {
		t.Errorf("signing out left the cookie: %d", out.StatusCode)
	}
}

// rawChanges are the changing routes that are not operations.
var rawChanges = []string{"PUT /api/v1/agentdata/upload", "PUT /api/v1/files/content", "POST /api/v1/apps/files", "POST /mcp"}

// machineRoutes are called by services that prove themselves, never by the owner's browser.
var machineRoutes = []string{"POST /api/v1/hooks/mail/1", "POST /api/v1/hooks/numbers/1"}

func TestEveryChangingRouteRefusesANeighbour(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	c := d.setUp("http://panel.example", map[string]string{"Origin": "https://panel.example"}).Cookies()[0]
	routes := slices.Clone(rawChanges)
	for path, item := range d.a.API.API.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{http.MethodPost: item.Post, http.MethodPut: item.Put, http.MethodPatch: item.Patch, http.MethodDelete: item.Delete} {
			if op != nil {
				routes = append(routes, method+" "+pathParam.ReplaceAllString(path, "1"))
			}
		}
	}
	if len(routes) < 100 {
		t.Fatalf("only %d routes", len(routes))
	}
	for _, route := range routes {
		method, path, _ := strings.Cut(route, " ")
		for name, head := range map[string]map[string]string{
			"by origin":     {"Origin": "https://pages.example"},
			"by fetch site": {"Sec-Fetch-Site": "same-site"},
			"by both":       {"Origin": "https://a.panel.example", "Sec-Fetch-Site": "same-site"},
			"opaque":        {"Origin": "null"},
		} {
			for _, cookies := range [][]*http.Cookie{nil, {c}} {
				head["X-Popcan"] = "1"
				if code := d.ask(method, "http://panel.example"+path, "", head, cookies...).StatusCode; code != http.StatusForbidden {
					t.Errorf("%s, %s, signed in %v: %d", route, name, cookies != nil, code)
				}
			}
		}
	}
	if code := d.ask(http.MethodGet, "http://panel.example/api/v1/settings", "", nil, c).StatusCode; code != http.StatusOK {
		t.Errorf("a neighbour signed the owner out: %d", code)
	}
	for _, head := range []map[string]string{{"Origin": "https://panel.example"}, {"Origin": "https://panel.example", "Sec-Fetch-Site": "same-origin"}, nil} {
		if code := d.ask(http.MethodPost, "http://panel.example/api/v1/session/password", `{"password":"`+hostsPassword+`"}`, head).StatusCode; code != http.StatusOK {
			t.Errorf("the panel's own sign-in, %v: %d", head, code)
		}
	}
	for _, route := range machineRoutes {
		method, path, _ := strings.Cut(route, " ")
		if code := d.ask(method, "http://hooks.example"+path, "x", map[string]string{"Origin": "https://provider.example"}).StatusCode; code != http.StatusNotFound {
			t.Errorf("%s: %d", route, code)
		}
	}
}

func TestDocumentsForOtherServicesAreNotThePanel(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	for _, path := range []string{"/.well-known/oauth-authorization-server", "/.well-known/oauth-protected-resource/mcp", "/oauth/mcp-client.json"} {
		if code := d.ask(http.MethodGet, "http://localhost"+path, "", nil).StatusCode; code != http.StatusNotFound {
			t.Errorf("%s: %d", path, code)
		}
	}
	if code := d.ask(http.MethodGet, "http://localhost/oauth/mcp", "", nil).StatusCode; code != http.StatusOK {
		t.Errorf("the panel's page for a sign-in: %d", code)
	}
}

func TestAPathThatOnlyStartsLikeAWebhookIsGuarded(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	d.setUp("http://192.0.2.10:8080", nil)
	body := `{"password":"` + hostsPassword + `"}`
	for _, hook := range []string{"/api/v1/hooks/mail/", "/api/v1/hooks/numbers/"} {
		for _, rest := range []string{"../../session/password", "%2e%2e/%2e%2e/session/password", "..%2f..%2fsession%2fpassword"} {
			res := d.ask(http.MethodPost, "http://rebound.example"+hook+rest, body, map[string]string{"Origin": "http://pages.example"})
			if res.StatusCode == http.StatusOK || len(res.Cookies()) != 0 {
				t.Errorf("%s%s reached the sign-in: %d", hook, rest, res.StatusCode)
			}
		}
	}
}

func TestAMistypedPublicAddressCanBeCorrectedUnderTheOldName(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	page := map[string]string{"Origin": "https://panel.example", "Sec-Fetch-Site": "same-origin"}
	c := d.setUp("http://panel.example", page).Cookies()[0]
	if err := d.a.Settings.Set(t.Context(), "server.origin", "https://panle.example"); err != nil {
		t.Fatal(err)
	}
	if code := d.ask(http.MethodGet, "http://panel.example/", "", nil, c).StatusCode; code != http.StatusOK {
		t.Fatalf("the panel under the old name: %d", code)
	}
	res := d.ask(http.MethodPost, "http://panel.example/api/v1/session/password", `{"password":"`+hostsPassword+`"}`, page, c)
	if res.StatusCode != http.StatusOK || len(res.Cookies()) != 1 {
		t.Fatalf("signing in again: %d", res.StatusCode)
	}
	if code := d.ask(http.MethodGet, "http://panel.example/api/v1/settings", "", nil, c, res.Cookies()[0]).StatusCode; code != http.StatusOK {
		t.Errorf("the settings under the old name: %d", code)
	}
	if code := d.ask(http.MethodGet, "http://panel.example/", "", nil).StatusCode; code != http.StatusMisdirectedRequest {
		t.Errorf("a stranger under the old name: %d", code)
	}
}
