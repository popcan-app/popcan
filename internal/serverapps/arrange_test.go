package serverapps_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const oneSignIn = `
  signin:
    way: oidc
    back: [/auth/callback]
    form: /login
    set: {web: {OIDC: $PopcanSignInIssuer}}
    own: {method: GET, path: /settings, heads: {Authorization: "Bearer {token}"}, status: 200, has: ['"openid":true'], lacks: ['"issuer":"{issuer}"']}
    filled: {method: GET, path: /settings, heads: {Authorization: "Bearer {token}"}, status: 200, has: ['"issuer":"'], lacks: ['"issuer":"{issuer}"', '"issuer":""']}
    enable:
      - {method: PATCH, path: /settings, heads: {Authorization: "Bearer {token}"}, status: 200, body: '{"openid":true,"issuer":"{issuer}","ask":"{address}/.popcan/signin","secret":"{secret}","byName":true,"text":"Popcan"}'}
    still: {method: GET, path: /settings, heads: {Authorization: "Bearer {token}"}, status: 200, has: ['"openid":true', '"issuer":"{issuer}"']}
    renew:
      - {method: PATCH, path: /settings, heads: {Authorization: "Bearer {token}"}, status: 200, body: '{"openid":false}'}
      - {method: PATCH, path: /settings, heads: {Authorization: "Bearer {token}"}, status: 200, body: '{"openid":true,"ask":"{address}/.popcan/signin","secret":"{secret}"}'}
    round:
      - {method: GET, path: /auth/openid, status: 302, leads: to}
      - {popcan: "{to}"}
      - {method: GET, path: "{backpath}", status: 302, leads: page}
      - {keep: {token: "accessToken=([^&]+)"}, from: page}
    who: {method: GET, path: /me, heads: {Authorization: "Bearer {token}"}, status: 200, keep: {who: "id=(.+)"}}
    after:
      - {method: PATCH, path: /settings, heads: {Authorization: "Bearer {token}"}, status: 200, body: '{"byName":false,"register":true}'}
    store: {session: "{token}"}
`

const firstSettings = `
  settings:
    - name: books
      says: A library for the folder Books
      there: {method: GET, path: /libs, heads: {Authorization: "Bearer {token}"}, status: 200, has: ['lib:']}
      do: [{method: POST, path: /libs, heads: {Authorization: "Bearer {token}"}, body: books, status: 201}]
      check: {method: GET, path: /libs, heads: {Authorization: "Bearer {token}"}, status: 200, has: ['lib:books']}
    - name: podcasts
      says: A library for the folder Podcasts
      there: {method: GET, path: /libs, heads: {Authorization: "Bearer {token}"}, status: 200, has: ['lib:']}
      do: [{method: POST, path: /libs, heads: {Authorization: "Bearer {token}"}, body: podcasts, status: 201}]
      check: {method: GET, path: /libs, heads: {Authorization: "Bearer {token}"}, status: 200, has: ['lib:podcasts']}
`

const linked = `
    - name: links
      says: The address for links
      do: [{method: PUT, path: /link, heads: {Authorization: "Bearer {token}"}, body: '{address}', status: 200}]
      check: {method: GET, path: /link, heads: {Authorization: "Bearer {token}"}, status: 200, has: ['{address}']}
`

type account struct {
	id, name, password, sub string
	full                    string
	admin                   bool
}

// library is an app with a sign-in of its own, one by Popcan and libraries.
type library struct {
	mu       sync.Mutex
	open     bool
	accounts []*account
	set      map[string]any
	libs     []string
	link     string
	asked    []string
	// fails answers these with 500, wrong signs everybody by Popcan in as the last account.
	fails map[string]bool
	wrong bool
	by    *provider
	// conf is a document that is sent whole, hangs makes an account and does not say so.
	conf  string
	hangs bool
	// loads is what the app answers as one that is not up yet.
	loads string
	// shut is a login that had too many wrong passwords.
	shut string
}

func (l *library) add(name, password, sub string) *account {
	a := &account{id: fmt.Sprintf("u%d", len(l.accounts)+1), name: name, password: password, sub: sub}
	l.accounts = append(l.accounts, a)
	return a
}

func (l *library) first(f func(*account) bool) *account {
	if i := slices.IndexFunc(l.accounts, f); i >= 0 {
		return l.accounts[i]
	}
	return nil
}

