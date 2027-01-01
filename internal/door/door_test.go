package door_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/devicekeys"
	"github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/door/doortest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	zone     = "https://apps.example"
	notes    = "notes.apps.example"
	photos   = "photos.apps.example"
	theDoor  = "__Host-popcan_door"
	theNonce = "__Host-popcan_nonce"
)

type house struct {
	t      *testing.T
	store  *store.Store
	door   *door.Door
	at     string
	dialer doortest.Dialer
	stored *door.Stored
	panel  string
	off    atomic.Bool
	later  atomic.Int64
	owner  string
	mu     sync.Mutex
	got    []*http.Request
	app    http.HandlerFunc
	keys   *devicekeys.Keys
}

func (h *house) now() time.Time { return time.Now().Add(time.Duration(h.later.Load())) }

func (h *house) addApp(id string, web *spec.Web) {
	h.t.Helper()
	h.addPlan(spec.Plan{App: id, Title: strings.ToUpper(id[:1]) + id[1:], Web: web})
}

func (h *house) addPlan(p spec.Plan) {
	h.t.Helper()
	ctx, q, id := h.t.Context(), h.store.Q, p.App
	b, err := spec.Encode(p)
	if err != nil {
		h.t.Fatal(err)
	}
	h.must(q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: id, Title: id, Placement: 1, State: "draft", Now: 10}))
	h.must(q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: id, Hash: "h1", Plan: string(b), CreatedAt: 11}))
	_, err = q.ServerAppPlanApprove(ctx, db.ServerAppPlanApproveParams{ApprovedAt: 12, ApprovedBy: "owner", App: id, Hash: "h1"})
	h.must(err)
	_, err = q.ServerAppPlanSwitch(ctx, db.ServerAppPlanSwitchParams{ID: id, Plan: "h1", Title: id})
	h.must(err)
	h.state(id, "running")
}

func (h *house) state(id, state string) {
	h.t.Helper()
	_, err := h.store.Q.ServerAppStateSet(h.t.Context(), db.ServerAppStateSetParams{ID: id, State: state, Now: 20})
	h.must(err)
}

func (h *house) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

func webOf() *spec.Web {
	return &spec.Web{Service: "Web_1", Port: 80, Path: "/", SignIn: spec.SignInPopcan, Open: []string{"/api/"}}
}

// build has two apps, notes and photos, whose requests all end in h.app.
func build(t *testing.T) *house {
	t.Helper()
	e := apitest.New(t)
	h := &house{t: t, panel: "https://panel.example", store: e.Store, owner: auth.HashToken(e.Owner())}
	h.app = func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "the app") }
	behind := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.got = append(h.got, r.Clone(context.WithoutCancel(r.Context())))
		app := h.app
		h.mu.Unlock()
		app(w, r)
	}))
	t.Cleanup(behind.Close)
	at := strings.TrimPrefix(behind.URL, "http://")
	h.dialer = doortest.Dialer{"deaf/Web_1:80": "127.0.0.1:1"}
	for _, app := range []string{"notes", "photos", "feeds", "mail", "cellar"} {
		h.dialer[app+"/Web_1:80"] = at
	}
	h.addApp("notes", webOf())
	h.addApp("photos", webOf())
	h.stored = &door.Stored{Q: h.store.Q, Zone: func(context.Context) string { return zone }, Now: h.now}
	h.keys = devicekeys.New(devicekeys.Deps{Store: h.store, Apps: anyApp{}, Now: h.now, Ended: func(context.Context) { h.door.Recheck() }})
	h.door = door.New(door.Options{
		Q: h.store.Q, Names: h.stored, Keys: h.keys, Apps: h.stored, Rights: h.stored, Dialer: h.dialer, Now: h.now, Log: store.NopLogger(),
		Panel: func(context.Context) string { return "https://panel.example" }, On: func(context.Context) bool { return !h.off.Load() },
	})
	h.at = h.serve(door.Serve)
	return h
}

func (h *house) serve(serve func(context.Context, net.Listener, http.Handler) error) string {
	h.t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(h.t.Context(), "tcp", "127.0.0.1:0")
	h.must(err)
	ctx, stop := context.WithCancel(context.WithoutCancel(h.t.Context()))
	done, to := make(chan struct{}), h.door
	go func() {
		defer close(done)
		_ = serve(ctx, ln, api.Forwarded(func(context.Context, netip.Addr) bool { return true }, func(context.Context) string { return "" }, to))
	}()
	h.t.Cleanup(func() { stop(); <-done })
	return ln.Addr().String()
}

func (h *house) last() *http.Request {
	h.t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.got) == 0 {
		h.t.Fatal("nothing reached the app")
	}
	return h.got[len(h.got)-1]
}

func (h *house) reached() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.got)
}

type answer struct {
	*http.Response
	body string
}

func (a answer) cookie(name string) *http.Cookie {
	for _, c := range a.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return &http.Cookie{}
}

// given is what the page at the end of a way in tells the browser.
func (a answer) given(t *testing.T) (to, who string, store map[string]string) {
	t.Helper()
	_, rest, ok := strings.Cut(a.body, `data-give="`)
	text, _, whole := strings.Cut(rest, `"`)
	var give struct {
		To, Who string
		Store   map[string]string
	}
	if err := json.Unmarshal([]byte(html.UnescapeString(text)), &give); !ok || !whole || err != nil {
		t.Fatal(a.StatusCode, a.body, err)
	}
	return give.To, give.Who, give.Store
}

func (a answer) leads(t *testing.T) string {
	t.Helper()
	to, _, _ := a.given(t)
	return to
}

