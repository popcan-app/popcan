package door_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store"
)

// signIns gives each person a session of their own and notes who asked.
type signIns struct {
	mu    sync.Mutex
	asked []serverapps.Visit
	err   error
}

func (s *signIns) Enter(_ context.Context, app string, v serverapps.Visit) (serverapps.Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, v)
	who := v.Person
	if who == "" {
		who = "owner"
	}
	return serverapps.Entry{
		Cookies: []string{"sid=" + app + "-" + who + "; Path=/; HttpOnly; SameSite=Strict", "popcan_door=x", "seen=1; Path=/; Domain=example"},
		Store:   map[string]string{"token": `of "` + who + `" </script>`},
	}, s.err
}

func (s *signIns) last(t *testing.T) serverapps.Visit {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.asked) == 0 {
		t.Fatal("nobody was signed in")
	}
	return s.asked[len(s.asked)-1]
}

// signing is h with sign-ins, at a panel of this address.
func (h *house) signing(panel string) *signIns {
	s := &signIns{}
	h.panel = panel
	h.stored.Frames = func(_ context.Context, app string) bool { return app == "notes" }
	h.door = door.New(door.Options{
		Q: h.store.Q, Names: h.stored, Ports: h.stored, Keys: h.keys, Apps: h.stored, Rights: h.stored, Dialer: h.dialer, Now: h.now, Log: store.NopLogger(), SignIns: s,
		Panel: func(context.Context) string { return panel }, PanelPort: func(context.Context) int { return 8080 }, On: func(context.Context) bool { return true },
	})
	h.at = h.serve(door.Serve)
	return s
}

func (h *house) opens(v door.Visitor, app string) door.Opening {
	h.t.Helper()
	o, err := h.door.Open(h.t.Context(), v, app, false, true)
	h.must(err)
	return o
}

func (h *house) sends(host, ticket string, heads ...string) answer {
	h.t.Helper()
	r, err := http.NewRequestWithContext(h.t.Context(), http.MethodPost, "http://"+h.at+"/.popcan/enter", strings.NewReader(url.Values{"ticket": {ticket}, "to": {"//evil.example"}}.Encode()))
	h.must(err)
	r.Host = host
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, v := range heads {
		name, value, _ := strings.Cut(v, ": ")
		r.Header[name] = append(r.Header[name], value)
	}
	res, err := plain.Do(r)
	h.must(err)
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	h.must(err)
	return answer{res, string(b)}
}

const fromThePanel = "Origin: https://panel.apps.example"

