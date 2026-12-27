package door_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	homeHost = "192.168.1.20"
	notesAt  = "http://192.168.1.20:8101"
	photosAt = "http://192.168.1.20:8102"
)

// atHome gives notes and photos ports, and no app a name.
func atHome(t *testing.T) *house {
	t.Helper()
	h := build(t)
	for app, port := range map[string]int64{"notes": 8101, "photos": 8102} {
		n, err := h.store.Q.ServerAppPortSet(t.Context(), db.ServerAppPortSetParams{Port: port, ID: app})
		if h.must(err); n != 1 {
			t.Fatal(app, n)
		}
	}
	h.stored.Zone = func(context.Context) string { return "" }
	h.stored.Home = func(context.Context) door.Home { return door.Home{On: true, Host: homeHost} }
	h.restart()
	return h
}

func (h *house) restart() {
	h.door = door.New(door.Options{
		Q: h.store.Q, Names: h.stored, Ports: h.stored, Apps: h.stored, Rights: h.stored, Dialer: h.dialer, Now: h.now, Log: store.NopLogger(),
		Panel: func(context.Context) string { return "" }, PanelPort: func(context.Context) int { return 8080 }, On: func(context.Context) bool { return !h.off.Load() },
	})
}

// RoundTrip is the network at home, seen from one of its computers.
func (h *house) RoundTrip(r *http.Request) (*http.Response, error) {
	port, _ := strconv.Atoi(r.URL.Port())
	in := r.Clone(r.Context())
	in.RequestURI, in.Host = r.URL.RequestURI(), r.URL.Host
	if r.Host != "" {
		in.Host = r.Host
	}
	if in.Body == nil {
		in.Body = http.NoBody
	}
	if in.RemoteAddr == "" {
		in.RemoteAddr = "192.168.1.7:50000"
	}
	w := httptest.NewRecorder()
	h.door.AtPort(port).ServeHTTP(w, in)
	return w.Result(), nil
}

// browser keeps cookies by the host alone, as all browsers do.
type browser struct {
	*http.Client
	h *house
}

func (h *house) browser() browser {
	h.t.Helper()
	jar, err := cookiejar.New(nil)
	h.must(err)
	return browser{&http.Client{Jar: jar, Transport: h, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, h}
}

func (b browser) ask(method, address string, heads ...string) answer {
	b.h.t.Helper()
	r, err := http.NewRequestWithContext(b.h.t.Context(), method, address, http.NoBody)
	b.h.must(err)
	for _, v := range heads {
		name, value, _ := strings.Cut(v, ": ")
		r.Header[name] = append(r.Header[name], value)
	}
	res, err := b.Do(r)
	b.h.must(err)
	defer res.Body.Close()
	text, err := io.ReadAll(res.Body)
	b.h.must(err)
	return answer{res, string(text)}
}

const accepts = "Accept: text/html,application/xhtml+xml,*/*;q=0.8"

func (b browser) begin(app, address string) (hash string) {
	b.h.t.Helper()
	a := b.ask(http.MethodGet, address+"/deep", accepts)
	hash, ok := strings.CutPrefix(a.Header.Get("Location"), "http://"+homeHost+":8080/open/"+app+"?n=")
	if a.StatusCode != http.StatusSeeOther || !ok {
		b.h.t.Fatal(a.StatusCode, a.Header, a.body)
	}
	return hash
}

func (b browser) end(app, address, hash string) {
	b.h.t.Helper()
	to, err := b.h.door.Enter(b.h.t.Context(), door.Visitor{Session: b.h.owner}, app, hash)
	b.h.must(err)
	if !strings.HasPrefix(to, address+"/.popcan/in?c=") {
		b.h.t.Fatal(to)
	}
	if a := b.ask(http.MethodGet, to); a.StatusCode != http.StatusSeeOther || a.Header.Get("Location") != address+"/deep" {
		b.h.t.Fatal(app, a.StatusCode, a.Header, a.body)
	}
}

// plant is what a script of a neighbour can do to the cookies of the host.
func (b browser) plant(name, value, path string) {
	b.h.t.Helper()
	u, err := url.Parse(photosAt + path)
	b.h.must(err)
	b.Jar.SetCookies(u, []*http.Cookie{{Name: name, Value: value, Path: path}})
}

// found is the name in the jar of the cookie an app calls name.
func (b browser) found(address, value string) string {
	b.h.t.Helper()
	u, err := url.Parse(address)
	b.h.must(err)
	for _, c := range b.Jar.Cookies(u) {
		if c.Value == value {
			return c.Name
		}
	}
	b.h.t.Fatal("no cookie holds ", value)
	return ""
}

func (h *house) heard() string { return h.last().Header.Get("Cookie") }

// signsIn answers /in with a session and a token for scripts, both under names every app here uses.
func signsIn(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/in" {
		app, _, _ := strings.Cut(r.URL.RawQuery, "&")
		w.Header().Add("Set-Cookie", "session="+app+"; Path=/; HttpOnly; Secure; SameSite=None; Partitioned; Domain=192.168.1.20")
		w.Header().Add("Set-Cookie", "csrf=c-"+app+"; Path=/; SameSite=Lax")
	}
}