var plain = &http.Client{Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// ask sends heads as "Name: value", "Cookie" among them.
func (h *house) ask(method, host, path string, heads ...string) answer {
	h.t.Helper()
	r, err := http.NewRequestWithContext(h.t.Context(), method, "http://"+h.at+path, http.NoBody)
	h.must(err)
	r.Host = host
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

const page = "Sec-Fetch-Mode: navigate"

// begin is a browser at an app for the first time: the cookie with the nonce, and its hash.
func (h *house) begin(host, path string) (nonce, hash string) {
	h.t.Helper()
	a := h.ask(http.MethodGet, host, path, page)
	to, err := url.Parse(a.Header.Get("Location"))
	if err != nil || a.StatusCode != http.StatusSeeOther || !strings.HasPrefix(to.String(), h.panel+"/open/") {
		h.t.Fatal(a.StatusCode, a.Header, a.body)
	}
	c := a.cookie(theNonce)
	if !c.HttpOnly || !c.Secure || c.Domain != "" {
		h.t.Fatal(c)
	}
	raw, _, _ := strings.Cut(c.Value, ".")
	if hash = to.Query().Get("n"); hash != door.NonceHash(raw) || strings.Contains(to.String(), raw) {
		h.t.Fatal("the nonce is not kept in this browser: ", to)
	}
	return theNonce + "=" + c.Value, hash
}

func (h *house) code(v door.Visitor, app, hash string) string {
	h.t.Helper()
	to, err := h.door.Enter(h.t.Context(), v, app, hash)
	h.must(err)
	path, ok := strings.CutPrefix(to, "https://"+app+".apps.example")
	if !ok {
		h.t.Fatal(to)
	}
	return path
}

// in is the cookie of a browser that was let in.
func (h *house) in(v door.Visitor, app string) string {
	h.t.Helper()
	nonce, hash := h.begin(app+".apps.example", "/")
	a := h.ask(http.MethodGet, app+".apps.example", h.code(v, app, hash), "Cookie: "+nonce)
	c := a.cookie(theDoor)
	if a.StatusCode != http.StatusOK || c.Value == "" {
		h.t.Fatal(a.StatusCode, a.body)
	}
	return "Cookie: " + theDoor + "=" + c.Value
}

func (h *house) anna() door.Visitor {
	h.t.Helper()
	ctx, now := h.t.Context(), time.Now().Unix()
	h.must(h.store.Q.PersonCreate(ctx, db.PersonCreateParams{ID: "anna", Name: "Anna", WebauthnID: []byte("w"), CreatedAt: now}))
	h.must(h.store.Q.PersonSessionCreate(ctx, db.PersonSessionCreateParams{TokenHash: "sa", Person: "anna", Now: now, ExpiresAt: now + 1e7}))
	h.must(h.store.Q.PersonAppPut(ctx, db.PersonAppPutParams{Person: "anna", App: "notes"}))
	return door.Visitor{Session: "sa", Person: "anna"}
}

func TestTheWayIn(t *testing.T) {
	t.Parallel()
	h := build(t)
	who := door.Visitor{Session: h.owner}
	nonce, hash := h.begin(notes, "//evil.example/a?b=%20c")
	if again, same := h.begin(notes, "/second"); again == nonce || same == hash {
		t.Error("two browsers have one nonce")
	}
	a := h.ask(http.MethodGet, notes, h.code(who, "notes", hash), "Cookie: "+nonce)
	c := a.cookie(theDoor)
	if a.StatusCode != http.StatusOK || a.leads(t) != "https://"+notes+"//evil.example/a?b=%20c" || a.Header.Get("Cache-Control") != "no-store" {
		t.Fatal(a.StatusCode, a.Header)
	}
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 30*24*3600 || c.Path != "/" || c.Domain != "" || a.cookie(theNonce).MaxAge >= 0 {
		t.Fatal(a.Header)
	}
	if b := h.ask(http.MethodGet, notes, "/x", "Cookie: "+theDoor+"="+c.Value); b.StatusCode != http.StatusOK || b.body != "the app" {
		t.Fatal(b.StatusCode, b.body)
	}
	tab := h.ask(http.MethodGet, notes, "/tab", page, "Cookie: "+nonce)
	if !strings.HasSuffix(tab.Header.Get("Location"), "?n="+hash) {
		t.Error("a second tab took the nonce of the first away", tab.Header)
	}
	if b := h.ask(http.MethodGet, notes, "/x.js"); b.StatusCode != http.StatusUnauthorized || b.Header.Get("Location") != "" {
		t.Error("a part of a page was sent to the panel", b.StatusCode)
	}
	if b := h.ask(http.MethodPost, notes, "/", page); b.StatusCode != http.StatusUnauthorized {
		t.Error(b.StatusCode)
	}
	for _, path := range []string{"/.popcan", "/.popcan/out", "/%2epopcan/in/x"} {
		if b := h.ask(http.MethodGet, notes, path, "Cookie: "+theDoor+"="+c.Value); b.StatusCode != http.StatusNotFound {
			t.Error(path, b.StatusCode)
		}
	}
	if h.reached() != 1 {
		t.Error(h.reached())
	}
	h.later.Store(int64(door.SessionLife))
	if b := h.ask(http.MethodGet, notes, "/x", page, "Cookie: "+theDoor+"="+c.Value); b.StatusCode != http.StatusSeeOther {
		t.Error("let in after 30 days", b.StatusCode)
	}
}

func TestACodeWorksOnceHereAndOnlyForThisBrowser(t *testing.T) {
	t.Parallel()
	h := build(t)
	who := door.Visitor{Session: h.owner}
	nonce, hash := h.begin(notes, "/")
	refused := func(what, host, path string, heads ...string) {
		t.Helper()
		if a := h.ask(http.MethodGet, host, path, heads...); a.StatusCode != http.StatusForbidden || a.cookie(theDoor).Value != "" {
			t.Errorf("%s: %d", what, a.StatusCode)
		}
	}
	mine := "Cookie: " + nonce
	stolen := h.code(who, "notes", hash)
	other, _ := h.begin(notes, "/")
	refused("in another browser", notes, stolen, "Cookie: "+other)
	refused("after somebody else tried it", notes, stolen, mine)
	refused("without a nonce", notes, h.code(who, "notes", hash))
	refused("for another app", photos, h.code(who, "notes", hash), mine)
	refused("made up", notes, "/.popcan/in?c=abc", mine)
	old := h.code(who, "notes", hash)
	h.later.Store(int64(31 * time.Second))
	refused("after 30 seconds", notes, old, mine)
	h.later.Store(0)
	once := h.code(who, "notes", hash)
	if a := h.ask(http.MethodHead, notes, once, mine); a.StatusCode != http.StatusMethodNotAllowed {
		t.Error(a.StatusCode)
	}
	if a := h.ask(http.MethodGet, notes, once, mine); a.StatusCode != http.StatusOK {
		t.Error("a good code was refused", a.StatusCode)
	}
	refused("used", notes, once, mine)
	first := h.code(who, "notes", hash)
	for range 8 {
		h.code(who, "notes", hash)
	}
	refused("pushed out by newer ones", notes, first, mine)

	late := h.code(who, "notes", hash)
	_, err := h.store.DB.ExecContext(t.Context(), "DELETE FROM sessions")
	h.must(err)
	if a := h.ask(http.MethodGet, notes, late, mine, page); a.cookie(theDoor).Value != "" || a.StatusCode != http.StatusSeeOther || !strings.HasPrefix(a.Header.Get("Location"), "https://panel.example/") {
		t.Error("a session that ended meanwhile let somebody in", a.StatusCode)
	}
}

func TestRightsAreAskedOnEveryRequest(t *testing.T) {
	t.Parallel()
	h := build(t)
	anna := h.anna()
	if _, err := h.door.Enter(t.Context(), anna, "photos", strings.Repeat("n", 43)); !errors.Is(err, door.ErrClosed) {
		t.Error(err)
	}
	for v, want := range map[door.Visitor]error{{Session: h.owner}: door.ErrNoApp, {Session: "x"}: door.ErrNoApp, anna: door.ErrClosed} {
		if _, err := h.door.Enter(t.Context(), v, "gone", strings.Repeat("n", 43)); !errors.Is(err, want) {
			t.Error(v, err)
		}
	}
	cookie := h.in(anna, "notes")
	if a := h.ask(http.MethodGet, notes, "/", cookie); a.StatusCode != http.StatusOK {
		t.Fatal(a.StatusCode)
	}
	if a := h.ask(http.MethodGet, photos, "/", cookie, page); a.StatusCode != http.StatusSeeOther {
		t.Error("the cookie of a neighbour app opened this one", a.StatusCode)
	}
	h.must(h.store.Q.PersonAppsClear(t.Context(), "anna"))
	if a := h.ask(http.MethodGet, notes, "/", cookie, page); a.StatusCode != http.StatusForbidden || !strings.Contains(a.body, "This app is not open to you") || !strings.Contains(a.body, "Notes") {
		t.Error(a.StatusCode, a.body)
	}
	h.must(h.store.Q.PersonAppPut(t.Context(), db.PersonAppPutParams{Person: "anna", App: "notes"}))
	_, err := h.store.Q.PersonSessionDelete(t.Context(), "sa")
	h.must(err)
	if a := h.ask(http.MethodGet, notes, "/", cookie, page); a.StatusCode != http.StatusSeeOther {
		t.Error("the door stayed open after the session ended", a.StatusCode)
	}
	if h.reached() != 1 {
		t.Error(h.reached())
	}
}

func TestNamesNobodyOwns(t *testing.T) {
	t.Parallel()
	h := build(t)
	cookie := h.in(door.Visitor{Session: h.owner}, "notes")
	for _, host := range []string{"apps.example", "gone.apps.example", "a.notes.apps.example", "notes.apps.example.evil.example", "127.0.0.1", "notes", "panel.example"} {
		if a := h.ask(http.MethodGet, host, "/", cookie, page); a.StatusCode != http.StatusMisdirectedRequest || strings.Contains(a.body, "the app") {
			t.Error(host, a.StatusCode)
		}
	}
	if a := h.ask(http.MethodGet, "NOTES.apps.example.:8082", "/", cookie); a.StatusCode != http.StatusOK || h.last().Host != notes {
		t.Error(a.StatusCode, h.last().Host)
	}
	h.off.Store(true)
	if a := h.ask(http.MethodGet, notes, "/", cookie); a.StatusCode != http.StatusMisdirectedRequest {
		t.Error("it answers while it is off", a.StatusCode)
	}
}

func TestWhoGetsWhichName(t *testing.T) {
	t.Parallel()
	h := build(t)
	named := func(id, name string) {
		w := webOf()
		w.Name = name
		h.addApp(id, w)
	}
	named("immich", "pictures")
	named("piwigo", "pictures")
	named("thief", "notes")
	named("wiki", "panel")
	named("panel", "")
	h.addApp("worker", nil)
	h.stored.Taken = func(_ context.Context, host string) bool { return host == "panel.apps.example" }
	for app, want := range map[string]string{"immich": "pictures", "piwigo": "piwigo", "thief": "thief", "notes": "notes", "wiki": "wiki", "panel": "", "worker": "", "gone": ""} {
		at, ok := h.stored.Address(t.Context(), app)
		if ok != (want != "") || ok && at != "https://"+want+".apps.example" {
			t.Errorf("%s: %s %v", app, at, ok)
		}
		if ok {
			if got, _ := h.stored.App(t.Context(), want+".apps.example"); got != app {
				t.Errorf("%s leads to %s", want, got)
			}
		}
	}
	for _, label := range []string{"immich", "panel", "worker"} {
		if got, ok := h.stored.App(t.Context(), label+".apps.example"); ok {
			t.Errorf("%s leads to %s", label, got)
		}
	}
	for z, want := range map[string]string{"": "", "https://Apps.Example:443/": zone, "https://apps.example:8443": zone + ":8443", "http://apps.localhost:8082": "http://apps.localhost:8082"} {
		h.stored.Zone = func(context.Context) string { return z }
		at, ok := h.stored.Address(t.Context(), "notes")
		if want = strings.Replace(want, "//", "//notes.", 1); at != want || ok != (want != "") {
			t.Errorf("%s: %s", z, at)
		}
	}
}

func TestChangesComeFromTheAppsOwnPages(t *testing.T) {
	t.Parallel()
	h := build(t)
	cookie := h.in(door.Visitor{Session: h.owner}, "notes")
	ws := []string{"Connection: Upgrade", "Upgrade: websocket", "Sec-WebSocket-Version: 13", "Sec-WebSocket-Key: AAAAAAAAAAAAAAAAAAAAAA=="}
	for name, c := range map[string]struct {
		method string
		heads  []string
		want   int
	}{
		"its own":                   {http.MethodPost, []string{"Origin: https://" + notes}, 200},
		"a foreign page":            {http.MethodPost, []string{"Origin: https://evil.example"}, 403},
		"a neighbour app":           {http.MethodDelete, []string{"Origin: https://" + photos, "Sec-Fetch-Site: same-site"}, 403},
		"the same name over http":   {http.MethodPost, []string{"Origin: http://" + notes}, 403},
		"another port":              {http.MethodPost, []string{"Origin: https://" + notes + ":8443"}, 403},
		"nobody":                    {http.MethodPost, nil, 403},
		"a sandbox":                 {http.MethodPost, []string{"Origin: null", "Sec-Fetch-Site: cross-site"}, 403},
		"its own without a name":    {http.MethodPost, []string{"Origin: null", "Sec-Fetch-Site: same-origin"}, 200},
		"two origins":               {http.MethodPost, []string{"Origin: https://" + notes, "Origin: https://evil.example"}, 403},
		"a method of its own":       {"PROPPATCH", nil, 403},
		"a foreign page that reads": {http.MethodGet, []string{"Origin: https://evil.example"}, 200},
		"a foreign socket":          {http.MethodGet, append([]string{"Origin: https://evil.example"}, ws...), 403},
		"a socket of nobody":        {http.MethodGet, ws, 403},
		"an echo":                   {http.MethodTrace, nil, 405},
	} {
		before := h.reached()
		a := h.ask(c.method, notes, "/x", append(c.heads, cookie)...)
		if a.StatusCode != c.want || (h.reached() > before) != (c.want == 200) {
			t.Errorf("%s: %d", name, a.StatusCode)
		}
	}
}

func TestPathsWithoutASignIn(t *testing.T) {
	t.Parallel()
	open := []string{"/api/", "/health"}
	for path, want := range map[string]bool{
		"/api/": true, "/api/v1/x?y=../z": true, "/api/a%20b": true, "/health": true, "/health?x": true, "/health/": false, "/healthy": false, "/api": false, "/": false, "/API/": false,
		"/api/../admin": false, "/api/%2e%2e/admin": false, "/api/..%2fadmin": false, "/api/..%5cadmin": false, "/api//admin": false, "/api/..;/admin": false,
		"/api/%252e%252e/admin": false, "/api/./x": false, "/api/x%00": false, "/api/x%0a": false, "/api/a%3fb": false, "/api/a%2Fb": false, "//api/": false,
	} {
		if got := door.OpenPath(open, path); got != want {
			t.Errorf("%s: %v", path, got)
		}
	}

	h := build(t)
	web := webOf()
	web.Outside = true
	h.addApp("feeds", web)
	own := webOf()
	own.SignIn, own.Outside = spec.SignInApp, true
	h.addApp("mail", own)
	inside := webOf()
	inside.SignIn = spec.SignInApp
	h.addApp("cellar", inside)
	far, near := "X-Forwarded-For: 198.51.100.7", "X-Forwarded-For: 192.168.1.7"
	for name, c := range map[string]struct {
		method, app, path string
		heads             []string
		want              int
	}{
		"an open path":                            {http.MethodPost, "feeds", "/api/x", []string{far, "Origin: https://any.example"}, 200},
		"beside it":                               {http.MethodGet, "feeds", "/admin", []string{far}, 401},
		"around it":                               {http.MethodGet, "feeds", "/api/%2e%2e/admin", []string{far}, 401},
		"from outside, without a yes to that":     {http.MethodGet, "notes", "/api/x", []string{far}, 401},
		"from home":                               {http.MethodGet, "notes", "/api/x", []string{near}, 200},
		"through a proxy that says nothing":       {http.MethodGet, "notes", "/api/x", nil, 401},
		"an app with its own sign-in":             {http.MethodPost, "mail", "/", []string{far}, 200},
		"that app from a foreign page":            {http.MethodPost, "mail", "/", []string{far, "Origin: https://evil.example"}, 403},
		"that app from a sandbox":                 {http.MethodPost, "mail", "/", []string{far, "Origin: null"}, 403},
		"one that is not for outside":             {http.MethodGet, "cellar", "/", []string{far}, 401},
		"one that is not for outside, from home":  {http.MethodGet, "cellar", "/", []string{near}, 200},
		"a visitor who claims to be from at home": {http.MethodGet, "cellar", "/", []string{"X-Forwarded-For: 192.168.1.7, 198.51.100.7"}, 401},
	} {
		if a := h.ask(c.method, c.app+".apps.example", c.path, c.heads...); a.StatusCode != c.want {
			t.Errorf("%s: %d", name, a.StatusCode)
		}
	}
}

func TestAnAppWithAPasswordEverybodyKnowsStaysBehindTheSignIn(t *testing.T) {
	t.Parallel()
	h := build(t)
	web := webOf()
	web.SignIn, web.Outside = spec.SignInApp, true
	h.addPlan(spec.Plan{App: "feeds", Web: web, Services: []spec.Service{{Image: spec.Image{Source: "docker.io/linuxserver/calibre-web"}}}})
	for at, want := range map[int64]int{0: http.StatusUnauthorized, 30: http.StatusOK} {
		_, err := h.store.Q.ServerAppKnownChangedSet(t.Context(), db.ServerAppKnownChangedSetParams{KnownChangedAt: at, ID: "feeds"})
		h.must(err)
		for _, path := range []string{"/", "/api/x"} {
			if a := h.ask(http.MethodGet, "feeds.apps.example", path); a.StatusCode != want {
				t.Errorf("%s changed at %d: %d", path, at, a.StatusCode)
			}
		}
	}
}

func TestWhatTheAppHears(t *testing.T) {
	t.Parallel()
	h := build(t)
	cookie := h.in(door.Visitor{Session: h.owner}, "notes")
	a := h.ask(http.MethodGet, notes, "/a%2Fb//c?x=1;y=%zz", cookie+"; popcan_session=s; __Host-popcan_session=s; popcan_member=m; lang=en; __Host-own=1",
		"Remote-User: admin", "Remote_User: admin", "Remote.User: admin", "X_Forwarded_User: admin", "X-Auth-Request-Email: a", "X-Forwarded-Email: a", "X-Forwarded-Host: evil.example", "Forwarded: for=1.2.3.4",
		"X-Forwarded-For: 10.0.0.1, 198.51.100.7", "X-Real-IP: 10.0.0.1", "X-Original-URL: /admin", "Cf-Access-Jwt-Assertion: x", "Proxy: evil", "Te: trailers",
		"Connection: X-Forwarded-For, X-Forwarded-Host", "Upgrade: h2c", "Authorization: Basic eDp5", "X-Csrf-Token: t")
	if a.StatusCode != http.StatusForbidden {
		t.Fatal("an upgrade of another kind needs the origin too", a.StatusCode)
	}
	a = h.ask(http.MethodGet, notes, "/a%2Fb//c?x=1;y=%zz", cookie+"; popcan_session=s; __Host-popcan_session=s; popcan_member=m; lang=en; __Host-own=1", "Origin: https://"+notes,
		"Remote-User: admin", "Remote_User: admin", "Remote.User: admin", "X_Forwarded_User: admin", "X-Auth-Request-Email: a", "X-Forwarded-Email: a", "X-Forwarded-Host: evil.example", "Forwarded: for=1.2.3.4",
		"X-Forwarded-For: 10.0.0.1, 198.51.100.7", "X-Real-IP: 10.0.0.1", "X-Original-URL: /admin", "Cf-Access-Jwt-Assertion: x", "Proxy: evil", "Te: trailers",
		"Connection: X-Forwarded-For, X-Forwarded-Host, Upgrade", "Upgrade: h2c", "Authorization: Basic eDp5", "X-Csrf-Token: t")
	if a.StatusCode != http.StatusOK {
		t.Fatal(a.StatusCode, a.body)
	}
	r := h.last()
	want := http.Header{
		"Cookie": {"lang=en; __Host-own=1"}, "X-Forwarded-For": {"198.51.100.7"}, "X-Forwarded-Proto": {"https"}, "X-Forwarded-Host": {notes}, "X-Forwarded-Port": {"443"}, "Authorization": {"Basic eDp5"},
		"X-Csrf-Token": {"t"}, "Origin": {"https://" + notes}, "Accept-Encoding": {"gzip"}, "User-Agent": {"Go-http-client/1.1"},
	}
	if r.Host != notes || r.RequestURI != "/a%2Fb//c?x=1;y=%zz" || fmt.Sprint(r.Header) != fmt.Sprint(want) {
		t.Errorf("%s %s\n%v", r.Host, r.RequestURI, r.Header)
	}
}

func TestWhatTheBrowserGets(t *testing.T) {
	t.Parallel()
	h := build(t)
	cookie := h.in(door.Visitor{Session: h.owner}, "notes")
	h.app = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Set-Cookie", "early=1; Domain=apps.example")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header()["Set-Cookie"] = []string{
			"a=1; Domain=apps.example; Path=/x; HttpOnly", "b=2; secure; domain = .apps.example", "__Host-popcan_door=evil; Path=/; Secure", "popcan_session=evil", "=popcan_session=evil", "popcan_member",
		}
		w.Header().Set("Clear-Site-Data", `"*"`)
		w.Header().Set("Alt-Svc", `h2=":444"`)
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Accel-Redirect", "/private/key")
		w.Header().Set("X-Sendfile", "/etc/passwd")
		w.WriteHeader(http.StatusTeapot)
	}
	a := h.ask(http.MethodGet, notes, "/", cookie)
	if got := a.Header.Values("Set-Cookie"); !slices.Equal(got, []string{"a=1; Path=/x; HttpOnly; Secure", "b=2; secure"}) {
		t.Errorf("%q", got)
	}
	if a.Header.Get("X-Accel-Redirect") != "" || a.Header.Get("X-Sendfile") != "" {
		t.Error("the app gives orders to the proxy in front", a.Header)
	}
	if a.StatusCode != http.StatusTeapot || a.Header.Get("Clear-Site-Data") != "" || a.Header.Get("Alt-Svc") != "" || a.Header.Get("X-Frame-Options") != "DENY" {
		t.Error(a.StatusCode, a.Header)
	}
	h.ask(http.MethodGet, notes, "/", cookie+"; a=planted; a=1; b=planted; b=worse; c=3")
	if got := h.last().Header.Get("Cookie"); got != "a=1; c=3" {
		t.Error("a cookie of a neighbour was passed on: ", got)
	}
	if _, _, line, ok := door.OfApp("a=1; Domain=x", false); !ok || line != "a=1" {
		t.Error(line)
	}
}

