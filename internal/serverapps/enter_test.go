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
	asked []string
}

func (s *site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, password := r.FormValue("user"), r.FormValue("password")
	s.asked = append(s.asked, r.Method+" "+r.URL.Path+" "+user+" "+r.Header.Get("User-Agent")+" "+r.Header.Get("X-Forwarded-For"))
	switch {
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
	e := r.enters(serverapps.Visit{Session: "a", Agent: "Firefox", Client: "192.0.2.9"})
	if !slices.Equal(e.Cookies, []string{"sid=of-owner; Path=/"}) || e.Store["session"] != "owner t-owner admin" {
		t.Errorf("%+v", e)
	}
	if s.times("POST /login owner Firefox 192.0.2.9") != 1 {
		t.Error(s.asked)
	}
	before := s.times("POST /login")
	if e := r.enters(serverapps.Visit{Session: "a", Cookie: "sid=of-owner"}); len(e.Cookies) != 0 || s.times("POST /login") != before {
		t.Errorf("a session that lives was made anew: %+v", e)
	}
	if e := r.enters(serverapps.Visit{Session: "a", Cookie: "sid=ended"}); len(e.Cookies) != 1 {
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
		if e := r.enters(serverapps.Visit{Session: "a"}); len(e.Cookies) != 1 {
			t.Errorf("%s: %+v", name, e)
		}
		r.enters(serverapps.Visit{Session: "a"})
		if s.times("POST /signup") != 1 {
			t.Error(name, s.asked)
		}
	}
}

func TestAnAppSomebodyHasIsLeftAlone(t *testing.T) {
	t.Parallel()
	s := &site{users: map[string]string{"me": "mine"}}
	r := demoOf(t, shelftest.Signup(t), s.ServeHTTP)
	r.installDemo(false)
	for range 2 {
		if _, err := r.m.Enter(t.Context(), "demo", serverapps.Visit{Session: "a", Address: demoAt}); !errors.Is(err, serverapps.ErrNoSignIn) {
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