func bothIn(t *testing.T) (*house, browser) {
	t.Helper()
	h := atHome(t)
	h.app = signsIn
	b := h.browser()
	n, p := b.begin("notes", notesAt), b.begin("photos", photosAt)
	b.end("notes", notesAt, n)
	b.end("photos", photosAt, p)
	b.ask(http.MethodGet, notesAt+"/in?notes")
	b.ask(http.MethodGet, photosAt+"/in?photos")
	return h, b
}

func TestAppsOfOneHostKeepTheirCookiesApart(t *testing.T) {
	t.Parallel()
	h, b := bothIn(t)
	see := func(when string) {
		t.Helper()
		for app, at := range map[string]string{"notes": notesAt, "photos": photosAt} {
			if a := b.ask(http.MethodPost, at+"/x", "Origin: "+at); a.StatusCode != http.StatusOK || h.heard() != "session="+app+"; csrf=c-"+app {
				t.Errorf("%s: %s: %d %q", when, app, a.StatusCode, h.heard())
			}
		}
	}
	see("both opened at once")
	h.restart()
	see("after a restart")
	anna := h.anna()
	b2 := h.browser()
	hash := b2.begin("notes", notesAt)
	to, err := h.door.Enter(t.Context(), anna, "notes", hash)
	h.must(err)
	b2.ask(http.MethodGet, to)
	b2.ask(http.MethodGet, notesAt+"/in?notes")
	if b.found(notesAt, "notes") == b2.found(notesAt, "notes") {
		t.Error("two people have one tag")
	}
}