func TestNobodyOnTheWayKeepsAnAnswer(t *testing.T) {
	t.Parallel()
	h := build(t)
	cookie := h.in(door.Visitor{Session: h.owner}, "notes")
	for from, want := range map[string]string{
		"": "private", "public, max-age=60, s-maxage=600": "private, max-age=60", "no-store": "private, no-store", "Private, immutable": "private, immutable",
	} {
		h.mu.Lock()
		h.app = func(w http.ResponseWriter, _ *http.Request) {
			if from != "" {
				w.Header().Set("Cache-Control", from)
			}
			w.Header().Set("CDN-Cache-Control", "max-age=600")
			w.Header().Set("Content-Type", "image/jpeg")
		}
		h.mu.Unlock()
		a := h.ask(http.MethodGet, notes, "/photo.jpg", cookie)
		if a.StatusCode != http.StatusOK || a.Header.Get("Cache-Control") != want || a.Header.Get("CDN-Cache-Control") != "no-store" || a.Header.Get("Cloudflare-CDN-Cache-Control") != "no-store" {
			t.Errorf("%q: %d %v", from, a.StatusCode, a.Header)
		}
	}
}

func TestPagesOfAnAppThatIsClosed(t *testing.T) {
	t.Parallel()
	h := build(t)
	cookie := h.in(door.Visitor{Session: h.owner}, "notes")
	host := notes
	see := func(what, title string) {
		t.Helper()
		a := h.ask(http.MethodGet, host, "/", cookie)
		if a.StatusCode != http.StatusServiceUnavailable || !strings.Contains(a.body, "<h1>"+title+"</h1>") || a.Header.Get("Retry-After") == "" {
			t.Errorf("%s: %d %s", what, a.StatusCode, a.body)
		}
	}
	for state, title := range map[string]string{"stopped": "Notes is stopped", "installing": "Notes is starting", "failing": "Notes does not work right now"} {
		h.state("notes", state)
		see(state, title)
		if a := h.ask(http.MethodGet, notes, "/"); a.StatusCode != http.StatusUnauthorized {
			t.Error("a stranger learns how the app is", a.StatusCode)
		}
	}
	h.state("notes", "running")
	h.must(h.store.Q.ServerJobCreate(t.Context(), db.ServerJobCreateParams{ID: "j", Thing: "app:notes", Kind: "change", Step: "pull", Data: "{}", Actor: "owner", StartedAt: 30}))
	if a := h.ask(http.MethodGet, notes, "/", cookie); a.StatusCode != http.StatusOK {
		t.Error("closed while only the images are fetched", a.StatusCode)
	}
	_, err := h.store.Q.ServerJobStep(t.Context(), db.ServerJobStepParams{Step: "start", Data: "{}", ID: "j"})
	h.must(err)
	see("a change", "Notes is being updated")
	for kind, steps := range map[string]map[string]bool{
		"update":    {"warm": false, "prepare": false, "copy": true, "start": true, "switch": true, "sweep": false},
		"move":      {"warm": false, "stop": true, "last": true, "compare": true, "trial": true, "switch": true, "confirm": true, "sweep": false},
		"reclaim":   {"check": true, "prepare": true, "start": true, "switch": true, "sweep": false},
		"downgrade": {"bring": false, "stop": true, "swap": true, "start": true, "switch": true, "sweep": false},
	} {
		for step, shut := range steps {
			data := "{}"
			if kind == "update" && shut {
				data = `{"update":{"stopped":30}}`
			}
			_, err = h.store.DB.ExecContext(t.Context(), "UPDATE server_jobs SET kind = ?, step = ?, data = ?", kind, step, data)
			h.must(err)
			if shut {
				title := "Notes is being updated"
				if kind == "move" || kind == "reclaim" {
					title = "Notes is moving to another server"
				}
				see(kind+" "+step, title)
			} else if a := h.ask(http.MethodGet, notes, "/", cookie); a.StatusCode != http.StatusOK {
				t.Errorf("closed at %s of %s: %d", step, kind, a.StatusCode)
			}
		}
	}
	_, err = h.store.DB.ExecContext(t.Context(), `UPDATE server_jobs SET kind = 'update', step = 'copy', data = '{"code":"turn","update":{}}'`)
	h.must(err)
	if a := h.ask(http.MethodGet, notes, "/", cookie); a.StatusCode != http.StatusOK {
		t.Error("closed while the update waits for another copy", a.StatusCode)
	}
	_, err = h.store.DB.ExecContext(t.Context(), "UPDATE server_jobs SET kind = 'restart'")
	h.must(err)
	see("a restart", "Notes is starting")
	_, err = h.store.DB.ExecContext(t.Context(), "UPDATE server_jobs SET status = 'done'")
	h.must(err)
	for _, a := range [][2]string{{"away", "Away cannot be reached"}, {"deaf", "Deaf does not work right now"}} {
		h.addApp(a[0], webOf())
		host, cookie = a[0]+".apps.example", h.in(door.Visitor{Session: h.owner}, a[0])
		see(a[0], a[1])
	}
	h.state("deaf", "starting")
	see("a young app that does not listen", "Deaf is starting")
	h.state("notes", "starting")
	if a := h.ask(http.MethodGet, notes, "/", h.in(door.Visitor{Session: h.owner}, "notes")); a.StatusCode != http.StatusOK {
		t.Error("an app that listens is closed after a restart of the server", a.StatusCode)
	}
}

