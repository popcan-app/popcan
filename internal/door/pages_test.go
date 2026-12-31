package door_test

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devicekeys"
	"github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	films    = "films.apps.example"
	series   = "films-series.apps.example"
	loads    = "films-loads.apps.example"
	filmsAt  = "http://192.168.1.20:8103"
	seriesAt = "http://192.168.1.20:8104"
	loadsAt  = "http://192.168.1.20:8105"
)

// withFilms adds an app with three pages: the main one, series and loads.
func (h *house) withFilms() {
	h.t.Helper()
	at := h.dialer["notes/Web_1:80"]
	h.dialer["films/Web_1:80"], h.dialer["films/series:8989"], h.dialer["films/loads:8080"] = at, at, at
	h.addPlan(spec.Plan{App: "films", Title: "Films", Web: webOf(), Pages: []spec.Page{
		{Service: "series", Port: 8989, Title: "Sonarr"}, {Service: "loads", Port: 8080, Title: "SABnzbd", Host: "sabnzbd"},
	}})
}

func filmsAtHome(t *testing.T) *house {
	t.Helper()
	h := atHome(t)
	h.withFilms()
	_, err := h.store.Q.ServerAppPortSet(t.Context(), db.ServerAppPortSetParams{Port: 8103, ID: "films"})
	h.must(err)
	for service, port := range map[string]int64{"series": 8104, "loads": 8105, "off": 8106} {
		h.must(h.store.Q.PagePortPut(t.Context(), db.PagePortPutParams{App: "films", Service: service, Port: port}))
	}
	return h
}

// inAt is the cookie of a browser that was let in at a page.
func (h *house) inAt(v door.Visitor, key, host string) string {
	h.t.Helper()
	nonce, hash := h.begin(host, "/")
	to, err := h.door.Enter(h.t.Context(), v, key, hash)
	h.must(err)
	path, ok := strings.CutPrefix(to, "https://"+host)
	a := h.ask(http.MethodGet, host, path, "Cookie: "+nonce)
	if !ok || a.StatusCode != http.StatusOK {
		h.t.Fatal(to, a.StatusCode, a.body)
	}
	return "Cookie: " + theDoor + "=" + a.cookie(theDoor).Value
}

func TestAStrangerGetsNoPageOfAnApp(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.withFilms()
	for _, host := range []string{films, series, loads} {
		for _, path := range []string{"/", "/x.js", "/login"} {
			for _, method := range []string{http.MethodGet, http.MethodPost} {
				if a := h.ask(method, host, path); a.StatusCode != http.StatusUnauthorized {
					t.Error(method, host, path, a.StatusCode)
				}
			}
		}
	}
	// The main page has a path without a sign-in, from home. It is no path of the others.
	for host, want := range map[string]int{films: http.StatusOK, series: http.StatusUnauthorized, loads: http.StatusUnauthorized} {
		if a := h.ask(http.MethodGet, host, "/api/x", "X-Forwarded-For: 192.168.1.7", "X-Forwarded-Proto: https"); a.StatusCode != want {
			t.Error("a path without a sign-in", host, a.StatusCode)
		}
	}
	if h.reached() != 1 {
		t.Error("something reached a program", h.reached())
	}
	for host, want := range map[string]string{films: "/open/films", series: "/open/films?page=series"} {
		_, hash := h.begin(host, "/")
		mark := "?"
		if strings.Contains(want, "?") {
			mark = "&"
		}
		if a := h.ask(http.MethodGet, host, "/", page); !strings.HasPrefix(a.Header.Get("Location"), h.panel+want+mark+"n=") || hash == "" {
			t.Error(host, a.Header.Get("Location"))
		}
	}
}

