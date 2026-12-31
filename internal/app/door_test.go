package app

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/door/doortest"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func withApp(t *testing.T, own ownOf, written string) *door {
	t.Helper()
	d := openDoor(t)
	d.at(t, own, written)
	ctx, q := t.Context(), d.a.Store.Q
	b, err := spec.Encode(spec.Plan{App: "notes", Title: "Notes", Web: &spec.Web{Service: "web", Port: 80, Path: "/", SignIn: spec.SignInPopcan}})
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: "notes", Title: "Notes", Placement: 1, State: "running", Now: 1}),
		q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: "notes", Hash: "h", Plan: string(b), CreatedAt: 1}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := q.ServerAppPlanApprove(ctx, db.ServerAppPlanApproveParams{ApprovedAt: 1, ApprovedBy: "owner", App: "notes", Hash: "h"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.ServerAppPlanSwitch(ctx, db.ServerAppPlanSwitchParams{ID: "notes", Plan: "h", Title: "Notes"}); err != nil {
		t.Fatal(err)
	}
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "the app") }))
	t.Cleanup(app.Close)
	d.a.serverSide.door = d.a.newDoor(doortest.Dialer{"notes/web:80": strings.TrimPrefix(app.URL, "http://")})
	return d
}

// leads is where the page at the end of a way in sends the browser.
func leads(t *testing.T, body io.Reader) string {
	t.Helper()
	b, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(b), `data-give="`)
	text, _, ok := strings.Cut(rest, `"`)
	var give struct{ To string }
	if err := json.Unmarshal([]byte(html.UnescapeString(text)), &give); !ok || err != nil {
		t.Fatal(string(b), err)
	}
	return give.To
}

func withAppsPort(o ownOf, at string) ownOf {
	o.own.Ports[8082] = []netip.AddrPort{netip.MustParseAddrPort(at)}
	return o
}

func (d *door) turn(t *testing.T, value string) {
	t.Helper()
	if err := d.a.Settings.Set(t.Context(), serverapps.Setting, value); err != nil {
		t.Fatal(err)
	}
}

func TestAnAppOpensOnAComputerWhosePanelIsAtLocalhost(t *testing.T) {
	t.Parallel()
	d := withApp(t, withAppsPort(ports("0.0.0.0:8080", "0.0.0.0:8081"), "0.0.0.0:8085"), "localhost:8080")
	const at = "http://notes.apps.localhost:8085"
	apps := d.a.AppsHandler()
	ask := func(address string, cookies ...*http.Cookie) *http.Response {
		r := httptest.NewRequest(http.MethodGet, address, nil)
		r.Header.Set("Sec-Fetch-Mode", "navigate")
		r.RemoteAddr = "192.0.2.1:1"
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		apps.ServeHTTP(w, r)
		return w.Result()
	}
	if res := ask(at); res.StatusCode != http.StatusMisdirectedRequest {
		t.Fatal("an app answers while the part is off", res.StatusCode)
	}
	d.turn(t, "true")
	session := d.setUp("http://localhost:8080", nil).Cookies()[0]
	res := ask(at + "/deep")
	nonce := res.Cookies()[0]
	hash, ok := strings.CutPrefix(res.Header.Get("Location"), "http://localhost:8080/open/notes?n=")
	if !ok || nonce.Name != "popcan_nonce" || nonce.Secure {
		t.Fatal(res.StatusCode, res.Header)
	}
	v := appdoor.Visitor{Session: auth.HashToken(session.Value)}
	to, err := d.a.theDoor().Enter(t.Context(), v, "notes", hash)
	if err != nil || !strings.HasPrefix(to, at+"/.popcan/in?c=") {
		t.Fatal(to, err)
	}
	res = ask(to, nonce)
	if leads(t, res.Body) != at+"/deep" || res.Cookies()[1].Name != "popcan_door" {
		t.Fatal(res.StatusCode, res.Header)
	}
	res = ask(at+"/deep", res.Cookies()[1])
	if b, _ := io.ReadAll(res.Body); string(b) != "the app" {
		t.Fatal(res.StatusCode, string(b))
	}
	if err := d.a.Settings.Set(t.Context(), "server.origin", "https://panel.example"); err != nil {
		t.Fatal(err)
	}
	if at, ok := d.a.theDoor().AddressOf(t.Context(), "notes"); ok {
		t.Error("an address on this computer beside a domain: ", at)
	}
}

func TestThePanelIsNotUnderTheNameOfAnApp(t *testing.T) {
	t.Parallel()
	d := withApp(t, ports("127.0.0.1:8080", "127.0.0.1:8081"), "127.0.0.1:8080")
	const panel = "https://panel.example"
	set := map[string]string{"server.origin": panel, "server.appsOrigin": "https://example"}
	session := d.setUp("http://localhost:8080", nil).Cookies()[0]
	for k, v := range set {
		if err := d.a.Settings.Set(t.Context(), k, v); err != nil {
			t.Fatal(err)
		}
	}
	secure := &http.Cookie{Name: "__Host-popcan_session", Value: session.Value}
	if res := d.ask(http.MethodGet, "https://notes.example/api/v1/session", "", nil, secure); res.StatusCode != http.StatusOK {
		t.Error("the owner's session is taken under any name while apps are off", res.StatusCode)
	}
	d.turn(t, "true")
	if res := d.ask(http.MethodGet, "https://notes.example/api/v1/session", "", nil, secure); res.StatusCode != http.StatusMisdirectedRequest {
		t.Error("the panel answers under the name of an app", res.StatusCode)
	}
	if res := d.ask(http.MethodGet, panel+"/api/v1/session", "", nil, secure); res.StatusCode != http.StatusOK {
		t.Error(res.StatusCode)
	}
	head := map[string]string{"Origin": "https://notes.example", "Sec-Fetch-Site": "same-site", api.CSRFHeader: "1"}
	if res := d.ask(http.MethodDelete, panel+"/api/v1/session", "", head, secure); res.StatusCode != http.StatusForbidden {
		t.Error("an app changes something in the panel", res.StatusCode)
	}
	if at, _ := d.a.theDoor().AddressOf(t.Context(), "notes"); at != "https://notes.example" {
		t.Error(at)
	}
	if err := d.a.Settings.Set(t.Context(), "server.pagesOrigin", "https://notes.example"); err != nil {
		t.Fatal(err)
	}
	if at, ok := d.a.theDoor().AddressOf(t.Context(), "notes"); ok {
		t.Error("an app has the name of the published pages: ", at)
	}
}

func TestThePortOfAppsIsOpenWhileThePartIsOn(t *testing.T) {
	t.Parallel()
	d := withApp(t, ports("127.0.0.1:8080", "127.0.0.1:8081"), "127.0.0.1:8080")
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	apps := ln.Addr().(*net.TCPAddr)
	_ = ln.Close()
	d.a.Config.Listen = netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(apps.Port-2)).String()
	answers := func() bool {
		c, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", apps.String())
		if err == nil {
			_ = c.Close()
		}
		return err == nil
	}
	until := func(want bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); answers() != want; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("the port of apps answers: %v", !want)
			}
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); d.a.whileServerApps(ctx, d.a.openAppsPort) }()
	time.Sleep(20 * time.Millisecond)
	if answers() {
		t.Fatal("the port is open while the part is off")
	}
	d.turn(t, "true")
	until(true)
	d.turn(t, "false")
	until(false)
	d.turn(t, "true")
	until(true)
	stop()
	<-done
	until(false)
}