func (h *house) socket(cookie string) *websocket.Conn {
	h.t.Helper()
	c, _, err := websocket.Dial(h.t.Context(), "ws://"+h.at+"/live", &websocket.DialOptions{Host: notes, HTTPHeader: http.Header{"Origin": {"https://" + notes}, "Cookie": {strings.TrimPrefix(cookie, "Cookie: ")}}})
	h.must(err)
	h.t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func echo(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow() //nolint:errcheck // the test is over
	for {
		k, b, err := c.Read(r.Context())
		if err != nil || c.Write(r.Context(), k, b) != nil {
			return
		}
	}
}

func TestARightTakenAwayEndsWhatIsOpen(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.door.Hurry(20*time.Millisecond, time.Minute, 240)
	h.app = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/live" {
			echo(w, r)
			return
		}
		_, _ = io.WriteString(w, "begun")
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}
	cookie := h.in(h.anna(), "notes")
	c := h.socket(cookie)
	h.must(c.Write(t.Context(), websocket.MessageText, []byte("hello")))
	if _, b, err := c.Read(t.Context()); err != nil || string(b) != "hello" {
		t.Fatal(string(b), err)
	}
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+h.at+"/stream", nil)
	r.Host = notes
	r.Header.Set("Cookie", strings.TrimPrefix(cookie, "Cookie: "))
	res, err := plain.Do(r)
	h.must(err)
	defer res.Body.Close()
	if _, err := io.ReadFull(res.Body, make([]byte, 5)); err != nil {
		t.Fatal(err)
	}
	h.must(h.store.Q.PersonAppsClear(t.Context(), "anna"))
	if _, _, err := c.Read(t.Context()); err == nil {
		t.Error("the socket stayed open")
	}
	if _, err := io.ReadAll(res.Body); err == nil {
		t.Error("the stream ended as if it were whole")
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.app = echo
	h.door.Hurry(time.Minute, time.Second, 1)
	cookie := h.in(door.Visitor{Session: h.owner}, "notes")
	c := h.socket(cookie)
	if a := h.ask(http.MethodGet, notes, "/", cookie); a.StatusCode != http.StatusServiceUnavailable || !strings.Contains(a.body, "too many open connections") {
		t.Error(a.StatusCode, a.body)
	}
	if _, _, err := c.Read(t.Context()); err == nil {
		t.Error("a silent socket stayed open")
	}
}