func TestACookieOfANeighbourIsDropped(t *testing.T) {
	t.Parallel()
	h, b := bothIn(t)
	hidden, seen := b.found(notesAt, "notes"), b.found(notesAt, "c-notes")
	seen = strings.TrimSuffix(seen, "csrf")
	if !strings.HasPrefix(hidden, "pa-") || strings.HasPrefix(hidden, seen) {
		t.Fatal(hidden, seen)
	}
	b.plant("session", "evil", "/")
	b.plant(seen+"session", "evil", "/api")
	b.plant("pa-madeup.session", "evil", "/api")
	b.ask(http.MethodGet, notesAt+"/api")
	if got := h.heard(); got != "session=notes; csrf=c-notes" {
		t.Error("beside the app's own: ", got)
	}
	b.plant(seen+"csrf", "evil", "/api")
	b.ask(http.MethodGet, notesAt+"/api")
	if got := h.heard(); got != "session=notes; csrf=c-notes" {
		t.Error("one for scripts, twice: ", got)
	}

	for _, name := range []string{"Session", "s%65ssion", "%20session", "+session", "session%00%zz"} {
		b.plant(seen+name, "evil", "/api")
	}
	b.ask(http.MethodGet, notesAt+"/api")
	if got := h.heard(); got != "session=notes; csrf=c-notes" {
		t.Error("in another spelling: ", got)
	}

	alone := h.browser()
	alone.end("notes", notesAt, alone.begin("notes", notesAt))
	alone.plant(seen+"session", "evil", "/")
	alone.ask(http.MethodGet, notesAt+"/")
	if got := h.heard(); got != "" {
		t.Error("a session that stands alone: ", got)
	}
	for range 3 {
		alone.plant("popcan_door_notes", "evil", "/api")
		alone.plant("popcan_door", "evil", "/")
	}
	if a := alone.ask(http.MethodGet, notesAt+"/api"); a.StatusCode != http.StatusOK {
		t.Error("a neighbour's cookie signs people out of the door", a.StatusCode)
	}

	third := h.browser()
	hash := third.begin("notes", notesAt)
	third.plant("popcan_nonce_notes", "evil", "/.popcan")
	third.end("notes", notesAt, hash)
}

func TestTakingACookieBackFindsIt(t *testing.T) {
	t.Parallel()
	h, b := bothIn(t)
	h.app = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Set-Cookie", "session=; Path=/; Max-Age=0")
	}
	b.ask(http.MethodGet, notesAt+"/out")
	b.ask(http.MethodGet, notesAt+"/")
	if got := h.heard(); got != "csrf=c-notes" {
		t.Error(got)
	}
}

func TestWhoGetsToAPort(t *testing.T) {
	t.Parallel()
	h, b := bothIn(t)
	ask := func(from, host string, heads ...string) answer {
		r := httptest.NewRequest(http.MethodGet, notesAt+"/x", nil)
		r.RemoteAddr, r.Host = from, host
		r.Header.Set("Accept", "text/html")
		u, _ := url.Parse(notesAt)
		for _, c := range b.Jar.Cookies(u) {
			r.AddCookie(c)
		}
		for _, v := range heads {
			name, value, _ := strings.Cut(v, ": ")
			r.Header.Set(name, value)
		}
		w := httptest.NewRecorder()
		h.door.AtPort(8101).ServeHTTP(w, r)
		return answer{w.Result(), w.Body.String()}
	}
	const near = "192.168.1.7:5000"
	for name, c := range map[string]struct {
		from, host string
		heads      []string
		want       int
	}{
		"from home":                         {near, homeHost + ":8101", nil, 200},
		"by a local name":                   {near, "popcan.local:8101", nil, 200},
		"over a VPN":                        {"100.90.1.2:5000", homeHost + ":8101", nil, 200},
		"in the home network by IPv6":       {"[fd00::7]:5000", "[fd00::20]:8101", nil, 200},
		"from the internet":                 {"198.51.100.7:5000", homeHost + ":8101", nil, 403},
		"from the internet by IPv6":         {"[2001:db8::7]:5000", "[fd00::20]:8101", nil, 403},
		"to a public address":               {near, "198.51.100.20:8101", nil, 403},
		"with a head anybody can send":      {"198.51.100.7:5000", homeHost + ":8101", []string{"X-Forwarded-For: 192.168.1.7"}, 403},
		"through a proxy at home":           {near, homeHost + ":8101", []string{"X-Forwarded-For: 192.168.1.7"}, 403},
		"through a proxy that names itself": {near, homeHost + ":8101", []string{"Via: 1.1 proxy"}, 403},
		"through one that writes otherwise": {near, homeHost + ":8101", []string{"X_forwarded_for: 192.168.1.7"}, 403},
		"a foreign name that leads here":    {near, "evil.example:8101", nil, 421},
		"a name with something in it":       {near, "a'b:8101", nil, 421},
		"another port":                      {near, homeHost + ":8102", nil, 421},
		"no port":                           {near, homeHost, nil, 421},
	} {
		before := h.reached()
		a := ask(c.from, c.host, c.heads...)
		if passed := h.reached() > before; passed && c.want != 200 || !strings.HasPrefix(c.host, homeHost) && c.want == 200 && a.StatusCode != http.StatusOK || a.StatusCode != c.want {
			t.Errorf("%s: %d %s", name, a.StatusCode, a.body)
		}
	}
	for _, c := range []struct {
		method, origin string
		heads          []string
		want           int
	}{
		{http.MethodPost, notesAt, nil, 200},
		{http.MethodPost, photosAt, nil, 403},
		{http.MethodPost, "http://" + homeHost + ":8080", nil, 403},
		{http.MethodPost, "null", nil, 403},
		{http.MethodGet, photosAt, []string{"Connection: Upgrade", "Upgrade: websocket"}, 403},
	} {
		if a := b.ask(c.method, notesAt+"/x", append(c.heads, "Origin: "+c.origin)...); a.StatusCode != c.want {
			t.Errorf("%s of a page at %s: %d", c.method, c.origin, a.StatusCode)
		}
	}
	if a := b.ask(http.MethodGet, "http://"+homeHost+":8109/"); a.StatusCode != http.StatusMisdirectedRequest {
		t.Error("a port of no app", a.StatusCode)
	}
	h.off.Store(true)
	if a := b.ask(http.MethodGet, notesAt+"/"); a.StatusCode != http.StatusMisdirectedRequest {
		t.Error("open while it is off", a.StatusCode)
	}
}

