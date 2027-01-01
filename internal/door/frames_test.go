package door_test

import (
	"cmp"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// engine is what differs between browsers here.
type engine struct {
	// localSecure: cookies for https are kept and sent over http at localhost too.
	localSecure bool
	// says: it tells what it opens with Sec-Fetch heads where the address counts as safe.
	says bool
	// parts: it knows Partitioned. shut: a frame of another site keeps no other cookies.
	parts, shut bool
}

var engines = map[string]engine{
	"chrome":     {localSecure: true, says: true, parts: true, shut: true},
	"firefox":    {localSecure: true, says: true, parts: true, shut: true},
	"old chrome": {localSecure: true, says: true},
	"safari":     {says: true, parts: true, shut: true},
	"old safari": {shut: true},
}

type kept struct{ part, host, name, path, value string }

// seat is one browser with its cookies.
type seat struct {
	engine
	h   *house
	jar []kept
	lax map[kept]bool
	tls map[kept]bool
	// who is what the entry page left in the storage, which is apart for each page on top.
	who map[string]string
}

func (h *house) seat(e engine) *seat {
	return &seat{engine: e, h: h, lax: map[kept]bool{}, tls: map[kept]bool{}, who: map[string]string{}}
}

func hostOf(address string) string {
	u, _ := url.Parse(address)
	return u.Hostname()
}

func (s *seat) safe(address string) bool {
	host := hostOf(address)
	return strings.HasPrefix(address, "https://") || s.localSecure && (host == "localhost" || strings.HasSuffix(host, ".localhost"))
}

func (s *seat) keep(top, address string, a answer) {
	apart := !door.SameSite(top, address)
	for _, line := range a.Header.Values("Set-Cookie") {
		c, err := http.ParseSetCookie(line)
		s.h.must(err)
		none := c.SameSite == http.SameSiteNoneMode
		if c.Secure && !s.safe(address) || none && !c.Secure || apart && (!none || s.shut && (!s.parts || !c.Partitioned)) ||
			strings.HasPrefix(c.Name, "__") && !strings.HasPrefix(address, "https://") {
			continue
		}
		k := kept{host: hostOf(address), name: c.Name, path: cmp.Or(c.Path, "/")}
		if c.Partitioned && s.parts {
			k.part = top
		}
		s.jar = slices.DeleteFunc(s.jar, func(o kept) bool {
			return o.part == k.part && o.host == k.host && o.name == k.name && o.path == k.path
		})
		if c.MaxAge < 0 {
			continue
		}
		k.value = c.Value
		s.jar = append(s.jar, k)
		s.lax[k], s.tls[k] = !none, c.Secure
	}
}

// cookies leaves Lax ones out in a frame of another site and for a form that one sends.
func (s *seat) cookies(top, from, address, path string) string {
	apart, out := !door.SameSite(top, address) || !door.SameSite(from, address), []string{}
	for _, k := range s.jar {
		if k.host == hostOf(address) && strings.HasPrefix(path, k.path) && (k.part == "" || k.part == top) && (!apart || !s.lax[k]) && (!s.tls[k] || s.safe(address)) {
			out = append(out, k.name+"="+k.value)
		}
	}
	return strings.Join(out, "; ")
}

func (s *seat) ask(method, top, address, body string, heads map[string]string) answer {
	s.h.t.Helper()
	u, err := url.Parse(address)
	s.h.must(err)
	r := httptest.NewRequestWithContext(s.h.t.Context(), method, address, strings.NewReader(body))
	r.RemoteAddr = "192.168.1.7:50000"
	r.Header.Set("Accept", "text/html,*/*;q=0.8")
	if c := s.cookies(top, cmp.Or(heads["Origin"], top), address, cmp.Or(u.Path, "/")); c != "" {
		r.Header.Set("Cookie", c)
	}
	if s.says && (strings.HasPrefix(address, "https://") || strings.HasSuffix(hostOf(address), "localhost")) {
		dest := "document"
		if top != u.Scheme+"://"+u.Host {
			dest = "iframe"
		}
		r.Header.Set("Sec-Fetch-Dest", dest)
		r.Header.Set("Sec-Fetch-Mode", "navigate")
	}
	for k, v := range heads {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	if port := u.Port(); strings.HasPrefix(port, "81") {
		s.h.door.AtPort(map[string]int{"8101": 8101}[port]).ServeHTTP(w, r)
	} else {
		s.h.door.ServeHTTP(w, r)
	}
	res := w.Result()
	defer res.Body.Close()
	text, err := io.ReadAll(res.Body)
	s.h.must(err)
	a := answer{res, string(text)}
	s.keep(top, address, a)
	return a
}

// goes follows redirects and the entry page to what somebody sees in the end.
func (s *seat) goes(top, panel, at string, a answer) (answer, string) {
	s.h.t.Helper()
	for range 8 {
		to := a.Header.Get("Location")
		if strings.Contains(a.body, "data-give=") {
			next, who, _ := a.given(s.h.t)
			step := "/.popcan/enter?kept=" + url.QueryEscape(next)
			if to = next; top != at {
				to = step
			}
			if s.who[top+" "+at] != who {
				s.who[top+" "+at], to = who, step+"&others"
			}
		}
		switch hash, left := strings.CutPrefix(to, panel+"/open/notes?n="); {
		case to == "":
			return a, seen(a, top, at)
		case left && top != at:
			return a, "the panel in its own frame"
		case left:
			in, err := s.h.door.Enter(s.h.t.Context(), door.Visitor{Session: s.h.owner}, "notes", hash)
			s.h.must(err)
			to = in
		case strings.HasPrefix(to, "/"):
			to = at + to
		}
		a = s.ask(http.MethodGet, top, to, "", nil)
	}
	return a, "a loop"
}

func seen(a answer, top, at string) string {
	policies := strings.Join(a.Header.Values("Content-Security-Policy"), "; ")
	switch {
	case top != at && !strings.Contains(policies, "frame-ancestors 'self' "+top):
		return "nothing, the browser shuts the frame"
	case strings.Contains(a.body, "the app"):
		return "app"
	case strings.Contains(a.body, "Notes needs a tab of its own") && strings.Contains(a.body, `href="`+top+`/open/notes" target="_blank" rel="noopener">Open in a new tab<`):
		return "page with a tab"
	}
	return a.Status + " " + a.body
}

const (
	inFrame = "app"
	tabPage = "page with a tab"
	tabNow  = "tab at once"
)

func TestWhereAnAppOpensInThePanel(t *testing.T) {
	t.Parallel()
	all := func(want string) map[string]string {
		out := map[string]string{}
		for name := range engines {
			out[name] = want
		}
		return out
	}
	but := func(want map[string]string, other string, names ...string) map[string]string {
		for _, name := range names {
			want[name] = other
		}
		return want
	}
	for what, c := range map[string]struct {
		panel, zone, asks string
		host              string
		want              map[string]string
	}{
		"names at localhost":              {panel: "http://localhost:8080", zone: "http://apps.localhost:8082", want: but(all(inFrame), tabPage, "safari", "old safari")},
		"a port at localhost":             {panel: "http://localhost:8080", host: "localhost", want: all(inFrame)},
		"a port at an address":            {panel: "http://192.168.1.20:8080", host: "192.168.1.20", want: all(inFrame)},
		"names beside a name at home":     {panel: "http://box.home.arpa:8080", zone: "http://apps.box.home.arpa:8082", want: all(inFrame)},
		"names beside an address at home": {panel: "http://192.168.1.20:8080", zone: "http://apps.home.arpa:8082", want: all(tabNow)},
		"one domain with https":           {panel: "https://panel.own.example", zone: "https://apps.own.example", want: all(inFrame)},
		"two domains with https":          {panel: "https://anna.panel.test", zone: "https://apps.example", want: but(all(inFrame), tabPage, "old safari")},
		"one domain without https":        {panel: "http://panel.own.example", zone: "http://apps.own.example", want: all(inFrame)},
		"two domains without https":       {panel: "http://panel.test", zone: "http://apps.example", want: all(tabNow)},
		"only the panel with https":       {panel: "https://panel.own.example", zone: "http://apps.own.example", want: all(tabNow)},
		"only the app with https":         {panel: "http://192.168.1.20:8080", zone: "https://apps.own.example", want: but(all(inFrame), tabPage, "old safari")},
		"the panel at another address":    {panel: "http://localhost:8080", zone: "http://apps.localhost:8082", asks: "http://127.0.0.1:8080", want: all(tabNow)},
	} {
		for name, e := range engines {
			t.Run(what+"/"+name, func(t *testing.T) {
				t.Parallel()
				h := build(t)
				at := strings.Replace(c.zone, "://", "://notes.", 1)
				if c.host != "" {
					h = atHome(t)
					at = "http://" + c.host + ":8101"
					h.stored.Home = func(context.Context) door.Home { return door.Home{On: true, Host: c.host} }
				}
				h.signing(c.panel)
				h.stored.Zone = func(context.Context) string { return c.zone }
				h.app = func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/login" {
						w.Header().Add("Set-Cookie", "late=1; Path=/; HttpOnly; SameSite=Lax")
					}
					_, _ = io.WriteString(w, "the app")
				}
				o, err := h.door.Open(api.WithRequest(t.Context(), api.Request{Page: cmp.Or(c.asks, c.panel)}), door.Visitor{Session: h.owner}, "notes", false, true)
				h.must(err)
				s, got := h.seat(e), tabNow
				if o.Frame {
					form := url.Values{"ticket": {o.Ticket}}.Encode()
					a := s.ask(http.MethodPost, c.panel, o.Action, form, map[string]string{"Origin": c.panel, "Content-Type": "application/x-www-form-urlencoded"})
					_, got = s.goes(c.panel, c.panel, at, a)
				}
				if got != c.want[name] {
					t.Errorf("in the panel: %s, not %s", got, c.want[name])
				}
				if got == inFrame {
					s.ask(http.MethodGet, c.panel, at+"/login", "", nil)
					s.ask(http.MethodGet, c.panel, at+"/later", "", nil)
					if heard := h.heard(); !strings.Contains(heard, "sid=notes-owner") || !strings.Contains(heard, "late=1") || strings.Contains(heard, "popcan") {
						t.Errorf("the app in the frame hears %q", heard)
					}
				}
				if _, got := s.goes(at, c.panel, at, s.ask(http.MethodGet, at, at+"/", "", nil)); got != "app" {
					t.Errorf("in a tab: %s", got)
				}
				s.ask(http.MethodGet, at, at+"/login", "", nil)
				s.ask(http.MethodGet, at, at+"/later", "", nil)
				if heard := h.heard(); strings.Count(heard, "late=1") != 1 {
					t.Errorf("the app in a tab hears %q", heard)
				}
				if got == inFrame {
					if _, got := s.goes(c.panel, c.panel, at, s.ask(http.MethodGet, c.panel, at+"/", "", nil)); got != "app" {
						t.Errorf("in the frame after a tab: %s", got)
					}
				}
			})
		}
	}
}