func TestABodyHasNoLimit(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.app = func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		_ = json.NewEncoder(w).Encode(n)
	}
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, "http://"+h.at+"/big", io.LimitReader(zeros{}, 40<<20))
	r.Host = photos
	r.Header.Set("Origin", "https://"+photos)
	r.Header.Set("Cookie", strings.TrimPrefix(h.in(door.Visitor{Session: h.owner}, "photos"), "Cookie: "))
	res, err := plain.Do(r)
	h.must(err)
	defer res.Body.Close()
	if b, _ := io.ReadAll(res.Body); strings.TrimSpace(string(b)) != "41943040" {
		t.Error(res.StatusCode, string(b))
	}
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }

func (h *house) raw(at, text string) net.Conn {
	h.t.Helper()
	c, err := (&net.Dialer{}).DialContext(h.t.Context(), "tcp", at)
	h.must(err)
	h.t.Cleanup(func() { _ = c.Close() })
	h.must(c.SetDeadline(time.Now().Add(20 * time.Second)))
	_, err = io.WriteString(c, text)
	h.must(err)
	return c
}

func TestSlowVisitorsAreSentAway(t *testing.T) {
	t.Parallel()
	h := build(t)
	at := h.serve(func(ctx context.Context, ln net.Listener, next http.Handler) error {
		return door.ServeWith(ctx, ln, next, 500*time.Millisecond, time.Second)
	})
	cookie := h.in(door.Visitor{Session: h.owner}, "notes")
	for what, text := range map[string]string{
		"heads that never end": "GET / HTTP/1.1\r\nHost: " + notes + "\r\nX-A: ",
		"a body of a stranger": "POST / HTTP/1.1\r\nHost: " + notes + "\r\nContent-Length: 100\r\n\r\na",
		"a body for an app":    "POST / HTTP/1.1\r\nHost: " + notes + "\r\n" + cookie + "\r\nOrigin: https://" + notes + "\r\nContent-Length: 100\r\n\r\na",
	} {
		if _, err := io.Copy(io.Discard, h.raw(at, text)); err != nil && strings.Contains(err.Error(), "timeout") {
			t.Errorf("%s: the connection stayed open", what)
		}
	}
	res, err := http.ReadResponse(bufio.NewReader(h.raw(at, "GET / HTTP/1.1\r\nHost: "+notes+"\r\nX-Big: "+strings.Repeat("a", 80<<10)+"\r\n\r\n")), nil)
	if err != nil || res.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
		t.Error(err, res)
	}
}

