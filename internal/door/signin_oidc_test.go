package door_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/store"
)

type asking struct {
	app string
	who oidc.Who
	q   oidc.Asked
}

// provider answers what the test says and notes who asked.
type provider struct {
	oidc.Service
	mu   sync.Mutex
	got  []asking
	seen []string
	err  error
}

func (p *provider) Answer(_ context.Context, app string, w oidc.Who, q oidc.Asked) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.got = append(p.got, asking{app, w, q})
	return q.At + "/callback?code=x", p.err
}

func (p *provider) asked() []asking {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.got)
}

func (p *provider) saw() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.seen)
}

// oneSignIn is h with a provider. An empty panel is the one at home.
func (h *house) oneSignIn(panel string) *provider {
	p := &provider{}
	h.stored.Frames = func(_ context.Context, app string) bool { return app == "notes" }
	if panel != "" {
		h.panel = panel
	}
	h.door = door.New(door.Options{
		Q: h.store.Q, Names: h.stored, Ports: h.stored, Apps: h.stored, Rights: h.stored, Dialer: h.dialer, Now: h.now, Log: store.NopLogger(), OneSignIn: p,
		Seen: func(_ context.Context, app, address string) {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.seen = append(p.seen, app+" "+address)
		},
		Panel: func(context.Context) string { return panel }, PanelPort: func(context.Context) int { return 8080 }, On: func(context.Context) bool { return true },
	})
	h.at = h.serve(door.Serve)
	return p
}

const (
	thePanel = "https://panel.apps.example"
	question = "/.popcan/signin?client_id=notes&state=a%26b"
)

func TestTheQuestionIsAnsweredAtTheAppsAddress(t *testing.T) {
	t.Parallel()
	h := build(t)
	p := h.oneSignIn(thePanel)
	owner, anna := door.Visitor{Session: h.owner}, h.anna()
	for _, who := range []door.Visitor{owner, anna} {
		a := h.ask(http.MethodGet, notes, question, h.in(who, "notes"), page)
		if a.StatusCode != http.StatusSeeOther || a.Header.Get("Location") != "https://"+notes+"/callback?code=x" || a.Header.Get("Cache-Control") != "no-store" || a.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Fatal(a.StatusCode, a.Header, a.body)
		}
		all := p.asked()
		got := all[len(all)-1]
		if got.app != "notes" || got.who != (oidc.Who{Person: who.Person, Session: who.Session}) || got.q.From != oidc.Browser || got.q.At != "https://"+notes || got.q.Query.Get("state") != "a&b" {
			t.Errorf("%+v", got)
		}
	}
	if h.reached() != 0 {
		t.Error("the app got the question itself")
	}
}

func TestWhoGetsNoAnswer(t *testing.T) {
	t.Parallel()
	h := build(t)
	p := h.oneSignIn(thePanel)
	mine := h.in(door.Visitor{Session: h.owner}, "notes")
	a := h.ask(http.MethodGet, notes, question, page)
	if a.StatusCode != http.StatusSeeOther || !strings.HasPrefix(a.Header.Get("Location"), thePanel+"/open/notes?n=") {
		t.Error("somebody without a session", a.StatusCode, a.Header)
	}
	nonce := theNonce + "=" + a.cookie(theNonce).Value
	hash := strings.TrimPrefix(a.Header.Get("Location"), thePanel+"/open/notes?n=")
	if b := h.ask(http.MethodGet, notes, h.code(door.Visitor{Session: h.owner}, "notes", hash), "Cookie: "+nonce); b.leads(t) != "https://"+notes+question {
		t.Error("the way in does not come back to the question", b.leads(t))
	}
	for what, c := range map[string]struct {
		method string
		heads  []string
		want   int
	}{
		"a script":  {http.MethodGet, []string{mine, "Sec-Fetch-Mode: cors"}, http.StatusForbidden},
		"a picture": {http.MethodGet, []string{mine}, http.StatusForbidden},
		"a form":    {http.MethodPost, []string{mine, page}, http.StatusMethodNotAllowed},
		"a head":    {http.MethodHead, []string{mine, page}, http.StatusMethodNotAllowed},
		"nobody":    {http.MethodGet, nil, http.StatusUnauthorized},
	} {
		if b := h.ask(c.method, notes, question, c.heads...); b.StatusCode != c.want {
			t.Error(what, b.StatusCode)
		}
	}
	if b := h.ask(http.MethodGet, notes, "/.popcan/signin?a=%zz", mine, page); b.StatusCode != http.StatusBadRequest {
		t.Error("a question that cannot be read", b.StatusCode)
	}
	hers := h.in(h.anna(), "notes")
	_, err := h.store.DB.ExecContext(t.Context(), "DELETE FROM people_apps")
	h.must(err)
	if b := h.ask(http.MethodGet, notes, question, hers, page); b.StatusCode != http.StatusForbidden || !strings.Contains(b.body, "not open to you") {
		t.Error("a right that is gone", b.StatusCode)
	}
	h.state("notes", "stopped")
	if b := h.ask(http.MethodGet, notes, question, mine, page); b.StatusCode != http.StatusServiceUnavailable {
		t.Error("an app that is stopped", b.StatusCode)
	}
	if got := p.asked(); len(got) != 0 {
		t.Error(got)
	}
}