func TestOnlyThePanelSignsSomebodyIn(t *testing.T) {
	t.Parallel()
	h := build(t)
	s := h.signing("https://panel.apps.example")
	who := door.Visitor{Session: h.owner}
	for what, heads := range map[string][]string{
		"a link or a page without an origin": nil, "a hidden origin": {"Origin: null"}, "a stranger's page": {"Origin: https://evil.example"},
		"a neighbour": {"Origin: https://photos.apps.example"}, "the app itself": {"Origin: https://" + notes}, "two origins": {fromThePanel, "Origin: https://evil.example"},
	} {
		if a := h.sends(notes, h.opens(who, "notes").Ticket, heads...); a.StatusCode != http.StatusForbidden || len(a.Cookies()) != 0 {
			t.Errorf("%s: %d %v", what, a.StatusCode, a.Cookies())
		}
	}
	if a := h.ask(http.MethodGet, notes, "/.popcan/enter?ticket="+h.opens(who, "notes").Ticket, page, fromThePanel); a.StatusCode != http.StatusSeeOther || len(a.Cookies()) != 0 {
		t.Error("a link signed somebody in", a.StatusCode, a.Cookies())
	}
	if len(s.asked) != 0 {
		t.Fatal(s.asked)
	}
	o := h.opens(who, "notes")
	if o.Action != "https://"+notes+"/.popcan/enter" || !o.Frame || h.opens(who, "photos").Frame {
		t.Errorf("%+v", o)
	}
	a := h.sends(notes, o.Ticket, fromThePanel)
	if a.StatusCode != http.StatusOK || a.cookie(theDoor).Value == "" || a.cookie("sid").Value != "notes-owner" || !a.cookie("sid").HttpOnly || !a.cookie("seen").Secure || a.cookie("seen").Domain != "" || a.cookie("popcan_door").Value != "" {
		t.Fatal(a.StatusCode, a.Header)
	}
	if strings.Contains(a.body, "evil.example") || strings.Count(a.body, "</script>") != 1 || a.Header.Get("Cache-Control") != "no-store" {
		t.Error(a.body)
	}
	if policy := a.Header.Get("Content-Security-Policy"); !strings.HasSuffix(policy, "frame-ancestors 'self' https://panel.apps.example") {
		t.Error(policy)
	}
	if v := s.last(t); v.Person != "" || v.Address != "https://"+notes || v.Cookie != "" || !v.Once {
		t.Errorf("%+v", v)
	}
	if b := h.sends(notes, o.Ticket, fromThePanel); b.StatusCode != http.StatusForbidden || len(b.Cookies()) != 0 {
		t.Error("a ticket worked twice", b.StatusCode)
	}
	if b := h.sends(notes, h.opens(who, "photos").Ticket, fromThePanel); b.StatusCode != http.StatusForbidden {
		t.Error("a ticket for another app", b.StatusCode)
	}
	_, hash := h.begin(notes, "/")
	code := strings.TrimPrefix(h.code(who, "notes", hash), "/.popcan/in?c=")
	if b := h.sends(notes, code, fromThePanel); b.StatusCode != http.StatusForbidden {
		t.Error("a code of the other way in was taken", b.StatusCode)
	}
	if b := h.ask(http.MethodGet, notes, "/.popcan/in?c="+h.opens(who, "notes").Ticket, page); b.StatusCode != http.StatusForbidden {
		t.Error("a ticket was taken as a code", b.StatusCode)
	}
	unasked, err := h.door.Open(t.Context(), who, "notes", false, false)
	h.must(err)
	if h.sends(notes, unasked.Ticket, fromThePanel); s.last(t).Once {
		t.Error("a yes nobody gave was passed on")
	}
	asked := len(s.asked)
	self, err := h.door.Open(t.Context(), who, "notes", true, false)
	h.must(err)
	if b := h.sends(notes, self.Ticket, fromThePanel); b.StatusCode != http.StatusOK || b.cookie(theDoor).Value == "" || b.cookie("sid").Value != "" || len(s.asked) != asked {
		t.Error("somebody who signs in themselves was signed in", b.StatusCode, b.Header)
	}
	s.err = errors.New("the app refused")
	if b := h.sends(notes, h.opens(who, "notes").Ticket, fromThePanel); b.StatusCode != http.StatusOK || b.cookie(theDoor).Value == "" || b.cookie("sid").Value != "" {
		t.Error("the app does not open without a sign-in", b.StatusCode, b.Header)
	}
}

func TestAMemberIsSignedInAsThemselves(t *testing.T) {
	t.Parallel()
	h := build(t)
	s := h.signing("https://panel.apps.example")
	anna := h.anna()
	if a := h.sends(notes, h.opens(anna, "notes").Ticket, fromThePanel); a.cookie("sid").Value != "notes-anna" || s.last(t).Person != "anna" {
		t.Error(a.Header, s.last(t))
	}
	if _, err := h.door.Open(t.Context(), anna, "photos", false, false); !errors.Is(err, door.ErrClosed) {
		t.Error(err)
	}
	late := h.opens(anna, "notes")
	_, err := h.store.DB.ExecContext(t.Context(), "DELETE FROM people_apps")
	h.must(err)
	if a := h.sends(notes, late.Ticket, fromThePanel); a.StatusCode != http.StatusForbidden || len(a.Cookies()) != 0 {
		t.Error("a right that was taken away meanwhile", a.StatusCode)
	}
}

func TestOneBrowserOfTwoPeople(t *testing.T) {
	t.Parallel()
	h := build(t)
	s := h.signing("https://panel.apps.example")
	owner, anna := door.Visitor{Session: h.owner}, h.anna()
	first := h.sends(notes, h.opens(owner, "notes").Ticket, fromThePanel)
	has := "Cookie: " + theDoor + "=" + first.cookie(theDoor).Value + "; sid=notes-owner"
	if h.sends(notes, h.opens(owner, "notes").Ticket, fromThePanel, has); s.last(t).Cookie != "sid=notes-owner" {
		t.Error("the owner's own session is not looked at", s.last(t).Cookie)
	}
	s.err = serverapps.ErrNoSignIn
	a := h.sends(notes, h.opens(anna, "notes").Ticket, fromThePanel, has)
	if s.last(t).Cookie != "" || !slices.Contains(a.Header.Values("Set-Cookie"), "sid=; Path=/; Max-Age=0; Secure") {
		t.Error("a member goes on with the owner's session", s.last(t).Cookie, a.Header)
	}
	for who, forgets := range map[door.Visitor]bool{owner: false, anna: true} {
		nonce, hash := h.begin(notes, "/")
		b := h.ask(http.MethodGet, notes, h.code(who, "notes", hash), page, has+"; "+nonce)
		if gone := slices.Contains(b.Header.Values("Set-Cookie"), "sid=; Path=/; Max-Age=0; Secure"); b.StatusCode != http.StatusOK || gone != forgets || (b.Header.Get("Clear-Site-Data") != "") != forgets {
			t.Error("the way in from the app's own address", who.Person, b.StatusCode, b.Header)
		}
	}
}