func (l *library) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	what := r.Method + " " + r.URL.Path
	l.asked = append(l.asked, what)
	me := l.first(func(a *account) bool { return "Bearer t-"+a.id == r.Header.Get("Authorization") })
	switch {
	case l.loads == what:
		w.WriteHeader(http.StatusServiceUnavailable)
	case l.fails[what]:
		w.WriteHeader(http.StatusInternalServerError)
	case what == "POST /signup" && l.open:
		l.open = false
		l.add(r.FormValue("user"), r.FormValue("password"), "")
		w.WriteHeader(http.StatusCreated)
	case what == "POST /login" && l.shut != "" && r.FormValue("user") == l.shut:
		w.WriteHeader(http.StatusTooManyRequests)
	case what == "POST /login":
		a := l.first(func(a *account) bool {
			return a.name == r.FormValue("user") && a.password != "" && a.password == r.FormValue("password")
		})
		if a == nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Set-Cookie", "sid=pw-"+a.id)
		w.WriteHeader(http.StatusSeeOther)
		_, _ = io.WriteString(w, "token=t-"+a.id)
	case what == "GET /auth/openid" && l.set["openid"] == true:
		w.Header().Set("Set-Cookie", "flow=1; Secure")
		back := r.Header.Get("X-Forwarded-Proto") + "://" + r.Host + "/auth/callback"
		w.Header().Set("Location", fmt.Sprint(l.set["ask"])+"?"+url.Values{"redirect_uri": {back}, "state": {"s"}}.Encode())
		w.WriteHeader(http.StatusFound)
	case what == "GET /auth/callback":
		w.Header().Set("Location", "/login?error=no")
		if a := l.comes(r); a != nil {
			w.Header().Set("Set-Cookie", "sid=popcan-"+a.id)
			w.Header().Set("Location", "/login?accessToken=t-"+a.id+"&x=1")
		}
		w.WriteHeader(http.StatusFound)
	case me == nil:
		w.WriteHeader(http.StatusUnauthorized)
	case what == "GET /me":
		_, _ = io.WriteString(w, "id="+me.id)
	case me != l.accounts[0]:
		w.WriteHeader(http.StatusForbidden)
	case what == "GET /settings":
		_ = json.NewEncoder(w).Encode(l.set)
	case what == "PATCH /settings":
		_ = json.NewDecoder(r.Body).Decode(&l.set)
	case what == "GET /libs":
		_, _ = io.WriteString(w, "all")
		for _, x := range l.libs {
			_, _ = io.WriteString(w, " lib:"+x)
		}
	case what == "POST /libs":
		b, _ := io.ReadAll(r.Body)
		l.libs = append(l.libs, string(b))
		w.WriteHeader(http.StatusCreated)
	case what == "POST /users":
		var in struct {
			Name, Full, Password string
			Admin                bool
		}
		switch {
		case json.NewDecoder(r.Body).Decode(&in) != nil || r.Header.Get("X-Password") != me.password:
			w.WriteHeader(http.StatusBadRequest)
			return
		case l.first(func(a *account) bool { return a.name == in.Name }) != nil:
			w.WriteHeader(http.StatusConflict)
			return
		}
		a := l.add(in.Name, in.Password, "")
		a.full, a.admin = in.Full, in.Admin
		if l.hangs {
			l.hangs = false
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(http.StatusCreated)
	case what == "GET /users":
		_, _ = fmt.Fprintf(w, "found=%t", l.first(func(a *account) bool { return strings.EqualFold(a.name, r.FormValue("name")) }) != nil)
	case what == "GET /conf":
		_, _ = io.WriteString(w, l.conf)
	case what == "PUT /conf":
		b, _ := io.ReadAll(r.Body)
		l.conf = string(b)
	case what == "PUT /link":
		b, _ := io.ReadAll(r.Body)
		l.link = string(b)
	case what == "GET /link":
		_, _ = io.WriteString(w, l.link)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (l *library) comes(r *http.Request) *account {
	c, ok := l.by.code(r.FormValue("code"))
	if flow, err := r.Cookie("flow"); !ok || err != nil || flow.Value != "1" || r.FormValue("state") != "s" || l.set["secret"] != "secret-of-demo" {
		return nil
	}
	if l.wrong {
		return l.accounts[len(l.accounts)-1]
	}
	if a := l.first(func(a *account) bool { return a.sub == c.sub }); a != nil {
		return a
	}
	if a := l.first(func(a *account) bool { return a.name == c.login }); a != nil && l.set["byName"] == true {
		a.sub = c.sub
		return a
	}
	if l.set["register"] == true {
		return l.add(c.login, "", c.sub)
	}
	return nil
}

func (l *library) times(what string) (n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, a := range l.asked {
		if a == what {
			n++
		}
	}
	return n
}

func (l *library) is(name string) any {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.set[name]
}

func (l *library) has() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.libs, " ")
}

