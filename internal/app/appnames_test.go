package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/store/db"
)

const homeAt = "http://192.0.2.10:8080"

func (d *door) appsNow(t *testing.T, c *http.Cookie) reach.AppsNow { return d.appsNowAt(t, homeAt, c) }

func (d *door) appsNowAt(t *testing.T, at string, c *http.Cookie) reach.AppsNow {
	t.Helper()
	res := d.ask(http.MethodGet, at+"/api/v1/address/apps", "", nil, c)
	var n reach.AppsNow
	if err := json.NewDecoder(res.Body).Decode(&n); err != nil || res.StatusCode != http.StatusOK {
		t.Fatal(res.StatusCode, err)
	}
	return n
}

func TestHowToReachTheApps(t *testing.T) {
	t.Parallel()
	d := withApp(t, ports("0.0.0.0:8080", "0.0.0.0:8081"), "192.0.2.10:8080")
	owner := d.setUp(homeAt, nil).Cookies()[0]
	own := map[string]string{"X-Popcan": "1"}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/address/apps", ""}, {http.MethodPut, "/tunnel/apps", `{"on":true}`}, {http.MethodPost, "/tunnel/apps/again", `{}`},
	} {
		res := d.ask(c.method, homeAt+"/api/v1"+c.path, c.body, own, owner)
		if b, _ := io.ReadAll(res.Body); res.StatusCode != http.StatusConflict || !strings.Contains(string(b), `"off"`) {
			t.Errorf("%s while the part is off: %d %s", c.path, res.StatusCode, b)
		}
	}
	if code := d.ask(http.MethodPost, homeAt+"/api/v1/address/checks", `{"kind":"app","app":"notes"}`, own, owner).StatusCode; code != http.StatusConflict {
		t.Error("a check of an app while the part is off", code)
	}
	d.turn(t, "true")
	n := d.appsNow(t, owner)
	if n.Way != reach.WayPorts || !slices.Equal(n.Problems, []string{reach.NoPorts}) || len(n.Apps) != 1 || n.Apps[0].State != reach.NameNone || n.Apps[0].Address != "" {
		t.Fatalf("at home without a domain: %+v", n)
	}
	d.a.own = withAppsPort(ports("0.0.0.0:8080", "0.0.0.0:8081"), "0.0.0.0:8085")
	if err := d.a.Settings.Set(t.Context(), "server.appsOrigin", "https://apps.example.net"); err != nil {
		t.Fatal(err)
	}
	n = d.appsNow(t, owner)
	if n.Way != reach.WayOwn || n.Port != 8085 || !slices.Equal(n.Problems, []string{reach.NoPanel}) || n.Apps[0].Address != "https://notes.apps.example.net" || n.Apps[0].State != reach.NameReady {
		t.Fatalf("under an own domain: %+v", n)
	}
	res := d.ask(http.MethodPost, homeAt+"/api/v1/address/checks", `{"kind":"app","app":"notes"}`, own, owner)
	var check reach.Check
	if err := json.NewDecoder(res.Body).Decode(&check); err != nil || !strings.HasPrefix(check.URL, "wss://notes.apps.example.net/") {
		t.Fatal(res.StatusCode, check, err)
	}
	r := httptest.NewRequest(http.MethodGet, "https"+strings.TrimPrefix(check.URL, "wss"), nil)
	r.RemoteAddr = "192.0.2.77:1"
	r.TLS = nil
	w := httptest.NewRecorder()
	if d.a.AppsHandler().ServeHTTP(w, r); w.Code != http.StatusNoContent {
		t.Fatal(w.Code)
	}
	d.ask(http.MethodGet, homeAt+"/api/v1/address/checks/"+check.Ticket, "", nil, owner)
	if c := d.appsNow(t, owner).Apps[0].Check; c == nil || !slices.Equal(c.Problems, []string{reach.NoLive, reach.ProxySilent}) || c.Proxy != "192.0.2.77" {
		t.Fatalf("%+v", c)
	}
}

func TestAnAppHasNoAddressBeforeItsRecordIsThere(t *testing.T) {
	t.Parallel()
	d := withApp(t, ownOf{err: devices.ErrNotFound}, "192.0.2.10:8080")
	owner := d.setUp(homeAt, nil).Cookies()[0]
	d.turn(t, "true")
	ctx, q := t.Context(), d.a.Store.Q
	for _, err := range []error{
		q.TunnelAdd(ctx, db.TunnelAddParams{Account: "a", Zone: "z", ZoneName: "example.com", Name: "n", Panel: "panel.example.com", TokenSecret: "s"}),
		q.TunnelMade(ctx, db.TunnelMadeParams{Tunnel: "t", Ready: 1}),
		q.TunnelApps(ctx, db.TunnelAppsParams{Apps: 1}),
		d.a.Settings.Set(ctx, "server.origin", "https://panel.example.com"),
		d.a.Settings.Set(ctx, "server.appsOrigin", "https://example.com"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	visit := func(host string) *http.Response {
		r := httptest.NewRequest(http.MethodGet, "http://"+host+"/", nil)
		r.RemoteAddr = "127.0.0.1:40000"
		for k, v := range map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-For": "203.0.113.9", "Cf-Ray": "1", "Sec-Fetch-Mode": "navigate"} {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		d.a.AppsHandler().ServeHTTP(w, r)
		return w.Result()
	}
	if labels, err := d.a.appLabels(ctx); err != nil || labels["notes"] != "notes" {
		t.Fatal(labels, err)
	}
	n := d.appsNow(t, owner)
	if n.Way != reach.WayCloudflare || n.Zone != "example.com" || !slices.Equal(n.Problems, []string{reach.NoTunnel}) || n.Apps[0].State != reach.NameMaking {
		t.Fatalf("%+v", n)
	}
	if code := visit("notes.example.com").StatusCode; code != http.StatusMisdirectedRequest {
		t.Fatal("open before its record is there", code)
	}
	if err := q.TunnelNamePut(ctx, db.TunnelNamePutParams{Host: "notes.example.com", App: "notes", Record: "r"}); err != nil {
		t.Fatal(err)
	}
	if n := d.appsNow(t, owner); n.Apps[0].Address != "https://notes.example.com" || n.Apps[0].State != reach.NameReady {
		t.Fatalf("%+v", n)
	}
	res := visit("notes.example.com")
	if b, _ := io.ReadAll(res.Body); res.StatusCode != http.StatusSeeOther || !strings.HasPrefix(res.Header.Get("Location"), "https://panel.example.com/open/notes?n=") || strings.Contains(string(b), "the app") {
		t.Fatal("somebody nobody let in: ", res.StatusCode, res.Header, string(b))
	}
	for _, host := range []string{"panel.example.com", "other.example.com", "example.com"} {
		if code := visit(host).StatusCode; code != http.StatusMisdirectedRequest {
			t.Error(host, code)
		}
	}
	if err := q.TunnelNamePut(ctx, db.TunnelNamePutParams{Host: "notes.example.com", App: "notes", Taken: 1}); err != nil {
		t.Fatal(err)
	}
	if n := d.appsNow(t, owner); n.Apps[0].State != reach.NameTaken || n.Apps[0].Taken != "notes.example.com" || n.Apps[0].Address != "" {
		t.Fatalf("%+v", n)
	}
	d.turn(t, "false")
	if labels, err := d.a.appLabels(ctx); err != nil || len(labels) != 0 {
		t.Fatal("apps keep their names while the part is off", labels, err)
	}
}