func TestANameTakesThePlaceOfAPort(t *testing.T) {
	t.Parallel()
	h, b := bothIn(t)
	if at, ok := h.stored.Address(t.Context(), "notes"); !ok || at != notesAt || h.stored.Opens(t.Context(), "notes", spec.Web{Name: "n"}) != notesAt {
		t.Error(at, ok)
	}
	for _, home := range []door.Home{{On: true, Public: true}, {}} {
		h.stored.Home = func(context.Context) door.Home { return home }
		if a := b.ask(http.MethodGet, notesAt+"/"); a.StatusCode != http.StatusForbidden {
			t.Errorf("open where apps have no ports: %+v %d", home, a.StatusCode)
		}
	}
	if at, ok := h.stored.Address(t.Context(), "notes"); ok {
		t.Error(at)
	}
	h.stored.Zone = func(context.Context) string { return zone }
	if a := b.ask(http.MethodGet, notesAt+"/"); a.StatusCode != http.StatusMisdirectedRequest || !strings.Contains(a.body, `href="https://notes.apps.example/"`) {
		t.Error(a.StatusCode, a.body)
	}
	for app, want := range map[string]string{"notes": "https://pictures.apps.example", "fresh": "https://pictures.apps.example"} {
		if at := h.stored.Opens(t.Context(), app, spec.Web{Name: "pictures"}); at != want {
			t.Error(app, at)
		}
	}
	if at := h.stored.Opens(t.Context(), "fresh", spec.Web{Name: "photos"}); at != "https://fresh.apps.example" {
		t.Error("an app gets the name of another one", at)
	}
}