func TestTheRightToAnAppIsOneToEachOfItsPages(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.withFilms()
	owner, anna := door.Visitor{Session: h.owner}, h.anna()
	_, hash := h.begin(series, "/")
	for _, key := range []string{"films", "films/series"} {
		if _, err := h.door.Enter(t.Context(), anna, key, hash); err != door.ErrClosed { //nolint:errorlint // it is the error itself
			t.Error("a member without the app", key, err)
		}
		if _, err := h.door.Open(t.Context(), anna, key, false, false); err != door.ErrClosed { //nolint:errorlint // it is the error itself
			t.Error("a member without the app", key, err)
		}
	}
	h.must(h.store.Q.PersonAppPut(t.Context(), db.PersonAppPutParams{Person: "anna", App: "films"}))
	at := map[string]string{"films": films, "films/series": series, "films/loads": loads}
	cookies := map[string]string{}
	for key, host := range at {
		cookies[key] = h.inAt(anna, key, host)
		if a := h.ask(http.MethodPost, host, "/x", cookies[key], "Origin: https://"+host); a.StatusCode != http.StatusOK {
			t.Error(key, a.StatusCode)
		}
	}
	if a := h.ask(http.MethodPost, series, "/x", cookies["films/series"], "Origin: https://"+loads, "Sec-Fetch-Site: same-site"); a.StatusCode != http.StatusForbidden {
		t.Error("another page of the app changes something here", a.StatusCode)
	}
	h.must(h.store.Q.PersonAppsClear(t.Context(), "anna"))
	for key, host := range at {
		if a := h.ask(http.MethodGet, host, "/", cookies[key]); a.StatusCode != http.StatusForbidden {
			t.Error("the right is gone", key, a.StatusCode)
		}
	}

	nonce, hash := h.begin(series, "/")
	to, err := h.door.Enter(t.Context(), owner, "films/series", hash)
	h.must(err)
	_, code, _ := strings.Cut(to, series)
	if a := h.ask(http.MethodGet, loads, code, "Cookie: "+nonce); a.StatusCode != http.StatusForbidden {
		t.Error("a code of one page works at another", a.StatusCode)
	}
	for _, key := range []string{"films/off", "films/Web_1", "films/", "films/a/b", "none/series", "/series"} {
		if _, err := h.door.Enter(t.Context(), owner, key, hash); err != door.ErrNoApp { //nolint:errorlint // it is the error itself
			t.Error(key, err)
		}
	}
}

func TestAKeyOpensEachPageOfItsAppAndNoOther(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.withFilms()
	key, id := h.key("", "films")
	other, _ := h.key("", "notes")
	for _, host := range []string{films, series, loads} {
		if a := h.ask(http.MethodPost, host, "/x", key); a.StatusCode != http.StatusOK {
			t.Error(host, a.StatusCode)
		}
		if got := h.last().Header.Get(devicekeys.Header); got != "" {
			t.Error("the program hears of the key", host)
		}
		if a := h.ask(http.MethodGet, host, "/", other); a.StatusCode != http.StatusUnauthorized {
			t.Error("the key of another app", host, a.StatusCode)
		}
	}
	if a := h.ask(http.MethodGet, notes, "/", key); a.StatusCode != http.StatusUnauthorized {
		t.Error("another app", a.StatusCode)
	}
	h.must(h.keys.End(t.Context(), "", "films", id))
	for _, host := range []string{films, series, loads} {
		if a := h.ask(http.MethodGet, host, "/", key); a.StatusCode != http.StatusUnauthorized {
			t.Error("an ended key", host, a.StatusCode)
		}
	}
}

func TestWrongKeysAreCountedOverAllPagesOfAnApp(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.withFilms()
	good, _ := h.key("", "films")
	hosts := []string{films, series, loads}
	for i := range door.MaxWrong {
		if a := h.ask(http.MethodGet, hosts[i%3], "/", keyHead+"pcd_"+strconv.Itoa(i)); a.StatusCode != http.StatusUnauthorized {
			t.Fatal(i, a.StatusCode)
		}
	}
	for _, host := range hosts {
		if a := h.ask(http.MethodGet, host, "/", keyHead+"pcd_x"); a.StatusCode != http.StatusTooManyRequests {
			t.Error("more tries at another page", host, a.StatusCode)
		}
		if a := h.ask(http.MethodGet, host, "/", good); a.StatusCode != http.StatusOK {
			t.Error("a good key is stopped", host, a.StatusCode)
		}
	}
	if a := h.ask(http.MethodGet, notes, "/", keyHead+"pcd_x"); a.StatusCode != http.StatusUnauthorized {
		t.Error("another app is stopped", a.StatusCode)
	}
}