const (
	localPanel = "http://localhost:8080"
	localNotes = "notes.apps.localhost:8082"
	plainDoor  = "popcan_door"
	iframe     = "Sec-Fetch-Dest: iframe"
)

func atLocalhost(t *testing.T) *house {
	t.Helper()
	h := build(t)
	h.signing(localPanel)
	h.stored.Zone = func(context.Context) string { return "http://apps.localhost:8082" }
	h.app = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Set-Cookie", "a=1; samesite=Strict; Path=/x")
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><head></head></html>")
	}
	return h
}

func (h *house) enters(heads ...string) (answer, string) {
	h.t.Helper()
	a := h.sends(localNotes, h.opens(door.Visitor{Session: h.owner}, "notes").Ticket, append(heads, "Origin: "+localPanel)...)
	c := a.cookie(plainDoor)
	if a.StatusCode != http.StatusOK || c.Value == "" {
		h.t.Fatal(a.StatusCode, a.Header, a.body)
	}
	return a, "Cookie: " + plainDoor + "=" + c.Value
}

func TestTheGuardsOfAFrameHoldAtLocalhost(t *testing.T) {
	t.Parallel()
	h := atLocalhost(t)
	in, frame := h.enters(iframe)
	for _, line := range in.Header.Values("Set-Cookie") {
		if !strings.HasSuffix(line, "; Secure; SameSite=None; Partitioned") || strings.HasPrefix(line, "__") || strings.Count(line, "SameSite") != 1 {
			t.Error(line)
		}
	}
	out, tab := h.enters("Sec-Fetch-Dest: document")
	for _, line := range out.Header.Values("Set-Cookie") {
		if strings.Contains(line, "Secure") || strings.Contains(line, "None") || strings.Contains(line, "Partitioned") {
			t.Error("a tab:", line)
		}
	}
	for what, c := range map[string]struct {
		heads  []string
		cookie string
		apart  bool
	}{
		"the frame":                      {[]string{frame, iframe}, "a=1; Path=/x; Secure; SameSite=None; Partitioned", true},
		"a tab":                          {[]string{tab, "Sec-Fetch-Dest: document"}, "a=1; samesite=Strict; Path=/x", false},
		"a frame of the app in its tab":  {[]string{tab, iframe}, "a=1; samesite=Strict; Path=/x", false},
		"a tab with a made-up frame":     {[]string{"Cookie: " + plainDoor + "=frame-x; " + strings.TrimPrefix(tab, "Cookie: "), "Sec-Fetch-Dest: document"}, "a=1; samesite=Strict; Path=/x", false},
		"the frame beside a made-up tab": {[]string{"Cookie: " + plainDoor + "=x; " + strings.TrimPrefix(frame, "Cookie: "), iframe}, "a=1; Path=/x; Secure; SameSite=None; Partitioned", true},
	} {
		a := h.ask(http.MethodGet, localNotes, "/", append(c.heads, page, accepts)...)
		if got := a.Header.Get("Set-Cookie"); a.StatusCode != http.StatusOK || got != c.cookie || strings.Contains(a.body, "data-apart") != c.apart || !strings.Contains(a.Header.Get("Cache-Control"), "no-cache") {
			t.Errorf("%s: %d %q %s %v", what, a.StatusCode, got, a.body, a.Header)
		}
	}
	for what, mine := range map[string]string{"in the frame": frame, "in a tab": tab} {
		if a := h.ask(http.MethodGet, localNotes, "/x.js", mine, "Sec-Fetch-Site: cross-site", "Sec-Fetch-Mode: no-cors"); a.StatusCode != http.StatusForbidden {
			t.Error(what, "a page of another site got a part of the app", a.StatusCode)
		}
		if a := h.ask(http.MethodGet, localNotes, "/x.js", mine, "Sec-Fetch-Site: same-origin", "Sec-Fetch-Mode: no-cors"); a.StatusCode != http.StatusOK {
			t.Error(what, "the app's own part", a.StatusCode)
		}
		if a := h.ask(http.MethodPost, localNotes, "/", mine, "Origin: http://photos.apps.localhost:8082", "Sec-Fetch-Site: same-site"); a.StatusCode != http.StatusForbidden {
			t.Error(what, "a neighbour changed something", a.StatusCode)
		}
	}
	if a := h.ask(http.MethodGet, localNotes, "/.popcan/c.js"); a.StatusCode != http.StatusOK || !strings.Contains(a.body, "Partitioned") {
		t.Error(a.StatusCode)
	}
}