func TestWhatAnAppHearsAtItsPort(t *testing.T) {
	t.Parallel()
	h, b := bothIn(t)
	b.ask(http.MethodGet, notesAt+"/", accepts, "Accept-Encoding: br, gzip")
	if r := h.last(); r.Host != homeHost+":8101" || r.Header.Get("X-Forwarded-Host") != homeHost+":8101" || r.Header.Get("X-Forwarded-Proto") != "http" || r.Header.Get("X-Forwarded-Port") != "8101" || r.Header.Get("X-Forwarded-For") != "192.168.1.7" || r.Header.Get("Accept-Encoding") != "gzip" {
		t.Error(r.Host, r.Header)
	}
	b.ask(http.MethodGet, notesAt+"/a.js", "Accept: */*", "Accept-Encoding: br, gzip")
	if got := h.last().Header.Get("Accept-Encoding"); got != "br, gzip" {
		t.Error(got)
	}
	_, err := h.store.Q.ServerAppInnerHostSet(t.Context(), db.ServerAppInnerHostSetParams{InnerHost: "localhost:80", ID: "notes"})
	h.must(err)
	if b.ask(http.MethodGet, notesAt+"/"); h.last().Host != "localhost:80" {
		t.Error(h.last().Host)
	}
	web := webOf()
	web.Unforwarded = true
	h.addApp("feeds", web)
	_, err = h.store.Q.ServerAppPortSet(t.Context(), db.ServerAppPortSetParams{Port: 8103, ID: "feeds"})
	h.must(err)
	feeds := "http://" + homeHost + ":8103"
	b.end("feeds", feeds, b.begin("feeds", feeds))
	if a := b.ask(http.MethodGet, feeds+"/", "X-Auth-User: a"); a.StatusCode != http.StatusOK {
		t.Error(a.StatusCode)
	}
	for name := range h.last().Header {
		if strings.HasPrefix(name, "X-") {
			t.Error("an app that wants none is told of a proxy: ", name)
		}
	}
}

func TestTheScriptOfAPage(t *testing.T) {
	t.Parallel()
	const tag = `<script src="/.popcan/c.js" data-tag="T"></script>`
	for in, want := range map[string]string{
		"<!doctype html><html lang=en><head><title>a</title>": "<!doctype html><html lang=en><head>" + tag + "<title>a</title>",
		"<!-- a <head> --><!DOCTYPE html>\n<HEAD x='>'>b":     "<!-- a <head> --><!DOCTYPE html>\n<HEAD x='>'>" + tag + "b",
		"<!doctype html>\n<title>a</title>":                   "<!doctype html>\n" + tag + "<title>a</title>",
		"<html><body><head>":                                  "<html>" + tag + "<body><head>",
		"<header>a</header>":                                  tag + "<header>a</header>",
		"<!doctype html>words":                                "<!doctype html>" + tag + "words",
		"\ufeff<head>":                                        "\ufeff<head>" + tag,
		`{"a":"<head>"}`:                                      `{"a":"<head>"}`,
		"OK":                                                  "OK",
		"":                                                    "",
	} {
		if got := door.Insert(strings.NewReader(in), tag); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	for policy, want := range map[string]string{
		"script-src 'self'; style-src 'nonce-aa'": "", "default-src 'self' 'nonce-a+/='": "a+/=", "script-src 'nonce-b' 'strict-dynamic'; default-src 'nonce-c'": "b",
		"script-src-elem 'nonce-e'; script-src 'nonce-b'": "e", "": "", `script-src 'nonce-"><b>'`: "",
	} {
		if got := door.ScriptNonce([]string{policy}); got != want {
			t.Errorf("%s: %s", policy, got)
		}
	}
}

func FuzzAPageStaysAsItIs(f *testing.F) {
	for _, s := range []string{"<!doctype html><head>", "<!--", "a<b", "<html><head/>\x00", "<head", "<script>"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, page string) {
		const tag = "\x01tag\x01"
		if got := door.Insert(strings.NewReader(page), tag); strings.Replace(got, tag, "", 1) != page {
			t.Errorf("%q: %q", page, got)
		}
	})
}

