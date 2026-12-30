package serverapps_test

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
	"github.com/popcan-app/popcan/internal/store/db"
)

// site is an app with accounts, whose sessions are named after them.
type site struct {
	mu    sync.Mutex
	users map[string]string
	open  bool
	tells bool
	hangs bool
	// loads answers like an app that is not up yet.
	loads bool
	asked []string
}

func (s *site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, password := r.FormValue("user"), r.FormValue("password")
	s.asked = append(s.asked, r.Method+" "+r.URL.Path+" "+user+" "+r.Header.Get("User-Agent")+" "+r.Header.Get("X-Forwarded-For"))
	switch {
	case s.loads:
		w.WriteHeader(http.StatusServiceUnavailable)
	case r.URL.Path == "/me":
		if r.Header.Get("Cookie") == "sid=of-owner" {
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	case r.URL.Path == "/signup" && s.open:
		s.users[user], s.open = password, false
		if s.hangs {
			s.hangs = false
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(http.StatusCreated)
	case r.URL.Path == "/login" && s.users[user] != "" && s.users[user] == password:
		w.Header().Set("Set-Cookie", "sid=of-"+user)
		if s.tells {
			w.Header().Set("Set-Cookie", "remember="+url.QueryEscape(user+":"+password))
		}
		w.WriteHeader(http.StatusSeeOther)
		_, _ = io.WriteString(w, "token=t-"+user)
	default:
		w.WriteHeader(http.StatusForbidden)
	}
}

func (s *site) times(what string) (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.asked {
		if strings.HasPrefix(a, what) {
			n++
		}
	}
	return n
}

func (r *rig) enters(v serverapps.Visit) serverapps.Entry {
	r.t.Helper()
	v.Address = demoAt
	return did[serverapps.Entry](r.t)(r.m.Enter(r.t.Context(), "demo", v))
}

func (r *rig) member(person, login, password string) {
	r.t.Helper()
	id := did[string](r.t)(r.stash.Put(r.t.Context(), "", secrets.Secret{Kind: secrets.KindPassword, Name: login, Username: login, Value: password, Private: true}))
	if _, err := r.st.DB.ExecContext(r.t.Context(), "INSERT INTO people (id, name, webauthn_id, created_at) VALUES (?, ?, ?, 1)", person, person, person); err != nil {
		r.t.Fatal(err)
	}
	if err := r.st.Q.PersonLoginPut(r.t.Context(), db.PersonLoginPutParams{Person: person, App: "demo", Login: login, Secret: id}); err != nil {
		r.t.Fatal(err)
	}
}

func TestTheOwnerAndAMemberGetSessionsOfTheirOwn(t *testing.T) {
	t.Parallel()
	s := &site{users: map[string]string{"anna": "of anna"}}
	r := demo(t, s.ServeHTTP)
	r.installDemo(false)
	if !r.m.Frames(t.Context(), "demo") {
		t.Error("the app opens in no frame")
	}
	made := did[[]db.ServerAppSecret](t)(r.st.Q.ServerAppSecrets(t.Context(), "demo"))
	s.mu.Lock()
	s.users["owner"] = did[string](t)(r.stash.Value(t.Context(), made[0].Secret, "test"))
	s.mu.Unlock()
	e := r.enters(serverapps.Visit{Session: "a", Once: true, Agent: "Firefox", Client: "192.0.2.9"})
	if !slices.Equal(e.Cookies, []string{"sid=of-owner; Path=/"}) || e.Store["session"] != "owner t-owner admin" {
		t.Errorf("%+v", e)
	}
	if s.times("POST /login owner Firefox 192.0.2.9") != 1 {
		t.Error(s.asked)
	}
	before := s.times("POST /login")
	if e := r.enters(serverapps.Visit{Session: "a", Once: true, Cookie: "sid=of-owner"}); len(e.Cookies) != 0 || s.times("POST /login") != before {
		t.Errorf("a session that lives was made anew: %+v", e)
	}
	if e := r.enters(serverapps.Visit{Session: "a", Once: true, Cookie: "sid=ended"}); len(e.Cookies) != 1 {
		t.Errorf("a session that ended was not made anew: %+v", e)
	}
	if _, err := r.m.Enter(t.Context(), "demo", serverapps.Visit{Person: "ben", Session: "b", Address: demoAt}); !errors.Is(err, serverapps.ErrNoSignIn) {
		t.Error("somebody without an account", err)
	}
	r.member("anna", "anna", "of anna")
	if e := r.enters(serverapps.Visit{Person: "anna", Session: "b"}); !slices.Equal(e.Cookies, []string{"sid=of-anna; Path=/"}) || e.Store["session"] != "anna t-anna regular" {
		t.Errorf("%+v", e)
	}
}

func TestTheOwnerTakesAnAppNobodyHas(t *testing.T) {
	t.Parallel()
	for name, hangs := range map[string]bool{"an answer": false, "an account without an answer": true} {
		s := &site{users: map[string]string{}, open: true, hangs: hangs}
		r := demoOf(t, shelftest.Signup(t), s.ServeHTTP)
		r.installDemo(false)
		if _, err := r.m.Enter(t.Context(), "demo", serverapps.Visit{Person: "ben", Session: "b", Address: demoAt}); !errors.Is(err, serverapps.ErrNoSignIn) || s.times("POST /signup") != 0 {
			t.Error(name, "a member took it", err)
		}
		if e := r.enters(serverapps.Visit{Session: "a", Once: true}); len(e.Cookies) != 1 {
			t.Errorf("%s: %+v", name, e)
		}
		r.enters(serverapps.Visit{Session: "a", Once: true})
		if s.times("POST /signup") != 1 {
			t.Error(name, s.asked)
		}
	}
}

func TestTheOwnerIsNotSignedInUnasked(t *testing.T) {
	t.Parallel()
	s := &site{users: map[string]string{}, open: true}
	r := demoOf(t, shelftest.Signup(t), s.ServeHTTP)
	r.installDemo(false)
	unasked := serverapps.Visit{Session: "a", Address: demoAt}
	if _, err := r.m.Enter(t.Context(), "demo", unasked); !errors.Is(err, serverapps.ErrNoSignIn) || len(s.asked) != 0 || r.stash.Len() != 0 {
		t.Error("an account was made unasked", err, s.asked)
	}
	r.enters(serverapps.Visit{Session: "a", Once: true})
	if _, err := r.m.Enter(t.Context(), "demo", unasked); !errors.Is(err, serverapps.ErrNoSignIn) || r.signIn("a").Last != "" {
		t.Error("yes for once was taken for every time", err)
	}
	yes := true
	r.change(serverapps.ServerAppSignInChange{Always: &yes})
	r.enters(unasked)
	first := r.signIn("a").At
	r.enters(unasked)
	if again := r.signIn("a").At; again <= first {
		t.Error("two openings within a second look like one", first, again)
	}
}

func TestAnAppSomebodyHasIsLeftAlone(t *testing.T) {
	t.Parallel()
	s := &site{users: map[string]string{"me": "mine"}}
	r := demoOf(t, shelftest.Signup(t), s.ServeHTTP)
	r.installDemo(false)
	for range 2 {
		r.server()
		r.serve()
		if _, err := r.m.Enter(t.Context(), "demo", serverapps.Visit{Session: "a", Once: true, Address: demoAt}); !errors.Is(err, serverapps.ErrNoSignIn) {
			t.Error(err)
		}
	}
	if left := did[[]db.ServerAppSecret](t)(r.st.Q.ServerAppSecrets(t.Context(), "demo")); len(left) != 0 || s.times("POST /signup") != 1 {
		t.Error(left, s.asked)
	}
}

func TestAPasswordNeverReachesTheBrowser(t *testing.T) {
	t.Parallel()
	s := &site{users: map[string]string{"anna": "of anna & ben"}, tells: true}
	r := demo(t, s.ServeHTTP)
	r.installDemo(false)
	r.member("anna", "anna", "of anna & ben")
	if e, err := r.m.Enter(t.Context(), "demo", serverapps.Visit{Person: "anna", Session: "b", Address: demoAt}); err == nil || len(e.Cookies) != 0 || len(e.Store) != 0 || strings.Contains(err.Error(), "anna") {
		t.Errorf("%+v %v", e, err)
	}
}

func (r *rig) signIn(session string) serverapps.ServerAppSignIn {
	r.t.Helper()
	return did[serverapps.ServerAppSignIn](r.t)(r.m.SignIn(r.t.Context(), "demo", session))
}

func (r *rig) change(in serverapps.ServerAppSignInChange) serverapps.ServerAppSignIn {
	r.t.Helper()
	return did[serverapps.ServerAppSignIn](r.t)(r.m.ChangeSignIn(r.t.Context(), "demo", "a", in))
}

func (s *site) set(by func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	by()
}

func TestTheAccountPopcanMadeIsTheOwnersToSee(t *testing.T) {
	t.Parallel()
	s := &site{users: map[string]string{}, open: true}
	r := demoOf(t, shelftest.Signup(t), s.ServeHTTP)
	r.installDemo(false)
	if got := r.signIn("a"); got != (serverapps.ServerAppSignIn{Known: true, Makes: true, Takes: true, Login: "owner", Frame: true}) {
		t.Errorf("before the first opening: %+v", got)
	}
	r.enters(serverapps.Visit{Session: "a", Once: true})
	got := r.signIn("a")
	if got.Makes || !got.Known || got.Login != "owner" || got.Last != serverapps.SignInDone || got.At != r.clock().Unix() {
		t.Errorf("after it: %+v", got)
	}
	if other := r.signIn("b"); other.Last != "" || other.At != 0 {
		t.Errorf("another session of the panel: %+v", other)
	}
	if shown := did[string](t)(r.m.ShowSecret(t.Context(), "demo", got.Secret)); shown == "" || shown != s.users["owner"] {
		t.Error("the password shown is not the one of the account")
	}
	if c := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), "demo")).Card; c == nil || c.Kind != serverapps.CardPassword || c.Login != "owner" || c.Secret != got.Secret {
		t.Errorf("%+v", c)
	}
}