func TestEveryErrorHasItsPage(t *testing.T) {
	t.Parallel()
	h := build(t)
	p := h.oneSignIn(thePanel)
	owner, anna := h.in(door.Visitor{Session: h.owner}, "notes"), h.in(h.anna(), "notes")
	const password = `href="/login?autoLaunch=0">Use the password</a>`
	form := func(err error) error { return &oidc.Refused{Err: err, Form: "/login?autoLaunch=0"} }
	for what, c := range map[string]struct {
		err           error
		status        int
		owner, member string
		form          bool
	}{
		"no question": {oidc.ErrAsk, 400, "Notes asked for something else", "Notes asked for something else", false},
		"way back":    {oidc.ErrBack, 400, "Notes wants you to go somewhere else", "Notes wants you to go somewhere else", false},
		"closed":      {oidc.ErrClosed, 403, "not open to you", "not open to you", false},
		"circle":      {form(oidc.ErrCircle), 403, "Notes did not take the sign-in", "Notes did not take the sign-in", true},
		"off":         {form(oidc.ErrOff), 503, "Notes cannot sign you in now", "Notes cannot be opened now", true},
		"never on":    {oidc.ErrOff, 503, "Notes cannot sign you in now", "Notes cannot be opened now", false},
		"elsewhere":   {&oidc.Refused{Err: oidc.ErrCircle, Form: "//evil.example"}, 403, "did not take", "did not take", false},
		"not joined":  {oidc.ErrNotJoined, 403, `href="` + thePanel + `/open/notes" target="_blank"`, "Open Notes from the panel", false},
		"broken":      {errors.New("a secret of the database"), 503, "Not available right now", "Not available right now", false},
	} {
		p.mu.Lock()
		p.err = c.err
		p.mu.Unlock()
		for who, says := range map[string]string{owner: c.owner, anna: c.member} {
			a := h.ask(http.MethodGet, notes, question, who, page, "Sec-Fetch-Dest: iframe")
			if a.StatusCode != c.status || !strings.Contains(a.body, says) || a.Header.Get("Location") != "" || a.Header.Get("Cache-Control") != "no-store" {
				t.Errorf("%s: %d %s", what, a.StatusCode, a.body)
			}
			if strings.Contains(a.body, password) != (c.form && who == owner) {
				t.Errorf("%s: the way with the password for the owner alone\n%s", what, a.body)
			}
			if policy := a.Header.Get("Content-Security-Policy"); !strings.HasSuffix(policy, "frame-ancestors 'self' "+thePanel) || strings.Contains(a.body, "evil.example") || strings.Contains(a.body, "secret of") || strings.Contains(a.body, "ZgotmplZ") {
				t.Errorf("%s: %s\n%s", what, policy, a.body)
			}
		}
	}
}

func TestEachAddressIsAskedAt(t *testing.T) {
	t.Parallel()
	h := atHome(t)
	p := h.oneSignIn("")
	for _, host := range []string{homeHost, "localhost"} {
		b := h.browser()
		at := "http://" + host + ":8101"
		first := b.ask(http.MethodGet, at+question, accepts)
		hash, ok := strings.CutPrefix(first.Header.Get("Location"), "http://"+host+":8080/open/notes?n=")
		if !ok {
			t.Fatal(first.StatusCode, first.Header)
		}
		to, err := h.door.Enter(t.Context(), door.Visitor{Session: h.owner}, "notes", hash)
		h.must(err)
		u, err := url.Parse(to)
		h.must(err)
		if a := b.ask(http.MethodGet, at+u.RequestURI()); a.leads(t) != at+question {
			t.Fatal(a.leads(t))
		}
		a := b.ask(http.MethodGet, at+question, accepts)
		all := p.asked()
		if a.Header.Get("Location") != at+"/callback?code=x" || all[len(all)-1].q.At != at {
			t.Error(host, a.StatusCode, a.Header)
		}
	}
	if want := []string{"notes http://" + homeHost + ":8101", "notes http://localhost:8101"}; !slices.Equal(p.saw(), want) {
		t.Error(p.saw())
	}
}

