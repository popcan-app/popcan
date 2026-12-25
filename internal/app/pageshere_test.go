package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/publish"
	"github.com/popcan-app/popcan/internal/store/db"
)

func ports(panel, pages string) ownOf {
	o := devices.Own{Ports: map[int][]netip.AddrPort{8080: {netip.MustParseAddrPort(panel)}}}
	if pages != "" {
		o.Ports[8081] = []netip.AddrPort{netip.MustParseAddrPort(pages)}
	}
	return ownOf{own: o}
}

func (d *door) at(t *testing.T, own devices.OwnReader, written string) {
	t.Helper()
	d.a.Config.Listen = ":8080"
	d.a.own = own
	d.a.here.file = filepath.Join(t.TempDir(), "address")
	if written != "" {
		if err := os.WriteFile(d.a.here.file, []byte(written+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPagesHaveAnAddressOnAMachineOpenedAtLocalhost(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		own                    devices.OwnReader
		written, panel, listen string
		want                   string
	}{
		"a Mac's virtual machine":    {own: ports("0.0.0.0:8080", "0.0.0.0:8081"), written: "localhost:8080", want: "http://pages.localhost:8081"},
		"other ports":                {own: ports("0.0.0.0:9000", "0.0.0.0:9005"), written: "localhost:9000", want: "http://pages.localhost:9005"},
		"through a tunnel of SSH":    {own: ports("127.0.0.1:8080", "127.0.0.1:8081"), written: "127.0.0.1:8080", want: "http://pages.localhost:8081"},
		"no container":               {own: ownOf{err: devices.ErrNotFound}, listen: "127.0.0.1:8080", want: "http://pages.localhost:8081"},
		"the panel set to localhost": {own: ports("0.0.0.0:8080", "0.0.0.0:8081"), written: "localhost:8080", panel: "http://localhost:8080", want: "http://pages.localhost:8081"},
		"a home network":             {own: ports("0.0.0.0:8080", "0.0.0.0:8081"), written: "192.0.2.10:8080"},
		"a home network, no file":    {own: ports("0.0.0.0:8080", "0.0.0.0:8081")},
		"a name in the network":      {own: ports("0.0.0.0:8080", "0.0.0.0:8081"), written: "popcan.lan:8080"},
		"the port for pages closed":  {own: ports("0.0.0.0:8080", ""), written: "localhost:8080"},
		"a domain for the panel":     {own: ports("127.0.0.1:8080", "127.0.0.1:8081"), written: "127.0.0.1:8080", panel: "https://panel.example"},
		"an engine that is away":     {own: ownOf{err: context.DeadlineExceeded}, written: "localhost:8080"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := openDoor(t)
			d.at(t, tt.own, tt.written)
			if tt.listen != "" {
				d.a.Config = config.Config{DataDir: d.a.Config.DataDir, Listen: tt.listen}
			}
			if err := d.a.Settings.Set(t.Context(), "server.origin", tt.panel); err != nil {
				t.Fatal(err)
			}
			if got := d.a.pagesOrigin(t.Context()); got != tt.want {
				t.Errorf("%q, want %q", got, tt.want)
			}
			if err := d.a.Settings.Set(t.Context(), "server.pagesOrigin", "https://pages.example"); err != nil {
				t.Fatal(err)
			}
			if got := d.a.pagesOrigin(t.Context()); got != "https://pages.example" {
				t.Errorf("the owner's address gives way to %q", got)
			}
		})
	}
}

func TestAPageAtLocalhostIsApartFromThePanel(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	d.at(t, ports("0.0.0.0:8080", "0.0.0.0:8081"), "localhost:8080")
	const panel, pagesAt = "http://localhost:8080", "http://pages.localhost:8081"
	c := d.setUp(panel, map[string]string{"Origin": panel}).Cookies()[0]
	if c.Domain != "" || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("the session goes to other names: %+v", c)
	}
	own := map[string]string{"X-Popcan": "1"}
	if err := d.a.Store.Q.PutPublicPage(t.Context(), db.PutPublicPageParams{Name: "poll", Version: "v1", Title: "Which day?", Functions: "[]", Bookings: "{}", Hosts: "[]", Shared: "[]", Browser: "script", Server: "server"}); err != nil {
		t.Fatal(err)
	}
	pages := &door{t: t, a: d.a, h: d.a.PagesHandler()}
	look := d.ask(http.MethodPost, panel+"/api/v1/shared-pages/poll/preview", "", own, c)
	var preview struct{ URL string }
	if err := json.NewDecoder(look.Body).Decode(&preview); err != nil || !strings.HasPrefix(preview.URL, pagesAt+"/p/") {
		t.Fatalf("%d %q %v", look.StatusCode, preview.URL, err)
	}
	if code := pages.ask(http.MethodGet, preview.URL, "", nil).StatusCode; code != http.StatusOK {
		t.Fatalf("the preview: %d", code)
	}
	res := d.ask(http.MethodPost, panel+"/api/v1/shared-pages/poll/publish", `{"version":"v1","understood":true,"link":{"kind":"readable","path":"poll"}}`, own, c)
	var out struct{ Link publish.SharedLink }
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || out.Link.URL != pagesAt+"/poll" {
		t.Fatalf("%d %+v %v", res.StatusCode, out, err)
	}
	read := func(cookies ...*http.Cookie) string {
		res := pages.ask(http.MethodGet, pagesAt+"/poll/", "", nil, cookies...)
		b, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != http.StatusOK || len(res.Header.Values("Set-Cookie")) != 0 {
			t.Fatalf("%d %v %v", res.StatusCode, res.Header, err)
		}
		return string(b)
	}
	if read() != read(c) {
		t.Error("a page knows the owner")
	}
	for _, name := range []string{"localhost:8081", "127.0.0.1:8081", "192.0.2.10:8081", "other.localhost:8081"} {
		if code := pages.ask(http.MethodGet, "http://"+name+"/poll/", "", nil).StatusCode; code != http.StatusNotFound {
			t.Errorf("a page under %s: %d", name, code)
		}
	}
	if code := pages.ask(http.MethodGet, pagesAt+"/poll/"+"v1.js", "", map[string]string{"Service-Worker": "script"}).StatusCode; code != http.StatusNotFound {
		t.Errorf("a service worker: %d", code)
	}
	for _, path := range []string{"/", "/api/v1/session", "/mcp"} {
		if code := d.ask(http.MethodGet, "http://pages.localhost:8080"+path, "", nil, c).StatusCode; code != http.StatusMisdirectedRequest {
			t.Errorf("the panel under the name of pages, %s: %d", path, code)
		}
	}
	for name, head := range map[string]map[string]string{
		"by its origin":   {"Origin": pagesAt, "X-Popcan": "1"},
		"by the browser":  {"Sec-Fetch-Site": "same-site", "X-Popcan": "1"},
		"as another site": {"Sec-Fetch-Site": "cross-site", "X-Popcan": "1"},
	} {
		if code := d.ask(http.MethodDelete, panel+"/api/v1/shared-pages/poll", "", head, c).StatusCode; code != http.StatusForbidden {
			t.Errorf("a page changes the panel, told %s: %d", name, code)
		}
	}
	answer := d.ask(http.MethodGet, panel+"/api/v1/shared-pages", "", map[string]string{"Origin": pagesAt}, c)
	if h := answer.Header; h.Get("Access-Control-Allow-Origin") != "" {
		t.Error("a page may read the panel's answers")
	}
	if code := d.set(c, panel, "server.origin", "http://pages.localhost:8080"); code != http.StatusUnprocessableEntity {
		t.Errorf("the panel takes the name of pages: %d", code)
	}
}

func TestALostEngineIsAskedForThePortOfPagesAgain(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	d.at(t, ownOf{err: context.DeadlineExceeded}, "localhost:8080")
	if got := d.a.pagesOrigin(t.Context()); got != "" {
		t.Fatal(got)
	}
	d.a.own = ports("0.0.0.0:8080", "0.0.0.0:8081")
	if got := d.a.pagesOrigin(t.Context()); got != "" {
		t.Errorf("asks the engine for every visitor: %q", got)
	}
	d.a.here.until = d.a.here.until.Add(-2 * hereAgain)
	if got := d.a.pagesOrigin(t.Context()); got != "http://pages.localhost:8081" {
		t.Error(got)
	}
}

type countedOwn struct{ asked atomic.Int32 }

func (c *countedOwn) Own(context.Context) (devices.Own, error) {
	c.asked.Add(1)
	return devices.Own{}, context.DeadlineExceeded
}

func TestThePanelDoesNotWaitForTheEngineToKnowItsName(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	d.setUp("http://localhost:8080", map[string]string{"Origin": "http://localhost:8080"})
	own := &countedOwn{}
	d.at(t, own, "localhost:8080")
	d.a.here.until = time.Time{}
	if code := d.ask(http.MethodGet, "http://localhost:8080/", "", nil).StatusCode; code == http.StatusMisdirectedRequest {
		t.Error(code)
	}
	if code := d.ask(http.MethodGet, "http://pages.localhost:8080/", "", nil).StatusCode; code != http.StatusMisdirectedRequest {
		t.Errorf("the panel under the name of pages: %d", code)
	}
	if n := own.asked.Load(); n != 0 {
		t.Errorf("%d questions to the engine", n)
	}
}

func TestASkillGivesNobodyALinkOfThisComputer(t *testing.T) {
	t.Parallel()
	for pages, want := range map[string]map[string]bool{
		"http://pages.localhost:8081": {"skill:s1": false, "page:poll": true},
		"https://pages.example":       {"skill:s1": true, "page:poll": true},
	} {
		d := openDoor(t)
		if err := d.a.Settings.Set(t.Context(), "server.pagesOrigin", pages); err != nil {
			t.Fatal(err)
		}
		for owner, linked := range want {
			if got := d.a.bookingOrigin(t.Context(), owner); (got == pages) != linked || !linked && got != "" {
				t.Errorf("%s at %s: %q", owner, pages, got)
			}
		}
	}
}
