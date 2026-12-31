package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const homePanel = "http://192.168.1.20:8080"

var sockets = []string{
	"/api/v1/device/displays/0/stream", "/api/v1/device/displays/0/video", "/api/v1/device/displays/0/a11y", "/api/v1/device/audio", "/api/v1/device/microphone", "/api/v1/voice/listen", "/api/v1/voice/speak",
}

func withAppPorts(o ownOf) ownOf {
	for n := uint16(8100); n < 8164; n++ {
		o.own.Ports[int(n)] = []netip.AddrPort{netip.AddrPortFrom(netip.IPv4Unspecified(), n)}
	}
	return o
}

func atPort(t *testing.T, own ownOf, written string) *door {
	t.Helper()
	d := withApp(t, own, written)
	if _, err := d.a.Store.Q.ServerAppPortSet(t.Context(), db.ServerAppPortSetParams{Port: 8101, ID: "notes"}); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestAnAppOpensAtItsPortInTheHomeNetwork(t *testing.T) {
	t.Parallel()
	d := atPort(t, withAppPorts(ports("0.0.0.0:8080", "0.0.0.0:8081")), "192.168.1.20:8080")
	d.turn(t, "true")
	owner := d.setUp("http://popcan.local:8080", nil).Cookies()[0]
	const app = "http://popcan.local:8101"
	visit := func(address string, cookies ...*http.Cookie) *http.Response {
		r := httptest.NewRequest(http.MethodGet, address, nil)
		r.Header.Set("Accept", "text/html")
		r.RemoteAddr = "192.168.1.7:1"
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		d.a.theDoor().AtPort(8101).ServeHTTP(w, r)
		return w.Result()
	}
	res := visit(app + "/deep")
	hash, ok := strings.CutPrefix(res.Header.Get("Location"), "http://popcan.local:8080/open/notes?n=")
	if !ok {
		t.Fatal(res.StatusCode, res.Header)
	}
	nonce := res.Cookies()[0]
	in := d.ask(http.MethodPost, "http://popcan.local:8080/api/v1/door/notes/enter", `{"nonce":"`+hash+`"}`, map[string]string{api.CSRFHeader: "1", "Origin": "http://popcan.local:8080"}, owner)
	b, _ := io.ReadAll(in.Body)
	_, to, _ := strings.Cut(string(b), `"url":"`)
	to, _, _ = strings.Cut(to, `"`)
	if !strings.HasPrefix(to, app+"/.popcan/in?c=") {
		t.Fatal(in.StatusCode, string(b))
	}
	direct, err := d.a.theDoor().Enter(t.Context(), appdoor.Visitor{Session: auth.HashToken(owner.Value)}, "notes", hash)
	if err != nil {
		t.Fatal(err)
	}
	res = visit(strings.Replace(direct, "192.168.1.20", "popcan.local", 1), nonce)
	if leads(t, res.Body) != app+"/deep" {
		t.Fatal(res.StatusCode, res.Header)
	}
	if b, _ := io.ReadAll(visit(app+"/", res.Cookies()[1]).Body); string(b) != "the app" {
		t.Fatal(string(b))
	}
	if at := d.a.appOpens(t.Context(), "notes", spec.Web{}); at != "http://192.168.1.20:8101" {
		t.Error("nobody asks, and the address is", at)
	}
	if d.a.appsSecure(t.Context()) {
		t.Error("a port is no secure address")
	}
	d.a.tellServerApp(t.Context(), serverapps.Notice{Kind: serverapps.NoticeMoved, Apps: []string{"Notes"}})
	told, _, err := d.a.Surfaces.Inbox.List(t.Context(), inbox.FilterAll, "", 10)
	if err != nil || len(told) != 1 || !strings.Contains(told[0].Title, "http://192.168.1.20:8080") || !strings.Contains(told[0].Body, serverAppAddress) || !strings.Contains(told[0].Body, "“Notes”") {
		t.Errorf("%v %+v", err, told)
	}
	if err := d.a.Store.Q.MachineMainPut(t.Context(), db.MachineMainPutParams{Way: "move", Was: "m_old", Since: time.Now().Unix(), Addresses: "[]"}); err != nil {
		t.Fatal(err)
	}
	d.a.tellServerApp(t.Context(), serverapps.Notice{Kind: serverapps.NoticeMoved, Apps: []string{"Notes"}})
	if told, _, err = d.a.Surfaces.Inbox.List(t.Context(), inbox.FilterAll, "", 10); err != nil || !slices.ContainsFunc(told, func(x inbox.InboxItem) bool { return x.Title == "Popcan is on another server now" }) {
		t.Errorf("%v %+v", err, told)
	}
	if !d.a.portOfApps(t.Context(), "8163") || d.a.portOfApps(t.Context(), "8164") {
		t.Error("git could take a port of an app")
	}
}

func TestAPageOfAnAppAtAPortDoesNothingInThePanel(t *testing.T) {
	t.Parallel()
	d := atPort(t, withAppPorts(ports("0.0.0.0:8080", "0.0.0.0:8081")), "192.168.1.20:8080")
	d.turn(t, "true")
	owner := d.setUp(homePanel, nil).Cookies()[0]
	const page = "http://192.168.1.20:8101"
	for _, origin := range []string{page, "null"} {
		for _, head := range []map[string]string{{"Origin": origin}, {"Origin": origin, api.CSRFHeader: "1"}} {
			if res := d.ask(http.MethodPost, homePanel+"/api/v1/door/notes/enter", `{"nonce":"`+strings.Repeat("n", 43)+`"}`, head, owner); res.StatusCode != http.StatusForbidden {
				t.Errorf("a change by a page at %s: %d", origin, res.StatusCode)
			}
		}
		seen := 0
		for _, path := range sockets {
			ws := map[string]string{"Origin": origin, "Connection": "Upgrade", "Upgrade": "websocket", "Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": "AAAAAAAAAAAAAAAAAAAAAA=="}
			res := d.ask(http.MethodGet, homePanel+path, "", ws, owner)
			if res.StatusCode != http.StatusForbidden {
				t.Errorf("a socket of a page at %s to %s: %d", origin, path, res.StatusCode)
			}
			ws["Origin"] = homePanel
			if d.ask(http.MethodGet, homePanel+path, "", ws, owner).StatusCode != http.StatusForbidden {
				seen++
			}
		}
		if seen != len(sockets) {
			t.Error("the panel's own page is refused too")
		}
	}
	res := d.ask(http.MethodGet, homePanel+"/api/v1/session", "", map[string]string{"Origin": page}, owner)
	if res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("a page of an app reads the panel")
	}
}