func TestPagesAtPortsKeepTheirCookiesApart(t *testing.T) {
	t.Parallel()
	h := filmsAtHome(t)
	h.app = signsIn
	b := h.browser()
	first := b.begin("films", filmsAt)
	second := map[string]string{}
	for service, at := range map[string]string{"series": seriesAt, "loads": loadsAt} {
		a := b.ask(http.MethodGet, at+"/deep", accepts)
		to, err := url.Parse(a.Header.Get("Location"))
		if h.must(err); to.Path != "/open/films" || to.Query().Get("page") != service {
			t.Fatal(to)
		}
		second[service] = to.Query().Get("n")
	}
	if second["series"] == second["loads"] || second["series"] == first {
		t.Error("two pages have one nonce")
	}
	b.end("films/series", seriesAt, second["series"])
	for _, at := range []string{loadsAt, filmsAt} {
		if a := b.ask(http.MethodGet, at+"/"); a.StatusCode != http.StatusUnauthorized {
			t.Error("a page is open whose storage nobody emptied", at, a.StatusCode)
		}
	}
	b.end("films/loads", loadsAt, second["loads"])
	b.end("films", filmsAt, first)
	for name, at := range map[string]string{"series": seriesAt, "loads": loadsAt, "main": filmsAt} {
		if a := b.ask(http.MethodGet, at+"/in?"+name); a.StatusCode != http.StatusOK {
			t.Error(name, a.StatusCode)
		}
	}
	for name, at := range map[string]string{"series": seriesAt, "loads": loadsAt, "main": filmsAt} {
		if a := b.ask(http.MethodPost, at+"/x", "Origin: "+at); a.StatusCode != http.StatusOK || h.heard() != "session="+name+"; csrf=c-"+name {
			t.Errorf("%s: %d %q", name, a.StatusCode, h.heard())
		}
	}
	if a := b.ask(http.MethodPost, seriesAt+"/x", "Origin: "+loadsAt); a.StatusCode != http.StatusForbidden {
		t.Error("another page of the app changes something here", a.StatusCode)
	}
	if a := b.ask(http.MethodGet, notesAt+"/", accepts); a.StatusCode != http.StatusSeeOther {
		t.Error("another app is open", a.StatusCode)
	}
}

func TestWhichPageIsAtAPort(t *testing.T) {
	t.Parallel()
	h := filmsAtHome(t)
	for key, want := range map[string]string{"films": filmsAt, "films/series": seriesAt, "films/loads": loadsAt, "films/off": "", "notes": notesAt} {
		if at, _ := h.stored.Address(t.Context(), key); at != want {
			t.Error(key, at)
		}
	}
	b := h.browser()
	if a := b.ask(http.MethodGet, "http://"+homeHost+":8106/", accepts); a.StatusCode != http.StatusMisdirectedRequest || a.Header.Get("Location") != "" {
		t.Error("a page that is off", a.StatusCode)
	}
	h.stored.Zone = func(context.Context) string { return zone }
	if a := b.ask(http.MethodGet, seriesAt+"/"); a.StatusCode != http.StatusMisdirectedRequest || !strings.Contains(a.body, `href="https://`+series+`/"`) {
		t.Error(a.StatusCode, a.body)
	}
	h.state("films", "removed")
	h.stored.Zone = func(context.Context) string { return "" }
	for _, at := range []string{filmsAt, seriesAt} {
		if a := b.ask(http.MethodGet, at+"/", accepts); a.StatusCode != http.StatusMisdirectedRequest {
			t.Error("a removed app", at, a.StatusCode)
		}
	}
}

func TestAnAppWinsOverTheLabelOfAPage(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.withFilms()
	see := func(when string, want map[string]string) {
		t.Helper()
		for host, key := range want {
			if got, ok := h.stored.App(t.Context(), host+".apps.example"); got != key || ok != (key != "") {
				t.Errorf("%s: %s is %q", when, host, got)
			}
			if at, _ := h.stored.Address(t.Context(), key); key != "" && at != "https://"+host+".apps.example" {
				t.Errorf("%s: %s opens at %q", when, key, at)
			}
		}
	}
	see("alone", map[string]string{"films": "films", "films-series": "films/series", "films-loads": "films/loads", "films-off": "", "films-series-page": ""})
	h.addApp("films-series", webOf())
	named := webOf()
	named.Name = "films-loads"
	h.addApp("mail", named)
	see("beside others", map[string]string{"films-series": "films-series", "films-series-page": "films/series", "films-loads": "mail", "films-loads-page": "films/loads"})
	h.addApp("films-series-page", webOf())
	see("no name left", map[string]string{"films-series-page": "films-series-page"})
	if at, ok := h.stored.Address(t.Context(), "films/series"); ok {
		t.Error(at)
	}
	h.stored.Taken = func(_ context.Context, host string) bool { return host == "films-loads-page.apps.example" }
	see("the panel has it", map[string]string{"films-loads-page": ""})

	long := strings.Repeat("a", 30)
	h.addPlan(spec.Plan{App: long, Title: "Long", Web: webOf(), Pages: []spec.Page{{Service: strings.Repeat("b", 32), Port: 1}, {Service: strings.Repeat("c", 33), Port: 2}}})
	labels, err := h.stored.Labels(t.Context())
	h.must(err)
	if labels[long+"-"+strings.Repeat("b", 32)] == "" {
		t.Error("63 signs are too many")
	}
	for label := range labels {
		if len(label) > 63 {
			t.Error(label)
		}
	}
}