func TestAPageAtAPort(t *testing.T) {
	t.Parallel()
	h, b := bothIn(t)
	const page = "<!doctype html><head><title>a</title>"
	packed := false
	h.app = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "max-age=600")
		w.Header().Set("Etag", `"1"`)
		w.Header().Set("Referrer-Policy", "origin, no-referrer")
		w.Header().Set("Content-Security-Policy", "script-src 'nonce-abc'")
		if packed {
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			_, _ = io.WriteString(z, page)
			_ = z.Close()
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(page)))
		_, _ = io.WriteString(w, page)
	}
	for _, packed = range []bool{false, true} {
		a := b.ask(http.MethodGet, notesAt+"/", accepts, "Accept-Encoding: gzip")
		tag := strings.TrimSuffix(b.found(notesAt, "c-notes"), "csrf")
		if want := strings.Replace(page, "<head>", `<head><script src="/.popcan/c.js" data-tag="`+tag+`" nonce="abc"></script>`, 1); a.body != want {
			t.Errorf("%q", a.body)
		}
		if a.Header.Get("Etag") != "" || a.Header.Get("Content-Length") != "" || a.Header.Get("Cache-Control") != "private, no-cache" || a.Header.Get("Referrer-Policy") != "same-origin" {
			t.Error(a.Header)
		}
	}
	packed = false
	if a := b.ask(http.MethodGet, notesAt+"/part", "Accept: */*"); a.body != page {
		t.Errorf("a script gets another text: %q", a.body)
	}
	if a := h.browser().ask(http.MethodGet, notesAt+"/.popcan/c.js"); a.StatusCode != http.StatusOK || strings.Contains(a.body, "pa-") {
		t.Error(a.StatusCode, a.body)
	}
}

func TestAPageThatComesInPiecesStaysOne(t *testing.T) {
	t.Parallel()
	for _, packed := range []bool{false, true} {
		from, to := io.Pipe()
		out := door.Scripted(from, packed, "<tag>")
		var w io.Writer = to
		flush := func() {}
		if packed {
			z := gzip.NewWriter(to)
			w, flush = z, func() { _ = z.Flush() }
		}
		go func() { _, _ = io.WriteString(w, "<head>one"); flush() }()
		var got bytes.Buffer
		for b := make([]byte, 64); !strings.HasSuffix(got.String(), "one"); {
			n, err := out.Read(b)
			if err != nil {
				t.Fatal(err)
			}
			got.Write(b[:n])
		}
		if got.String() != "<head><tag>one" {
			t.Error(got.String())
		}
		_ = to.Close()
	}
}

// inPage runs the script of the pages and then code, which looks at set and metas.
func inPage(t *testing.T, code string) string {
	t.Helper()
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Fatal("bun is missing: ", err)
	}
	h := atHome(t)
	code = `const set = [], metas = [];
let changed
globalThis.window = globalThis
globalThis.MutationObserver = class { constructor(f) { changed = f } observe() {} }
globalThis.Document = class { get cookie() { return "pa-T.a=1; b=2; pa-U.c=3; pa-T.d=4=5" } set cookie(v) { set.push(v) } }
globalThis.document = Object.assign(new Document(), { currentScript: { dataset: { tag: "pa-T." }, remove() {} }, getElementsByTagName: () => metas });
` + h.browser().ask(http.MethodGet, notesAt+"/.popcan/c.js").body + code
	out, err := exec.CommandContext(t.Context(), bun, "-e", code).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestAPageThatForbidsItsReferrerCanStillSendItsForms(t *testing.T) {
	t.Parallel()
	got := inPage(t, `
for (const [name, content] of [["referrer", "never"], ["Referrer", " No-Referrer "], ["referrer", "origin"], ["robots", "never"]]) metas.push({ name, content })
changed()
console.log(metas.map((m) => m.content).join())`)
	if want := "same-origin,same-origin,origin,never"; got != want {
		t.Fatalf("%q, want %q", got, want)
	}
}

func TestTheScriptKeepsToItsOwnCookies(t *testing.T) {
	t.Parallel()
	got := inPage(t, `
document.cookie = " a=1; Path=/x; Secure; domain=.x; SameSite=None;partitioned; max-age=5"
document.cookie = "securely=domain; samesite=lax"
console.log(JSON.stringify([document.cookie, set]))`)
	if want := `["a=1; d=4=5",["pa-T.a=1; Path=/x; max-age=5","pa-T.securely=domain; samesite=lax"]]`; got != want {
		t.Fatal(got)
	}
}