func (l *library) change(f func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f()
}

type coded struct{ sub, login string }

// provider is Popcan as the sign-in, which knows people by names.
type provider struct {
	mu    sync.Mutex
	apps  oidc.Apps
	names map[string]string
	codes map[string]coded
	froms []oidc.From
	ends  int
	fail  error
	// sessions are the real ones, where a test minds them.
	sessions map[string]bool
}

func (p *provider) Take(context.Context, string, string, net.Conn) {}

func (p *provider) Answer(ctx context.Context, app string, w oidc.Who, q oidc.Asked) (string, error) {
	p.mu.Lock()
	apps := p.apps
	p.mu.Unlock()
	place, err := apps.SignInOf(ctx, app)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.froms = append(p.froms, q.From)
	back := q.Query.Get("redirect_uri")
	switch {
	case p.fail != nil:
		return "", p.fail
	case p.sessions != nil && w.Session != "" && !p.sessions[w.Session]:
		return "", oidc.ErrClosed
	case err != nil:
		return "", err
	case !place.On && q.From != oidc.Arrangement:
		return "", oidc.ErrOff
	case back != q.At+place.Back[0]:
		return "", oidc.ErrBack
	}
	code := fmt.Sprintf("c%d", len(p.codes)+1)
	p.codes[code] = coded{"sub-" + w.Person, p.names[w.Person]}
	return back + "?" + url.Values{"code": {code}, "state": {q.Query.Get("state")}}.Encode(), nil
}

func (p *provider) code(c string) (coded, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out, ok := p.codes[c]
	delete(p.codes, c)
	p.codes["used "+c] = coded{}
	return out, ok
}

func (p *provider) End(string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ends++
}

func (p *provider) Client(app string) (id, secret string) { return app, "secret-of-" + app }

func (p *provider) Derived(app string, w oidc.Who) (sub, uid, mail string) {
	return "sub-" + w.Person, "p-" + w.Person, w.Person + "@people.example.com"
}

func packWith(t *testing.T, blocks string) []shelf.Packed {
	t.Helper()
	from := shelftest.Files(t, nil)
	change := func(at string, by func(string) string) {
		from[at] = &fstest.MapFile{Data: []byte(by(string(from[at].Data)))}
	}
	change("packs/demo/compose.yaml", func(text string) string {
		head, _, _ := strings.Cut(text, "  secrets:\n")
		return strings.Replace(head, "    environment:\n      ADMIN_USER: owner\n      ADMIN_PASSWORD: ${ADMIN_PASSWORD}\n", "", 1) + "  first: signup\n"
	})
	from["packs/demo/setup.yaml"] = &fstest.MapFile{Data: []byte(strings.TrimPrefix(strings.ReplaceAll(blocks, "\n  ", "\n"), "\n"))}
	change("packs/demo/test.json", func(text string) string {
		return strings.Replace(text, "{", `{"first":[{"method":"POST","path":"/signup","form":{"user":"{login}","password":"{password}"},"status":201}],`, 1)
	})
	return did[[]shelf.Packed](t)(shelf.FromPacks(from))
}

type arranged struct {
	*rig
	l *library
	p *provider
}

// arranges is an app nobody arranges but the test.
func arranges(t *testing.T, blocks string) *arranged {
	t.Helper()
	return arrangesWith(t, blocks, func(r *rig) { r.unfollowed = true })
}

func arrangesWith(t *testing.T, blocks string, also ...func(r *rig)) *arranged {
	t.Helper()
	p := &provider{names: map[string]string{"": "owner", "anna": "anna"}, codes: map[string]coded{}}
	l := &library{open: true, set: map[string]any{}, fails: map[string]bool{}, by: p}
	a := &arranged{demoOf(t, packWith(t, blocks), l.ServeHTTP, append(also, func(r *rig) { r.asked = p })...), l, p}
	a.asksHere()
	a.installDemo(false)
	return a
}