func TestNoRequestHidesInAnother(t *testing.T) {
	t.Parallel()
	h := build(t)
	cookie := h.in(door.Visitor{Session: h.owner}, "notes")
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	h.must(err)
	t.Cleanup(func() { _ = ln.Close() })
	h.dialer["notes/Web_1:80"] = ln.Addr().String()
	wire := make(chan string, 16)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
				var b strings.Builder
				buf := make([]byte, 4096)
				for {
					n, err := c.Read(buf)
					b.Write(buf[:n])
					if err != nil || strings.HasSuffix(b.String(), "0\r\n\r\n") || strings.Contains(b.String(), "SMUGGLED") {
						break
					}
				}
				_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok")
				wire <- b.String()
			}()
		}
	}()
	head := "POST /up HTTP/1.1\r\nHost: " + notes + "\r\n" + cookie + "\r\nOrigin: https://" + notes + "\r\n"
	hidden := "GET /SMUGGLED HTTP/1.1\r\nHost: " + notes + "\r\n\r\n"
	for name, c := range map[string]struct {
		text   string
		status int
	}{
		"a length and chunks":        {head + "Content-Length: 5\r\nTransfer-Encoding: chunked\r\n\r\n3\r\nabc\r\n0\r\n\r\n", 200},
		"two lengths":                {head + "Content-Length: 5\r\nContent-Length: 60\r\n\r\nabcde" + hidden, 400},
		"a strange encoding":         {head + "Transfer-Encoding: xchunked\r\n\r\n" + hidden, 501},
		"two encodings":              {head + "Transfer-Encoding: chunked\r\nTransfer-Encoding: identity\r\n\r\n0\r\n\r\n" + hidden, 400},
		"a space before the colon":   {head + "Transfer-Encoding : chunked\r\n\r\n0\r\n\r\n", 400},
		"two hosts":                  {head + "Host: photos.apps.example\r\n\r\n", 400},
		"a sign before the length":   {head + "Content-Length: +5\r\n\r\nabcde", 400},
		"a line break in the target": {"GET /a\rb HTTP/1.1\r\nHost: " + notes + "\r\n\r\n", 400},
	} {
		res, err := http.ReadResponse(bufio.NewReader(h.raw(h.at, c.text)), nil)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if res.StatusCode != c.status && (c.status == 200 || res.StatusCode < 400) {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
		if c.status != 200 {
			continue
		}
		if got := <-wire; strings.Count(got, "HTTP/1.1") != 1 || strings.Contains(got, "Content-Length") || !strings.Contains(got, "Transfer-Encoding: chunked") || !strings.HasSuffix(got, "3\r\nabc\r\n0\r\n\r\n") {
			t.Errorf("%s: %q", name, got)
		}
	}
	trailer := head + "Transfer-Encoding: chunked\r\nTrailer: Remote-User\r\n\r\n3\r\nabc\r\n0\r\nRemote-User: admin\r\n\r\n"
	if _, err := http.ReadResponse(bufio.NewReader(h.raw(h.at, trailer)), nil); err != nil {
		t.Fatal(err)
	}
	if got := <-wire; strings.Contains(got, "Remote-User") {
		t.Errorf("%q", got)
	}
	fake := "GET /live HTTP/1.1\r\nHost: " + notes + "\r\n" + cookie + "\r\nOrigin: https://" + notes + "\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n" + hidden
	conn := h.raw(h.at, fake)
	if res, err := http.ReadResponse(bufio.NewReader(conn), nil); err != nil || res.StatusCode != http.StatusOK {
		t.Fatal(res, err)
	}
	if got := <-wire; strings.Contains(got, "SMUGGLED") {
		t.Errorf("the rest after a refused WebSocket reached the app unchecked: %q", got)
	}
}