func TestOnePageThatFailsLeavesTheOthersOpen(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.withFilms()
	h.dialer["films/series:8989"] = "127.0.0.1:1"
	h.state("films", "failing")
	h.state("notes", "failing")
	key, _ := h.key("", "films")
	one, _ := h.key("", "notes")
	for host, want := range map[string]int{films: http.StatusOK, loads: http.StatusOK, series: http.StatusServiceUnavailable} {
		if a := h.ask(http.MethodGet, host, "/", key); a.StatusCode != want || want != http.StatusOK && !strings.Contains(a.body, "Sonarr in Films does not work right now") {
			t.Error(host, a.StatusCode, a.body)
		}
	}
	if a := h.ask(http.MethodGet, notes, "/", one); a.StatusCode != http.StatusServiceUnavailable || !strings.Contains(a.body, "Notes does not work right now") {
		t.Error("an app with one page", a.StatusCode)
	}
	h.state("films", "stopped")
	if a := h.ask(http.MethodGet, loads, "/", key); a.StatusCode != http.StatusServiceUnavailable || !strings.Contains(a.body, "is stopped") {
		t.Error("a stopped app", a.StatusCode)
	}
}

func TestARedirectToTheNameAPageWasAskedByLeadsToThePage(t *testing.T) {
	t.Parallel()
	h := filmsAtHome(t)
	h.app = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", r.URL.Query().Get("to"))
		w.WriteHeader(http.StatusSeeOther)
	}
	key, _ := h.key("", "films")
	b := h.browser()
	see := func(at string) {
		t.Helper()
		for to, want := range map[string]string{
			"https://sabnzbd/config/nzbsearch":      at + "/config/nzbsearch",
			"http://SABnzbd:8080/a%2Fb?c=d%20e#f":   at + "/a%2Fb?c=d%20e#f",
			"//sabnzbd/x":                           at + "/x",
			"http://u:p@sabnzbd/x":                  at + "/x",
			"/config":                               "/config",
			"../x":                                  "../x",
			"http://sabnzbd:9999/x":                 "http://sabnzbd:9999/x",
			"https://sabnzbd.org/x":                 "https://sabnzbd.org/x",
			"https://elsewhere.example/?to=sabnzbd": "https://elsewhere.example/?to=sabnzbd",
			"sabnzbd://sabnzbd/x":                   "sabnzbd://sabnzbd/x",
		} {
			var a answer
			if strings.HasPrefix(at, "https") {
				a = h.ask(http.MethodGet, loads, "/go?to="+url.QueryEscape(to), key)
			} else {
				a = b.ask(http.MethodGet, at+"/go?to="+url.QueryEscape(to), key)
			}
			if got := a.Header.Get("Location"); a.StatusCode != http.StatusSeeOther || got != want {
				t.Errorf("%s: %s leads to %s", at, to, got)
			}
		}
		if h.last().Host != "sabnzbd" {
			t.Error(h.last().Host)
		}
	}
	see(loadsAt)
	if a := b.ask(http.MethodGet, seriesAt+"/go?to="+url.QueryEscape("https://sabnzbd/x"), key); a.Header.Get("Location") != "https://sabnzbd/x" {
		t.Error("a page without such a name", a.Header)
	}
	h.stored.Zone = func(context.Context) string { return zone }
	h.at = h.serve(door.Serve)
	see("https://" + loads)
}

func TestOnlyTheMainPageSignsSomebodyIn(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.withFilms()
	s := h.signing("https://panel.example")
	who := door.Visitor{Session: h.owner}
	for key, host := range map[string]string{"films/series": series, "films": films} {
		s.mu.Lock()
		s.asked = nil
		s.mu.Unlock()
		o := h.opens(who, key)
		if o.Action != "https://"+host+"/.popcan/enter" {
			t.Error(o.Action)
		}
		if a := h.sends(notes, h.opens(who, key).Ticket, "Origin: https://panel.example"); a.StatusCode != http.StatusForbidden {
			t.Error("a ticket of one page works at another", a.StatusCode)
		}
		a := h.sends(host, o.Ticket, "Origin: https://panel.example")
		s.mu.Lock()
		asked := len(s.asked)
		s.mu.Unlock()
		if a.StatusCode != http.StatusOK || (asked == 1) != (key == "films") {
			t.Error(key, a.StatusCode, asked)
		}
	}
}