func (a *arranged) asksHere() {
	a.p.mu.Lock()
	defer a.p.mu.Unlock()
	a.p.apps = a.m
}

func (a *arranged) arrange(first bool) {
	a.t.Helper()
	if step, err := a.m.ArrangeFrom(a.t.Context(), "demo", serverapps.StepAccount, first); err != nil {
		a.t.Fatal(step, err)
	}
}

func (a *arranged) refused(step serverapps.Step) {
	a.t.Helper()
	if at, err := a.m.ArrangeFrom(a.t.Context(), "demo", serverapps.StepAccount, true); err == nil || at != step || a.t.Context().Err() != nil {
		a.t.Fatalf("it ended at %q with %v", at, err)
	}
}

func (a *arranged) now() serverapps.ServerAppOneSignIn {
	a.t.Helper()
	s := did[*serverapps.ServerAppOneSignIn](a.t)(a.m.OneSignIn(a.t.Context(), "demo"))
	if s == nil {
		a.t.Fatal("nothing about the sign-in")
	}
	return *s
}

func (a *arranged) is(state serverapps.OneSignInState, code string, settings ...serverapps.ServerAppSettingState) {
	a.t.Helper()
	s := a.now()
	got := []serverapps.ServerAppSettingState{}
	for _, x := range s.Settings {
		got = append(got, x.State)
	}
	if s.State != state || s.Code != code || !slices.Equal(got, append([]serverapps.ServerAppSettingState{}, settings...)) {
		a.t.Fatalf("%+v", s)
	}
}

func (a *arranged) isOpen(want bool) {
	a.t.Helper()
	if p := did[oidc.Place](a.t)(a.m.SignInOf(a.t.Context(), "demo")); p.On != want {
		a.t.Fatalf("the door: %+v", p)
	}
}

const (
	done   = serverapps.SettingDone
	yours  = serverapps.SettingYours
	failed = serverapps.SettingFailed
	wanted = serverapps.SettingWanted
)

func TestAFreshAppIsArrangedWithoutAnOpening(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn+firstSettings)
	if _, err := a.m.SignInOf(t.Context(), "demo"); !errors.Is(err, oidc.ErrOff) {
		t.Error("before the first time", err)
	}
	a.arrange(true)
	a.is(serverapps.OneSignInOn, "", done, done)
	a.isOpen(true)
	if a.l.has() != "books podcasts" || len(a.l.accounts) != 1 || a.l.accounts[0].sub != "sub-" || a.l.is("byName") != false || a.l.is("register") != true {
		t.Errorf("%s %+v %v", a.l.has(), a.l.accounts[0], a.l.set)
	}
	if s := a.now(); s.Way != spec.WayOIDC || s.Form != demoAt+"/login" || s.Members || s.At == 0 {
		t.Errorf("%+v", s)
	}
	a.l.change(func() { a.l.set["text"], a.l.libs = "Mine", []string{"podcasts"} })
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "", done, done)
	if a.l.is("text") != "Mine" || a.l.is("byName") != false || a.l.has() != "podcasts" {
		t.Error("what the owner changed was changed back", a.l.set, a.l.has())
	}
	if asks := did[bool](t)(a.m.AsksPopcan(t.Context(), "demo")); !asks {
		t.Error("its people depend on Popcan")
	}
}

func TestEverybodyIsOpenedByARoundOfTheirOwn(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	visit := func(person string) (serverapps.Entry, error) {
		return a.m.OpenByRound(t.Context(), "demo", serverapps.Visit{Person: person, Session: "s", Address: "http://localhost:8101"})
	}
	if _, err := visit(""); !errors.Is(err, serverapps.ErrNoSignIn) {
		t.Error("before it is set up", err)
	}
	a.arrange(true)
	a.p.names["ben"] = "ben"
	for person, want := range map[string]string{"": "u1", "ben": "u2"} {
		e := did[serverapps.Entry](t)(visit(person))
		if !slices.Contains(e.Cookies, "sid=popcan-"+want+"; Path=/auth") || e.Store["session"] != "t-"+want {
			t.Errorf("%q: %+v", person, e)
		}
	}
	a.member("anna", "anna", "typed later")
	if _, err := visit("anna"); !errors.Is(err, serverapps.ErrNoSignIn) {
		t.Error("somebody whose account is not joined", err)
	}
	if s := a.now(); !slices.Equal(s.NotJoined, []string{"anna"}) {
		t.Errorf("%+v", s)
	}
	a.p.fail = oidc.ErrClosed
	if _, err := visit("ben"); !errors.Is(err, oidc.ErrClosed) {
		t.Error("somebody without the right", err)
	}
}