func TestAnAppWithItsOwnSignInIsGuardedAtLocalhostToo(t *testing.T) {
	t.Parallel()
	h := atLocalhost(t)
	web := webOf()
	web.SignIn = spec.SignInApp
	h.addApp("cellar", web)
	h.stored.Frames = func(context.Context, string) bool { return true }
	const cellar = "cellar.apps.localhost:8082"
	if a := h.ask(http.MethodGet, cellar, "/x.js", "Sec-Fetch-Site: cross-site", "Sec-Fetch-Mode: no-cors"); a.StatusCode != http.StatusForbidden {
		t.Error(a.StatusCode)
	}
	if a := h.ask(http.MethodGet, cellar, "/", page, accepts, "Sec-Fetch-Site: cross-site"); a.StatusCode != http.StatusOK || strings.Contains(a.body, "data-apart") {
		t.Error(a.StatusCode, a.body)
	}
}

func TestTheStepAfterTheEntryPageLeadsNowhereElse(t *testing.T) {
	t.Parallel()
	h := atLocalhost(t)
	_, mine := h.enters(iframe)
	for to, want := range map[string]string{"/a?b=c": "/a?b=c", "//evil.example": "/", "https://evil.example": "/", `/\evil.example`: "/", "": "/"} {
		a := h.ask(http.MethodGet, localNotes, "/.popcan/enter?kept="+url.QueryEscape(to), mine, page, iframe)
		if a.StatusCode != http.StatusSeeOther || a.Header.Get("Location") != "http://"+localNotes+want {
			t.Error(to, a.StatusCode, a.Header)
		}
	}
	for what, heads := range map[string][]string{"no cookie": nil, "a made-up one": {"Cookie: " + plainDoor + "=frame-x"}} {
		a := h.ask(http.MethodGet, localNotes, "/.popcan/enter?kept=%2F", append(heads, page)...)
		if a.StatusCode != http.StatusOK || !strings.Contains(a.body, "Notes needs a tab of its own") || len(a.Cookies()) != 0 || !strings.HasSuffix(a.Header.Get("Content-Security-Policy"), "frame-ancestors 'self' "+localPanel) {
			t.Error(what, a.StatusCode, a.Header, a.body)
		}
	}
}