func TestTheSecondPersonGetsNoCookieOfADeeperPath(t *testing.T) {
	t.Parallel()
	h := build(t)
	s := h.signing("https://panel.apps.example")
	h.app = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Set-Cookie", "login=1; path=/i; HttpOnly")
		w.Header().Add("Set-Cookie", "bare=1; Path=x")
		w.Header().Add("Set-Cookie", "top=1; Path=/")
	}
	owner, anna := door.Visitor{Session: h.owner}, h.anna()
	h.ask(http.MethodGet, notes, "/deep/er/page?a=/b/", h.in(owner, "notes"))
	first := h.sends(notes, h.opens(owner, "notes").Ticket, fromThePanel)
	s.err = serverapps.ErrNoSignIn
	has := "Cookie: " + theDoor + "=" + first.cookie(theDoor).Value
	ends := func(a answer) (out []string) {
		for _, line := range a.Header.Values("Set-Cookie") {
			if strings.Contains(line, "Max-Age=0") && !strings.Contains(line, "popcan_") {
				out = append(out, line)
			}
		}
		return out
	}
	want := []string{"bare=; Path=/deep/er; Max-Age=0; Secure", "login=; Path=/i; Max-Age=0; Secure"}
	if got := ends(h.sends(notes, h.opens(anna, "notes").Ticket, fromThePanel, has)); !slices.Equal(got, want) {
		t.Errorf("from the panel: %q", got)
	}
	nonce, hash := h.begin(notes, "/")
	if got := ends(h.ask(http.MethodGet, notes, h.code(anna, "notes", hash), page, has+"; "+nonce)); !slices.Equal(got, want) {
		t.Errorf("from the app's own address: %q", got)
	}
	if got := ends(h.sends(notes, h.opens(owner, "notes").Ticket, fromThePanel, has)); len(got) != 0 {
		t.Errorf("the same person: %q", got)
	}
}

func TestOnlyThePanelMayFrameAnApp(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.signing("https://panel.apps.example")
	h.app = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Add("Content-Security-Policy", "default-src 'self'; frame-ancestors *, img-src *")
		w.Header().Add("Content-Security-Policy", "Frame-Ancestors 'none'")
		w.Header().Add("Set-Cookie", "a=1; SameSite=Strict")
		_, _ = io.WriteString(w, "x")
	}
	who := door.Visitor{Session: h.owner}
	for app, want := range map[string][]string{
		"notes":  {"default-src 'self'", "img-src *", "frame-ancestors 'self' https://panel.apps.example"},
		"photos": {"default-src 'self'; frame-ancestors *, img-src *", "Frame-Ancestors 'none'", "frame-ancestors 'self'"},
	} {
		a := h.ask(http.MethodGet, app+".apps.example", "/", h.in(who, app))
		if got := a.Header.Values("Content-Security-Policy"); !slices.Equal(got, want) || (a.Header.Get("X-Frame-Options") == "") != (app == "notes") {
			t.Errorf("%s: %q", app, got)
		}
		if c := a.Header.Get("Set-Cookie"); c != "a=1; SameSite=Strict; Secure" {
			t.Errorf("%s: %q", app, c)
		}
	}
}

func TestAnotherSiteGetsCookiesForTheFrame(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.signing("https://anna.panel.test")
	h.app = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Set-Cookie", "a=1; samesite=Strict; Path=/x")
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><head></head></html>")
	}
	who := door.Visitor{Session: h.owner}
	a := h.sends(notes, h.opens(who, "notes").Ticket, "Origin: https://anna.panel.test")
	for _, line := range a.Header.Values("Set-Cookie") {
		if !strings.HasSuffix(line, "; Secure; SameSite=None; Partitioned") || strings.Count(line, "SameSite") != 1 {
			t.Error(line)
		}
	}
	mine := "Cookie: " + theDoor + "=" + a.cookie(theDoor).Value
	b := h.ask(http.MethodGet, notes, "/", mine, page, "Sec-Fetch-Site: cross-site", accepts)
	if c := b.Header.Get("Set-Cookie"); b.StatusCode != http.StatusOK || c != "a=1; Path=/x; Secure; SameSite=None; Partitioned" || !strings.Contains(b.body, "data-apart") {
		t.Error(b.StatusCode, c, b.body)
	}
	if b := h.ask(http.MethodGet, notes, "/x.js", mine, "Sec-Fetch-Site: cross-site", "Sec-Fetch-Mode: no-cors"); b.StatusCode != http.StatusForbidden {
		t.Error("a page of another site got a part of the app", b.StatusCode)
	}
	if b := h.ask(http.MethodGet, photos, "/", h.in(who, "photos")); !strings.Contains(b.Header.Get("Set-Cookie"), "Strict") {
		t.Error("an app that opens in no frame has cookies for one", b.Header)
	}
}