func TestPopcanLooksAtAnAppAsItsOwnerWithoutASessionOfItsOwn(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	a.arrange(true)
	a.p.mu.Lock()
	a.p.sessions = map[string]bool{"s": true}
	a.p.mu.Unlock()
	if instead, err := a.m.LooksIn(t.Context(), "demo"); err != nil || instead {
		t.Error("the look went by the password", instead, err)
	}
	for _, v := range []serverapps.Visit{{}, {Once: true}, {Person: "anna", Once: true}} {
		v.Address = demoAt
		if e, err := a.m.Enter(t.Context(), "demo", v); !errors.Is(err, serverapps.ErrNoSignIn) || len(e.Cookies) != 0 {
			t.Errorf("somebody from outside without a session got in: %+v %v", e, err)
		}
	}
	if e, err := a.m.OpenByRound(t.Context(), "demo", serverapps.Visit{Session: "setup", Address: demoAt}); !errors.Is(err, oidc.ErrClosed) || len(e.Cookies) != 0 {
		t.Errorf("a made-up session got in: %+v %v", e, err)
	}
}

func TestAccountsPopcanKnowsAreJoinedTheFirstTimeAlone(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	a.l.change(func() {
		a.l.open = false
		a.l.add("owner", "mine", "")
		a.l.add("anna", "of anna", "")
	})
	did[serverapps.ServerAppSignIn](t)(a.m.ChangeSignIn(t.Context(), "demo", "s", serverapps.ServerAppSignInChange{Login: "owner", Password: "mine"}))
	a.member("anna", "anna", "of anna")
	a.member("carl", "carl", "wrong")
	a.arrange(false)
	good := map[string]bool{}
	for _, l := range did[[]db.PeopleLogin](t)(a.st.Q.PersonLoginsOfApp(t.Context(), "demo")) {
		good[l.Person] = l.GoodAt > 0
	}
	if !good["anna"] || good["carl"] || len(a.l.accounts) != 2 || a.l.accounts[1].sub != "sub-anna" {
		t.Errorf("%v %+v", good, a.l.accounts[1])
	}
	a.is(serverapps.OneSignInOn, "")
	a.member("dora", "dora", "later")
	before := a.l.times("POST /login")
	a.arrange(false)
	if n := a.l.times("POST /login") - before; n > 3 {
		t.Errorf("a later time signed in %d times", n)
	}
	if s := a.now(); !slices.Equal(s.NotJoined, []string{"carl", "dora"}) {
		t.Errorf("%+v", s)
	}
}

func TestAnAppInUseMakesNoAccount(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn+firstSettings)
	a.arrange(false)
	a.is(serverapps.OneSignInWaits, serverapps.CodeOneAccount, wanted, wanted)
	if a.l.times("POST /signup") != 0 {
		t.Error("an account was made in an app that is used already")
	}
	a.l.change(func() { a.l.open = false; a.l.add("me", "mine", "") })
	a.p.names[""] = "me"
	did[serverapps.ServerAppSignIn](t)(a.m.ChangeSignIn(t.Context(), "demo", "s", serverapps.ServerAppSignInChange{Login: "me", Password: "wrong"}))
	a.arrange(false)
	a.is(serverapps.OneSignInWaits, serverapps.CodeOneAccount, wanted, wanted)
	did[serverapps.ServerAppSignIn](t)(a.m.ChangeSignIn(t.Context(), "demo", "s", serverapps.ServerAppSignInChange{Login: "me", Password: "mine"}))
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "", done, done)
}

func TestWhatTheOwnerHasStays(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn+firstSettings)
	a.l.change(func() {
		a.l.set, a.l.libs = map[string]any{"openid": true, "issuer": "https://mine.example"}, []string{"Mine"}
	})
	a.arrange(true)
	a.is(serverapps.OneSignInOwn, "", yours, yours)
	if a.l.is("issuer") != "https://mine.example" || a.l.has() != "Mine" || a.l.times("PATCH /settings") != 0 {
		t.Error(a.l.set, a.l.has())
	}
	if asks := did[bool](t)(a.m.AsksPopcan(t.Context(), "demo")); asks {
		t.Error("nobody depends on Popcan")
	}
}