func TestTheNextPersonInATabGetsNothingOfTheOneBefore(t *testing.T) {
	t.Parallel()
	for name, e := range engines {
		for _, panel := range []string{localPanel, "https://anna.panel.test"} {
			t.Run(name+" "+panel, func(t *testing.T) {
				t.Parallel()
				h := atLocalhost(t)
				s := h.signing(panel)
				at := "http://" + localNotes
				if panel != localPanel {
					h.stored.Zone = func(context.Context) string { return "https://apps.example" }
					h.stored.Frames = func(context.Context, string) bool { return false }
					at = "https://notes.apps.example"
				}
				h.app = func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/login" {
						w.Header().Add("Set-Cookie", "account=first; Path=/; HttpOnly; SameSite=Lax")
						w.Header().Add("Set-Cookie", "strict=first; Path=/; SameSite=Strict")
					}
					_, _ = io.WriteString(w, "the app")
				}
				b := h.seat(e)
				open := func(v door.Visitor) {
					t.Helper()
					form := url.Values{"ticket": {h.opens(v, "notes").Ticket}, "to": {"/start"}}.Encode()
					a := b.ask(http.MethodPost, at, at+"/.popcan/enter", form, map[string]string{"Origin": panel, "Content-Type": "application/x-www-form-urlencoded"})
					if _, got := b.goes(at, panel, at, a); got != "app" || h.last().URL.Path != "/start" {
						t.Fatal(got, h.last().URL)
					}
				}
				open(door.Visitor{Session: h.owner})
				b.ask(http.MethodGet, at, at+"/login", "", nil)
				open(door.Visitor{Session: h.owner})
				if heard := h.heard(); !strings.Contains(heard, "account=first") || !strings.Contains(heard, "sid=notes-owner") {
					t.Errorf("the same person lost the sign-in: %q", heard)
				}
				anna := h.anna()
				open(anna)
				if heard := h.heard(); heard != "sid=notes-"+anna.Person+"; seen=1" {
					t.Errorf("the next person goes on with %q", heard)
				}
				s.mu.Lock()
				s.err = serverapps.ErrNoSignIn
				s.mu.Unlock()
				open(door.Visitor{Session: h.owner})
				if heard := h.heard(); heard != "seen=1" {
					t.Errorf("without a sign-in of their own: %q", heard)
				}
			})
		}
	}
}