func TestOnlyTheOwnersSessionSaysWhereAnAppOpens(t *testing.T) {
	t.Parallel()
	h := atHome(t)
	p := h.oneSignIn("")
	guest := h.browser()
	guest.ask(http.MethodGet, "http://evil.local:8101/", accepts)
	guest.ask(http.MethodGet, "http://evil.local:8101/api/x", accepts)
	guest.ask(http.MethodGet, "http://evil.local:8101/", accepts, "Cookie: popcan_door_notes=made-up")
	guest.ask(http.MethodGet, "http://evil.local:8101/.popcan/out", accepts)
	if got := p.saw(); len(got) != 0 {
		t.Fatal("a guest said where an app is", got)
	}

	mine := h.browser()
	hash := mine.begin("notes", notesAt)
	mine.end("notes", notesAt, hash)
	mine.ask(http.MethodGet, notesAt+"/x.js")
	if got := p.saw(); len(got) != 0 {
		t.Error("a part of a page counts", got)
	}
	mine.ask(http.MethodGet, notesAt+"/", accepts)
	if got := p.saw(); !slices.Equal(got, []string{"notes " + notesAt}) {
		t.Error(got)
	}

	hers, anna := h.browser(), h.anna()
	hash = hers.begin("notes", notesAt)
	to, err := h.door.Enter(t.Context(), anna, "notes", hash)
	h.must(err)
	hers.ask(http.MethodGet, to)
	if a := hers.ask(http.MethodGet, notesAt+"/", accepts); a.StatusCode != http.StatusOK {
		t.Fatal(a.StatusCode)
	}
	hers.ask(http.MethodGet, notesAt+question, accepts)
	if got := p.saw(); len(got) != 1 {
		t.Error("a member said where an app is", got)
	}
	_, err = h.store.DB.ExecContext(t.Context(), "DELETE FROM sessions")
	h.must(err)
	mine.ask(http.MethodGet, notesAt+"/", accepts)
	if got := p.saw(); len(got) != 1 {
		t.Error("a session that ended", got)
	}
}

func TestTheWayByALinkEmptiesTheStorageForSomebodyElse(t *testing.T) {
	t.Parallel()
	named, home := build(t), atHome(t)
	for what, enter := range map[string]func(door.Visitor) answer{
		"a name": func(v door.Visitor) answer {
			nonce, hash := named.begin(notes, "/deep")
			return named.ask(http.MethodGet, notes, named.code(v, "notes", hash), "Cookie: "+nonce)
		},
		"a port": func(v door.Visitor) answer {
			b := home.browser()
			to, err := home.door.Enter(t.Context(), v, "notes", b.begin("notes", notesAt))
			home.must(err)
			return b.ask(http.MethodGet, to)
		},
	} {
		h := named
		if what == "a port" {
			h = home
		}
		anna, owner := h.anna(), door.Visitor{Session: h.owner}
		first, again, hers := enter(owner), enter(owner), enter(anna)
		_, one, store := first.given(t)
		_, two, _ := again.given(t)
		_, three, _ := hers.given(t)
		if one == "" || one != two || one == three || len(store) != 0 {
			t.Errorf("%s: %q %q %q %v", what, one, two, three, store)
		}
		if !strings.Contains(hers.body, "localStorage.getItem(who) !== give.who") || !strings.Contains(hers.body, "localStorage.clear()") || !strings.Contains(hers.Header.Get("Content-Security-Policy"), "script-src 'sha256-") {
			t.Error(what, hers.Header, hers.body)
		}
		if gone := hers.Header.Get("Clear-Site-Data") != ""; gone != (what == "a name") {
			t.Error(what, hers.Header)
		}
	}
}

func TestSignedOutOfAnApp(t *testing.T) {
	t.Parallel()
	h := build(t)
	p := h.oneSignIn(thePanel)
	mine := h.in(door.Visitor{Session: h.owner}, "notes")
	const path = "/.popcan/out?post_logout_redirect_uri=https%3A%2F%2Fevil.example&state=x"
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		a := h.ask(method, notes, path, mine, page, "Origin: https://evil.example")
		if a.StatusCode != http.StatusOK || !strings.Contains(a.body, "<h1>You are signed out of Notes</h1>") || !strings.Contains(a.body, `href="/">Open Notes again</a>`) || !strings.Contains(a.body, `href="`+thePanel+`/" target="_top">To the panel</a>`) {
			t.Error(a.StatusCode, a.body)
		}
		if strings.Contains(a.body, "evil.example") || a.Header.Get("Location") != "" || len(a.Cookies()) != 0 || a.Header.Get("Clear-Site-Data") != "" || !strings.HasSuffix(a.Header.Get("Content-Security-Policy"), "frame-ancestors 'self' "+thePanel) {
			t.Error(a.Header, a.body)
		}
	}
	if a := h.ask(http.MethodGet, notes, "/", mine, page); a.StatusCode != http.StatusOK || a.body != "the app" {
		t.Error("it ended the session of the door", a.StatusCode)
	}
	if a := h.ask(http.MethodGet, notes, path, page); a.StatusCode != http.StatusOK || strings.Contains(a.body, "Notes") {
		t.Error("a stranger reads the name of the app", a.body)
	}
	if a := h.ask(http.MethodPut, notes, path, mine); a.StatusCode != http.StatusMethodNotAllowed {
		t.Error(a.StatusCode)
	}
	if len(p.asked()) != 0 {
		t.Error(p.asked())
	}
}