func TestASignInTheOwnerSwitchedOffStaysOff(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	a.arrange(true)
	a.l.change(func() { a.l.set["openid"] = false })
	a.address = "http://192.0.2.9:8101"
	for range 2 {
		a.arrange(false)
		a.is(serverapps.OneSignInOwn, "")
		a.isOpen(false)
	}
	if a.l.is("openid") != false {
		t.Error("it is on again")
	}
	did[int64](t)(a.st.Q.ServerAppSignInAnew(t.Context(), db.ServerAppSignInAnewParams{App: "demo", Now: 5}))
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "")
}

func TestAnotherAddressIsToldToTheApp(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	a.arrange(true)
	a.address = "https://demo.example.com"
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "")
	if a.l.is("ask") != "https://demo.example.com/.popcan/signin" || len(a.l.accounts) != 1 {
		t.Error(a.l.set)
	}
}

func TestAnAppWithoutAnAddressGetsItsSettings(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn+firstSettings+linked)
	a.address = ""
	a.arrange(true)
	a.is(serverapps.OneSignInWaits, serverapps.CodeOneAddress, done, done, wanted)
	if a.l.has() != "books podcasts" || a.l.is("openid") != nil {
		t.Error(a.l.has(), a.l.set)
	}
	if err := a.m.Seen(t.Context(), "demo", demoAt); err != nil {
		t.Fatal(err)
	}
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "", done, done, done)
	if a.l.link != demoAt || a.l.has() != "books podcasts" {
		t.Error(a.l.link, a.l.has())
	}
}

func TestTheDoorStaysShutUntilAllWorked(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		wrong func(a *arranged)
		right func(a *arranged)
		code  string
		step  serverapps.Step
	}{
		"somebody else": {
			func(a *arranged) { a.l.add("other", "x", ""); a.l.wrong = true }, func(a *arranged) { a.l.wrong = false }, serverapps.CodeOneWho, serverapps.StepSignIn,
		},
		"a fault of the app": {
			func(a *arranged) { a.l.fails["PATCH /settings"] = true }, func(a *arranged) { delete(a.l.fails, "PATCH /settings") }, serverapps.CodeOneRefused, serverapps.StepSignIn,
		},
		"a refusal of Popcan": {
			func(a *arranged) { a.p.fail = oidc.ErrBack }, func(a *arranged) { a.p.fail = nil }, serverapps.CodeOneAsks, serverapps.StepSignIn,
		},
	} {
		a := arranges(t, oneSignIn+firstSettings)
		a.arrange(true)
		did[int64](t)(a.st.Q.ServerAppSignInAnew(t.Context(), db.ServerAppSignInAnewParams{App: "demo", Now: 5}))
		if err := a.st.Q.PersonAppPut(t.Context(), db.PersonAppPutParams{Person: a.somebody("eva"), App: "demo"}); err != nil {
			t.Fatal(err)
		}
		a.l.change(func() { x.wrong(a) })
		for range 2 {
			a.refused(serverapps.StepSettings)
		}
		a.is(serverapps.OneSignInFails, x.code, done, done)
		a.isOpen(false)
		if s := a.now(); s.Step != x.step || !s.Members {
			t.Errorf("%s: %+v", name, s)
		}
		if _, err := a.m.OpenByRound(t.Context(), "demo", serverapps.Visit{Session: "s", Address: demoAt}); !errors.Is(err, serverapps.ErrNoSignIn) {
			t.Error(name, err)
		}
		a.l.change(func() { x.right(a) })
		a.arrange(false)
		a.is(serverapps.OneSignInOn, "", done, done)
		a.isOpen(true)
	}
}

func (r *rig) somebody(id string) string {
	r.t.Helper()
	if _, err := r.st.DB.ExecContext(r.t.Context(), "INSERT INTO people (id, name, webauthn_id, created_at) VALUES (?, ?, ?, 1)", id, id, id); err != nil {
		r.t.Fatal(err)
	}
	return id
}