func TestAnAppCannotTakeTheConnectionOver(t *testing.T) {
	t.Parallel()
	h := build(t)
	cookie := h.in(door.Visitor{Session: h.owner}, "notes")
	for name, answer := range map[string]string{
		"without heads":     "HTTP/1.1 101 Switching Protocols\r\n\r\n",
		"with heads":        "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n",
		"with an empty one": "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: \r\n\r\n",
	} {
		h.app = func(w http.ResponseWriter, _ *http.Request) {
			c, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			_, _ = io.WriteString(c, answer+"HTTP/1.1 200 OK\r\nContent-Length: 4\r\n\r\nevil")
			_, _ = io.Copy(io.Discard, c)
			_ = c.Close()
		}
		if a := h.ask(http.MethodGet, notes, "/", cookie); a.StatusCode != http.StatusServiceUnavailable || strings.Contains(a.body, "evil") {
			t.Errorf("%s: %d %s", name, a.StatusCode, a.body)
		}
	}
}

func FuzzACookieOfAnApp(f *testing.F) {
	for _, s := range []string{"a=1", "a=1; Domain=x; Secure", "=popcan_door=1", "__Host-popcan_door=1", " a = b ;;domain", "a"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		name, _, out, ok := door.OfApp(line, true)
		if !ok {
			return
		}
		low := strings.ToLower(out)
		if name == "" || strings.HasPrefix(low, "popcan_") || strings.HasPrefix(low, "__host-popcan_") {
			t.Errorf("%q", out)
		}
		for i, p := range strings.Split(low, ";") {
			key, _, _ := strings.Cut(p, "=")
			if i > 0 && strings.TrimSpace(key) == "domain" {
				t.Errorf("%q", out)
			}
		}
	})
}