func TestTheDoorSpeaksInTheFrameToo(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.signing("https://anna.panel.test")
	for app, want := range map[string]string{"notes": "'self' https://anna.panel.test", "photos": ""} {
		a := h.ask(http.MethodGet, app+".apps.example", "/", page, "Sec-Fetch-Dest: iframe")
		if want == "" {
			if a.StatusCode != http.StatusSeeOther {
				t.Error(app, a.StatusCode)
			}
			continue
		}
		if policy := a.Header.Get("Content-Security-Policy"); a.StatusCode != http.StatusUnauthorized || !strings.HasSuffix(policy, "frame-ancestors "+want) || a.Header.Get("X-Frame-Options") != "" ||
			len(a.Cookies()) != 0 || !strings.Contains(a.body, `href="https://anna.panel.test/open/notes" target="_blank" rel="noopener"`) {
			t.Error(app, a.StatusCode, a.Header, a.body)
		}
	}
}

func TestABrowserThatKeepsNothingInAFrameIsSentToATab(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.signing("https://anna.panel.test")
	a := h.ask(http.MethodGet, notes, "/.popcan/enter?apart", page, "Sec-Fetch-Dest: iframe")
	if a.StatusCode != http.StatusOK || !strings.HasSuffix(a.Header.Get("Content-Security-Policy"), "frame-ancestors 'self' https://anna.panel.test") || !strings.Contains(a.body, `href="https://anna.panel.test/open/notes" target="_blank"`) || len(a.Cookies()) != 0 {
		t.Error(a.StatusCode, a.Header, a.body)
	}
	if b := h.sends(notes, h.opens(door.Visitor{Session: h.owner}, "notes").Ticket, "Origin: https://anna.panel.test"); !strings.Contains(b.body, `to = "/.popcan/enter?apart"`) {
		t.Error(b.body)
	}
}

func TestSites(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		a, b string
		same bool
	}{
		{"https://panel.own.example", "https://notes.apps.own.example", true},
		{"http://192.168.1.20:8080", "http://192.168.1.20:8101", true},
		{"http://localhost:8080", "http://localhost:8101", true},
		{"https://panel.own.example", "http://notes.own.example", false},
		{"https://anna.panel.test", "https://notes.apps.example", false},
		{"https://anna.github.io", "https://ben.github.io", false},
		{"", "", false},
	} {
		if got := door.SameSite(x.a, x.b); got != x.same {
			t.Errorf("%s and %s: %v", x.a, x.b, got)
		}
	}
}

func TestAPortSignsInWithTags(t *testing.T) {
	t.Parallel()
	h := atHome(t)
	s := h.signing("")
	jar, err := cookiejar.New(nil)
	h.must(err)
	b := browser{&http.Client{Jar: jar, Transport: h, CheckRedirect: plain.CheckRedirect}, h}
	send := func(origin string) answer {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, notesAt+"/.popcan/enter", strings.NewReader(url.Values{"ticket": {h.opens(door.Visitor{Session: h.owner}, "notes").Ticket}}.Encode()))
		h.must(err)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", origin)
		res, err := b.Do(r)
		h.must(err)
		defer res.Body.Close()
		text, err := io.ReadAll(res.Body)
		h.must(err)
		return answer{res, string(text)}
	}
	for _, origin := range []string{photosAt, "http://192.168.1.20", "http://evil.example:8080"} {
		if a := send(origin); a.StatusCode != http.StatusForbidden || len(a.Cookies()) != 0 {
			t.Error(origin, a.StatusCode)
		}
	}
	if a := send("http://192.168.1.20:8080"); a.StatusCode != http.StatusOK || !strings.HasSuffix(a.Header.Get("Content-Security-Policy"), "'self' http://192.168.1.20:8080") {
		t.Fatal(a.StatusCode, a.Header, a.body)
	}
	b.ask(http.MethodGet, notesAt+"/x")
	if got := h.last().Header.Get("Cookie"); got != "sid=notes-owner; seen=1" {
		t.Errorf("the app got %q", got)
	}
	send("http://192.168.1.20:8080")
	if got := s.last(t).Cookie; got != "sid=notes-owner; seen=1" {
		t.Errorf("a session that may still live is not looked at: %q", got)
	}
}