func TestAFailureAfterThePeopleKeepsTheDoorShut(t *testing.T) {
	t.Parallel()
	a := arranges(t, strings.Replace(oneSignIn, `status: 200, body: '{"byName":false`, `status: 204, body: '{"byName":false`, 1))
	a.refused(serverapps.StepSettings)
	a.is(serverapps.OneSignInFails, serverapps.CodeOneRefused)
	a.isOpen(false)
	if s := a.now(); s.Step != serverapps.StepPeople {
		t.Errorf("%+v", s)
	}
}

func TestAnArrangementThatIsCutShortGoesOn(t *testing.T) {
	t.Parallel()
	for _, later := range []bool{false, true} {
		for _, at := range []struct {
			step serverapps.Step
			when string
		}{
			{serverapps.StepAccount, "during"},
			{serverapps.StepSignIn, "during"},
			{serverapps.StepPeople, "during"},
			{serverapps.StepSettings, "during"},
			{serverapps.StepSettings, "set books"},
			{serverapps.StepSettings, "set podcasts"},
		} {
			a := arranges(t, oneSignIn+firstSettings)
			if later {
				a.arrange(true)
				did[int64](t)(a.st.Q.ServerAppSettingsRestored(t.Context(), db.ServerAppSettingsRestoredParams{App: "demo"}))
				a.l.change(func() { a.l.libs = nil })
			}
			ctx, cut := context.WithCancel(t.Context())
			a.m.Hook(func(step serverapps.Step, when string) {
				if step == at.step && when == at.when {
					cut()
				}
			})
			step, err := a.m.ArrangeFrom(ctx, "demo", serverapps.StepAccount, !later)
			if !errors.Is(err, context.Canceled) || step != at.step {
				t.Fatalf("%v: %s %v", at, step, err)
			}
			if at.step == serverapps.StepSignIn {
				a.l.change(func() { a.l.set["openid"] = false })
			}
			if s := a.now(); s.State == serverapps.OneSignInFails {
				t.Errorf("%v: a stop of Popcan counts as a failure: %+v", at, s)
			}
			a.server()
			a.asksHere()
			if step, err := a.m.ArrangeFrom(t.Context(), "demo", at.step, !later); err != nil {
				t.Fatalf("%v: %s %v", at, step, err)
			}
			a.is(serverapps.OneSignInOn, "", done, done)
			a.isOpen(true)
			if a.l.has() != "books podcasts" || len(a.l.accounts) != 1 || a.l.times("POST /signup") != 1 {
				t.Errorf("%v: %s, %d accounts", at, a.l.has(), len(a.l.accounts))
			}
		}
	}
}

func TestAnArrangementGoesOnWhenThePacksAreThereAgain(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn+firstSettings)
	ctx, cut := context.WithCancel(t.Context())
	a.m.Hook(func(_ serverapps.Step, when string) {
		if when == "set books" {
			cut()
		}
	})
	if _, err := a.m.ArrangeFrom(ctx, "demo", serverapps.StepAccount, true); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	had, packs := a.now(), a.packs
	a.packs = []shelf.Packed{}
	a.server()
	a.asksHere()
	for _, from := range []serverapps.Step{serverapps.StepSignIn, serverapps.StepPeople, serverapps.StepSettings} {
		if step, err := a.m.ArrangeFrom(t.Context(), "demo", from, true); err == nil || step != from {
			t.Errorf("without its pack: %s %v", step, err)
		}
	}
	if s := a.now(); s.State != had.State || s.Code != had.Code {
		t.Errorf("%+v became %+v", had, s)
	}
	a.packs = packs
	a.server()
	a.asksHere()
	if step, err := a.m.ArrangeFrom(t.Context(), "demo", serverapps.StepSettings, true); err != nil {
		t.Fatal(step, err)
	}
	a.is(serverapps.OneSignInOn, "", done, done)
}

func TestASettingThatFailsIsTriedAloneAgain(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn+firstSettings)
	a.l.fails["POST /libs"] = true
	a.refused(serverapps.StepSettings)
	a.is(serverapps.OneSignInOn, "", failed, failed)
	a.isOpen(true)
	row := did[db.ServerAppSignIn](t)(a.st.Q.ServerAppSignInGet(t.Context(), "demo"))
	changes := a.l.times("PATCH /settings")
	a.refused(serverapps.StepSettings)
	again := did[db.ServerAppSignIn](t)(a.st.Q.ServerAppSignInGet(t.Context(), "demo"))
	if row.Tries != 1 || again.Tries != 2 || a.l.times("PATCH /settings") != changes {
		t.Error("the sign-in was set up again", row.Tries, again.Tries)
	}
	a.l.change(func() { delete(a.l.fails, "POST /libs") })
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "", done, done)
}