func TestWhereAppsHavePorts(t *testing.T) {
	t.Parallel()
	open := func() ownOf { return withAppPorts(ports("0.0.0.0:8080", "0.0.0.0:8081")) }
	for name, c := range map[string]struct {
		own              ownOf
		written, panel   string
		at, says         string
		way, address     string
		problems         []string
		used             int
		without, example string
	}{
		"at home":                       {own: open(), written: "192.168.1.20:8080", way: reach.WayPorts, address: "http://192.168.1.20:8101", without: "http://192.168.1.20:8101", example: "http://192.168.1.20:8100"},
		"with an address of its own":    {own: open(), written: "10.0.0.2:8080", panel: "http://popcan.local", way: reach.WayPorts, address: "http://192.168.1.20:8101", without: "http://popcan.local:8101", example: "http://192.168.1.20:8100"},
		"on a rented server":            {own: open(), written: "198.51.100.20:8080", at: "http://198.51.100.20:8080", way: reach.WayPorts, problems: []string{reach.NoSafety}},
		"when a number is taken":        {own: open(), written: "192.168.1.20:8080", says: "taken 8103\n", way: reach.WayPorts, problems: []string{reach.NoPorts}, used: 8103},
		"when the machine gives none":   {own: ports("0.0.0.0:8080", "0.0.0.0:8081"), written: "192.168.1.20:8080", says: "open\n", way: reach.WayPorts, problems: []string{reach.NoPorts}},
		"on this computer alone":        {own: withAppPorts(ports("127.0.0.1:8080", "")), written: "127.0.0.1:8080", at: "http://localhost:8080", way: reach.WayNone, problems: []string{reach.NoPort}},
		"on a Mac without the port":     {own: open(), written: "localhost:8080", at: "http://localhost:8080", way: reach.WayNone, problems: []string{reach.NoPort}},
		"with a public name over http":  {own: open(), written: "192.168.1.20:8080", panel: "http://panel.example", way: reach.WayNone, problems: []string{reach.NoPort, reach.NoSafety}},
		"with a public name over https": {own: open(), written: "192.168.1.20:8080", panel: "https://panel.example", way: reach.WayNone, problems: []string{reach.NoPort}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := atPort(t, c.own, c.written)
			if c.says != "" {
				if err := os.WriteFile(filepath.Join(filepath.Dir(d.a.here.file), "popcan.app-ports"), []byte(c.says), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			at := homePanel
			if c.at != "" {
				at = c.at
			}
			owner := d.setUp(at, nil).Cookies()[0]
			if err := d.a.Settings.Set(t.Context(), "server.origin", c.panel); err != nil {
				t.Fatal(err)
			}
			d.turn(t, "true")
			n := d.appsNowAt(t, at, owner)
			if n.Way != c.way || !slices.Equal(n.Problems, c.problems) || n.Used != c.used || n.Example != c.example || n.Apps[0].Address != c.address || (n.Apps[0].State == reach.NameReady) != (c.address != "") {
				t.Errorf("%+v", n)
			}
			r := httptest.NewRequest(http.MethodGet, "http://192.168.1.20:8101/", nil)
			r.RemoteAddr = "192.168.1.7:1"
			r.Header.Set("Accept", "text/html")
			w := httptest.NewRecorder()
			d.a.theDoor().AtPort(8101).ServeHTTP(w, r)
			if shut := w.Code == http.StatusForbidden; shut != slices.Contains(c.problems, reach.NoSafety) && c.way == reach.WayPorts {
				t.Errorf("a visitor who names a private address: %d", w.Code)
			}
			if got := d.a.appOpens(t.Context(), "notes", spec.Web{}); got != c.without {
				t.Errorf("without a request: %q", got)
			}
		})
	}
}

func TestThePortOfAPageIsNoExampleOfAFreeOne(t *testing.T) {
	t.Parallel()
	d := atPort(t, withAppPorts(ports("0.0.0.0:8080", "0.0.0.0:8081")), "192.168.1.20:8080")
	owner := d.setUp(homePanel, nil).Cookies()[0]
	d.turn(t, "true")
	if err := d.a.Store.Q.PagePortPut(t.Context(), db.PagePortPutParams{App: "notes", Service: "more", Port: 8100}); err != nil {
		t.Fatal(err)
	}
	if n := d.appsNowAt(t, homePanel, owner); n.Example != "http://192.168.1.20:8102" {
		t.Errorf("%+v", n)
	}
}