func TestAnAppThatIsNotUpIsNotTakenForOneSomebodyHas(t *testing.T) {
	t.Parallel()
	s := &site{users: map[string]string{}, open: true}
	r := demoOf(t, shelftest.Signup(t), s.ServeHTTP)
	r.installDemo(false)
	s.set(func() { s.loads = true })
	if _, err := r.m.Enter(t.Context(), "demo", serverapps.Visit{Session: "a", Once: true, Address: demoAt}); err == nil || errors.Is(err, serverapps.ErrNoSignIn) {
		t.Error(err)
	}
	if got := r.signIn("a"); got.Last != serverapps.SignInSilent || !got.Makes || got.Secret != "" {
		t.Errorf("%+v", got)
	}
	s.set(func() { s.loads = false })
	if e := r.enters(serverapps.Visit{Session: "a", Once: true}); len(e.Cookies) != 1 || r.stash.Len() != 1 || r.signIn("a").Makes {
		t.Errorf("%+v", e)
	}
	s.set(func() { s.users, s.open = map[string]string{}, true })
	if _, err := r.st.Q.ServerAppOwnedSet(t.Context(), db.ServerAppOwnedSetParams{ID: "demo"}); err != nil {
		t.Fatal(err)
	}
	if e := r.enters(serverapps.Visit{Session: "a", Once: true}); len(e.Cookies) != 1 || r.stash.Len() != 1 {
		t.Errorf("an app that began anew: %+v", e)
	}
}