func TestASettingIsNotAskedForAnAppThatDoesNotSay(t *testing.T) {
	t.Parallel()
	a := arranges(t, firstSettings)
	a.l.fails["GET /libs"] = true
	a.refused(serverapps.StepSettings)
	a.is("", "", wanted, wanted)
	a.l.change(func() { delete(a.l.fails, "GET /libs") })
	a.arrange(false)
	a.is("", "", done, done)
	if s := a.now(); s.Way != "" || a.l.times("GET /auth/openid") != 0 {
		t.Errorf("%+v", s)
	}
}

func TestACopyFromBeforeTheFirstTimeMakesItTheFirstAgain(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn+firstSettings)
	before := a.clock().Unix()
	a.advance(time.Hour)
	a.arrange(true)
	owner := a.l.accounts[0]
	ends := a.p.ends
	a.l.change(func() { a.l.set, a.l.libs, owner.sub = map[string]any{}, nil, "" })
	if err := a.m.ArrangementRestored(t.Context(), "demo", before); err != nil {
		t.Fatal(err)
	}
	a.isOpenOff()
	if a.p.ends != ends+1 {
		t.Error("codes of before still count")
	}
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "", done, done)
	after := a.clock().Unix()
	if err := a.m.ArrangementRestored(t.Context(), "demo", after); err != nil {
		t.Fatal(err)
	}
	a.isOpen(false)
	a.l.change(func() { a.l.set["text"] = "Mine" })
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "", done, done)
	if a.l.is("text") != "Mine" || a.l.has() != "books podcasts" {
		t.Error("a copy from after it was taken for a new app", a.l.set, a.l.has())
	}
}

func (a *arranged) isOpenOff() {
	a.t.Helper()
	if p, err := a.m.SignInOf(a.t.Context(), "demo"); !errors.Is(err, oidc.ErrOff) {
		a.t.Fatalf("%+v %v", p, err)
	}
}

func TestAnAppOnAnotherServerIsLeftWithItsPassword(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn+firstSettings)
	if _, err := a.st.DB.ExecContext(t.Context(), "UPDATE server_apps SET machine = 'm_far' WHERE id = 'demo'"); err != nil {
		t.Fatal(err)
	}
	a.arrange(true)
	a.is(serverapps.OneSignInElsewhere, "", done, done)
	if a.l.is("openid") != nil {
		t.Error(a.l.set)
	}
}

func TestAnAppThatSendsPeopleElsewhereDoesNotPass(t *testing.T) {
	t.Parallel()
	a := arranges(t, strings.Replace(oneSignIn, `"ask":"{address}/.popcan/signin","secret":"{secret}","byName"`, `"ask":"http://192.0.2.77:8101/.popcan/signin","secret":"{secret}","byName"`, 1))
	a.refused(serverapps.StepSettings)
	a.is(serverapps.OneSignInFails, serverapps.CodeOneAsks)
	if len(a.p.froms) != 0 {
		t.Error("Popcan answered at an address of somebody else")
	}
}

func TestANewAppIsSetUpByItself(t *testing.T) {
	t.Parallel()
	a := arrangesWith(t, oneSignIn+firstSettings)
	rests := func() bool { return len(did[[]db.ServerJob](t)(a.st.Q.ServerJobsRunning(t.Context()))) == 0 }
	a.until("the arrangement", func() bool {
		s := a.now()
		return s.State == serverapps.OneSignInOn && len(s.Settings) == 2 && s.Settings[1].State == done
	})
	a.until("its end", rests)
	asked := a.l.times("PATCH /settings")
	for range 3 {
		a.m.FollowArrangements(t.Context())
	}
	if !rests() || a.l.times("PATCH /settings") != asked {
		t.Error("it was set up again without a reason")
	}
	a.good(did[serverapps.ServerJob](t)(a.m.Arrange(t.Context(), "demo", serverapps.ServerAppArrange{}, owner)).ID)
	a.is(serverapps.OneSignInOn, "", done, done)
	a.isOpen(true)
	if a.l.has() != "books podcasts" || len(a.l.accounts) != 1 {
		t.Error(a.l.has(), a.l.accounts)
	}
}