// lateRights takes the right away right after it was asked for the first time.
type lateRights struct {
	door.Rights
	once sync.Once
	take func()
}

func (l *lateRights) May(ctx context.Context, v door.Visitor, app string) error {
	err := l.Rights.May(ctx, v, app)
	l.once.Do(l.take)
	return err
}

func TestARightThatEndsWhileARequestIsLetInCounts(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.app = echo
	cookie := h.in(h.anna(), "notes")
	rights := &lateRights{Rights: h.stored}
	h.door = door.New(door.Options{
		Q: h.store.Q, Names: h.stored, Apps: h.stored, Rights: rights, Dialer: h.dialer, Now: h.now, Log: store.NopLogger(),
		Panel: func(context.Context) string { return "" }, On: func(context.Context) bool { return true },
	})
	rights.take = func() {
		if err := h.store.Q.PersonAppsClear(context.WithoutCancel(t.Context()), "anna"); err != nil {
			t.Error(err)
		}
		h.door.Recheck()
	}
	h.at = h.serve(door.Serve)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws://"+h.at+"/live", &websocket.DialOptions{Host: notes, HTTPHeader: http.Header{"Origin": {"https://" + notes}, "Cookie": {strings.TrimPrefix(cookie, "Cookie: ")}}})
	if err == nil {
		defer c.CloseNow() //nolint:errcheck // the test is over
		_, _, err = c.Read(ctx)
	}
	if err == nil || ctx.Err() != nil {
		t.Fatal("the socket stayed open:", err)
	}
}

func TestASessionIsLetInAtSoManyBrowsers(t *testing.T) {
	t.Parallel()
	h := build(t)
	who, anna := door.Visitor{Session: h.owner}, h.anna()
	hers := h.in(anna, "notes")
	first := h.in(who, "notes")
	for range door.MaxSessions {
		h.in(who, "notes")
	}
	var n int
	h.must(h.store.DB.QueryRowContext(t.Context(), "SELECT count(*) FROM door_sessions").Scan(&n))
	if n != door.MaxSessions+1 {
		t.Error(n)
	}
	if a := h.ask(http.MethodGet, notes, "/", first); a.StatusCode != http.StatusUnauthorized {
		t.Error("the oldest one still works", a.StatusCode)
	}
	if a := h.ask(http.MethodGet, notes, "/", hers); a.StatusCode != http.StatusOK {
		t.Error("the owner's browsers closed a member's", a.StatusCode)
	}
}