func TestOnlyTheEntryPageEndsWhatOthersLeft(t *testing.T) {
	t.Parallel()
	h := atLocalhost(t)
	_, mine := h.enters("Sec-Fetch-Dest: document")
	mine += `; sid=notes-owner; old="x"; a[b]=1`
	for what, c := range map[string]struct {
		heads []string
		ends  int
	}{
		"the entry page":         {[]string{"Sec-Fetch-Site: same-origin"}, 2},
		"a browser without them": {nil, 2},
		"a link of another site": {[]string{"Sec-Fetch-Site: cross-site"}, 0},
		"a link of a neighbour":  {[]string{"Sec-Fetch-Site: same-site"}, 0},
	} {
		a := h.ask(http.MethodGet, localNotes, "/.popcan/enter?kept=%2Fx&others", append(c.heads, mine, page)...)
		set := a.Header.Values("Set-Cookie")
		if a.Header.Get("Location") != "http://"+localNotes+"/x" || len(set) != c.ends || c.ends > 0 && !slices.Equal(set, []string{"old=; Path=/; Max-Age=0", "a[b]=; Path=/; Max-Age=0"}) {
			t.Error(what, a.StatusCode, a.Header)
		}
	}
}

func TestTheStepAfterTheEntryPageInATab(t *testing.T) {
	t.Parallel()
	h := atLocalhost(t)
	in, mine := h.enters("Sec-Fetch-Dest: document", "Cookie: old=1; a[b]=1")
	for _, want := range []string{"old=; Path=/; Max-Age=0", "a[b]=; Path=/; Max-Age=0"} {
		if !slices.Contains(in.Header.Values("Set-Cookie"), want) {
			t.Error("not ended at the way in:", want, in.Header)
		}
	}
	if !strings.Contains(in.body, `to = step + "&others"`) {
		t.Error(in.body)
	}
	for to, want := range map[string]string{"http://" + localNotes + "/deep?a=b": "/deep?a=b", "http://" + localNotes + ".evil.example/": "/", "http://" + localNotes + "//evil.example": "/"} {
		if a := h.ask(http.MethodGet, localNotes, "/.popcan/enter?others&kept="+url.QueryEscape(to), mine, page); a.Header.Get("Location") != "http://"+localNotes+want {
			t.Error(to, a.Header)
		}
	}
	if a := h.ask(http.MethodGet, localNotes, "/.popcan/enter?others&kept=%2F", page, "Sec-Fetch-Dest: document"); a.StatusCode != http.StatusSeeOther || !strings.HasPrefix(a.Header.Get("Location"), localPanel+"/open/notes?n=") {
		t.Error("a tab that kept nothing", a.StatusCode, a.Header, a.body)
	}
}

func TestAFrameOfTheAppInItsOwnTabGetsPlainCookies(t *testing.T) {
	t.Parallel()
	h := atLocalhost(t)
	web := webOf()
	web.SignIn = spec.SignInApp
	h.addApp("cellar", web)
	h.stored.Frames = func(context.Context, string) bool { return true }
	a := h.ask(http.MethodGet, "cellar.apps.localhost:8082", "/", page, accepts, iframe, "Sec-Fetch-Site: same-origin")
	if got := a.Header.Get("Set-Cookie"); got != "a=1; samesite=Strict; Path=/x" {
		t.Error(got)
	}
}

func TestADeviceWithAKeyGetsTheCookiesAsTheyAre(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.signing("https://anna.panel.test")
	h.app = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Set-Cookie", "a=1; Path=/; SameSite=Lax")
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html></html>")
	}
	key, _ := h.key("", "notes")
	a := h.ask(http.MethodGet, notes, "/", key, page, accepts)
	if got := a.Header.Get("Set-Cookie"); got != "a=1; Path=/; SameSite=Lax; Secure" || a.body != "<html></html>" {
		t.Error(got, a.body)
	}
}