func TestARefusedPasswordIsReplacedInTheStash(t *testing.T) {
	t.Parallel()
	for name, of := range map[string][]shelf.Packed{"the file makes the account": shelftest.Demo(t), "somebody has the app": shelftest.Signup(t)} {
		s := &site{users: map[string]string{"me": "my own words"}}
		r := demoOf(t, of, s.ServeHTTP)
		r.installDemo(false)
		_, err := r.m.Enter(t.Context(), "demo", serverapps.Visit{Session: "a", Once: true, Address: demoAt})
		if got := r.signIn("a"); err == nil || got.Known && got.Last != serverapps.SignInRefused || !got.Known && got.Last != "" || got.Makes {
			t.Errorf("%s: %+v %v", name, got, err)
		}
		for _, half := range []serverapps.ServerAppSignInChange{{Login: "me"}, {Password: "x"}, {Login: " ", Password: "x"}, {Login: "m\ne", Password: "x"}} {
			if _, err := r.m.ChangeSignIn(t.Context(), "demo", "a", half); !errors.Is(err, serverapps.ErrInvalid) {
				t.Errorf("%s: %+v %v", name, half, err)
			}
		}
		yes := true
		if got := r.change(serverapps.ServerAppSignInChange{Login: "me", Password: "my own words", Always: &yes}); !got.Known || got.Login != "me" || !got.Always || got.Last != "" {
			t.Errorf("%s: %+v", name, got)
		}
		signups := s.times("POST /signup")
		r.server()
		r.serve()
		if e := r.enters(serverapps.Visit{Session: "a", Once: true}); !slices.Equal(e.Cookies, []string{"sid=of-me; Path=/"}) || s.times("POST /signup") != signups {
			t.Errorf("%s: %+v", name, e)
		}
		if got := r.signIn("a"); !got.Always || got.Last != serverapps.SignInDone {
			t.Errorf("%s: %+v", name, got)
		}
		kept := r.stash.Len()
		if r.change(serverapps.ServerAppSignInChange{Login: "me", Password: "newer"}); r.stash.Len() != kept {
			t.Errorf("%s: a second password is kept beside the first", name)
		}
	}
}

func TestAPasswordGoneFromTheStashMakesNoSecondAccount(t *testing.T) {
	t.Parallel()
	s := &site{users: map[string]string{}, open: true}
	r := demoOf(t, shelftest.Signup(t), s.ServeHTTP)
	r.installDemo(false)
	r.enters(serverapps.Visit{Session: "a", Once: true})
	id := did[[]db.ServerAppSecret](t)(r.st.Q.ServerAppSecrets(t.Context(), "demo"))[0].Secret
	if err := r.stash.Delete(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	s.set(func() { s.open = true })
	if _, err := r.m.Enter(t.Context(), "demo", serverapps.Visit{Session: "a", Once: true, Address: demoAt}); !errors.Is(err, serverapps.ErrNoSignIn) || s.times("POST /signup") != 1 {
		t.Error(err, s.asked)
	}
	if got := r.signIn("a"); got.Known || got.Makes || got.Secret != "" {
		t.Errorf("%+v", got)
	}
	if got := r.change(serverapps.ServerAppSignInChange{Login: "owner", Password: "new words"}); !got.Known || got.Login != "owner" {
		t.Errorf("%+v", got)
	}
}
