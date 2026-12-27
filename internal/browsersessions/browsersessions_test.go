package browsersessions_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/browsersessions"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/store"
)

const day = 24 * time.Hour

type env struct {
	t   *testing.T
	st  *store.Store
	srv *deviceapitest.Server
	c   *deviceapi.Client
	svc *browsersessions.Service

	mu  sync.Mutex
	at  time.Time
	off bool
}

func (e *env) Do(_ context.Context, f func(*deviceapi.Client) error) error {
	if !e.Ready() {
		return errors.New("off")
	}
	return f(e.c)
}

func (e *env) Ready() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.off
}

func (e *env) now() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.at
}

func (e *env) pass(d time.Duration) {
	e.mu.Lock()
	e.at = e.at.Add(d)
	e.mu.Unlock()
}

func (e *env) turn(off bool) {
	e.mu.Lock()
	e.off = off
	e.mu.Unlock()
}

func newEnv(t *testing.T, features ...string) *env {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return envOn(t, st, features...)
}

func envOn(t *testing.T, st *store.Store, features ...string) *env {
	t.Helper()
	s := deviceapitest.Default()
	if features == nil {
		features = []string{deviceapi.FeatureBrowserSessions}
	}
	s.Features = append(s.Features, features...)
	e := &env{t: t, st: st, srv: deviceapitest.New(s), at: time.Unix(1_700_000_000, 0)}
	c, err := deviceapi.New(t.Context(), e.srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	e.c = c
	e.restart()
	return e
}

func (e *env) restart() {
	e.svc = browsersessions.New(browsersessions.Options{Store: e.st.Q, Phone: e, Now: e.now})
}

func (e *env) run(name string) (browsersessions.Scope, func()) {
	ctx, end := e.svc.Begin(e.t.Context(), browsersessions.Maker{Kind: browsersessions.MakerSkill, ID: name, Name: name})
	sc, _ := browsersessions.From(ctx)
	return sc, end
}

// open opens a page of the session as a call does and answers the name the phone knows.
func (e *env) open(sc browsersessions.Scope, name string, keep agenttools.Keep) string {
	e.t.Helper()
	use, done, err := e.svc.Open(e.t.Context(), sc, agenttools.Session{Name: name, Keep: keep})
	if err != nil {
		e.t.Fatal(err)
	}
	if use.Profile == "" || use.Profile == name || use.Name != name {
		e.t.Fatalf("%+v", use)
	}
	_, err = e.c.OpenBrowser(e.t.Context(), 0, "https://shop.example.com/", true, use.Profile)
	done(err)
	if err != nil {
		e.t.Fatal(err)
	}
	return use.Profile
}

func (e *env) tidy(look bool) {
	e.t.Helper()
	if err := e.svc.Tidy(e.t.Context(), look); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) onPhone(profile string) bool {
	_, ok := e.srv.State().BrowserSessions[profile]
	return ok
}

func (e *env) list() map[string]browsersessions.BrowserSession {
	e.t.Helper()
	l, err := e.svc.List(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[string]browsersessions.BrowserSession{}
	for _, s := range l.Sessions {
		out[s.Name] = s
	}
	return out
}

func TestASessionGoesAfterDaysWithoutUse(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	alone := browsersessions.Scope{}
	usual, week, always := e.open(alone, "usual", 0), e.open(alone, "week", 7), e.open(alone, "always", agenttools.KeepAlways)
	if s := e.list(); s["usual"].Days != 30 || s["usual"].Keep != "days" || s["week"].Days != 7 || s["always"].Keep != "always" || s["usual"].ByOwner {
		t.Fatalf("%+v", s)
	}
	e.pass(7*day - time.Second)
	e.tidy(false)
	if !e.onPhone(week) {
		t.Fatal("gone too early")
	}
	e.open(alone, "week", 0)
	e.pass(7*day - time.Second)
	e.tidy(false)
	if !e.onPhone(week) {
		t.Fatal("use does not count")
	}
	e.pass(time.Second)
	e.tidy(false)
	if e.onPhone(week) || !e.onPhone(usual) {
		t.Fatal(e.srv.State().BrowserSessions)
	}
	e.pass(16*day + time.Second)
	e.tidy(false)
	if e.onPhone(usual) {
		t.Fatal("30 days passed")
	}
	e.pass(3650 * day)
	e.tidy(true)
	if !e.onPhone(always) || len(e.list()) != 2 {
		t.Fatal(e.list())
	}
}

func TestACallOnlyKeepsASessionLonger(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	alone := browsersessions.Scope{}
	for _, c := range []struct {
		ask  agenttools.Keep
		keep string
		days int
	}{{10, "days", 10}, {5, "days", 10}, {0, "days", 10}, {40, "days", 40}, {agenttools.KeepAlways, "always", 0}, {90, "always", 0}} {
		e.open(alone, "work", c.ask)
		if s := e.list()["work"]; s.Keep != c.keep || s.Days != c.days {
			t.Fatalf("%v: %+v", c.ask, s)
		}
	}
	id := e.list()["work"].ID
	if err := e.svc.Keep(t.Context(), id, 3); err != nil {
		t.Fatal(err)
	}
	e.open(alone, "work", agenttools.KeepAlways)
	if s := e.list()["work"]; s.Days != 3 || !s.ByOwner {
		t.Fatalf("a call beat the owner: %+v", s)
	}
	for _, k := range []agenttools.Keep{0, agenttools.KeepRun, 366} {
		if err := e.svc.Keep(t.Context(), id, k); !errors.Is(err, agenttools.ErrInvalid) {
			t.Fatalf("%v: %v", k, err)
		}
	}
	if err := e.svc.Keep(t.Context(), browsersessions.SharedID, 3); !errors.Is(err, browsersessions.ErrUnknown) {
		t.Fatal(err)
	}
}

func TestASessionOfARunIsItsOwnAndEndsWithIt(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	one, endOne := e.run("one")
	two, endTwo := e.run("two")
	a, b := e.open(one, "login", agenttools.KeepRun), e.open(two, "login", agenttools.KeepRun)
	if a == b || e.open(one, "login", 0) != a {
		t.Fatal(a, b)
	}
	if _, _, err := e.svc.Ask(t.Context(), browsersessions.Scope{}, agenttools.Session{Name: "login"}); !errors.Is(err, agenttools.ErrNotFound) || !strings.Contains(err.Error(), "2 of other runs") {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Open(t.Context(), browsersessions.Scope{}, agenttools.Session{Name: "x", Keep: agenttools.KeepRun}); !errors.Is(err, agenttools.ErrInvalid) {
		t.Fatal(err)
	}
	e.pass(400 * day)
	e.tidy(true)
	if !e.onPhone(a) || !e.onPhone(b) {
		t.Fatal("removed under a run")
	}
	endOne()
	e.tidy(false)
	if e.onPhone(a) || !e.onPhone(b) {
		t.Fatal("the wrong one went")
	}
	if e.open(two, "login", 5) != b {
		t.Fatal("another session for the same name")
	}
	endTwo()
	e.tidy(false)
	if !e.onPhone(b) || e.list()["login"].Days != 5 {
		t.Fatal("a later call does not keep it longer")
	}
}

func TestSessionsOfARunThatCrashedGo(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	sc, _ := e.run("one")
	mine, kept := e.open(sc, "mine", agenttools.KeepRun), e.open(sc, "kept", 0)
	e.restart()
	e.tidy(true)
	if e.onPhone(mine) || !e.onPhone(kept) || len(e.list()) != 2 {
		t.Fatal(e.list())
	}
}

func TestRemovalWaitsForThePhone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	alone := browsersessions.Scope{}
	old := e.open(alone, "work", 0)
	e.turn(true)
	if err := e.svc.Remove(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	if s := e.list()["work"]; !s.Removing || s.Known {
		t.Fatalf("%+v", s)
	}
	if err := e.svc.Remove(t.Context(), old); !errors.Is(err, browsersessions.ErrUnknown) {
		t.Fatal(err)
	}
	e.turn(false)
	fresh := e.open(alone, "work", 0)
	if fresh == old {
		t.Fatal("a removed session came back")
	}
	e.restart()
	e.tidy(true)
	if e.onPhone(old) || !e.onPhone(fresh) {
		t.Fatal(e.srv.State().BrowserSessions)
	}
}

func TestNothingInUseIsRemoved(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	sc, end := e.run("one")
	id := e.open(sc, "work", 1)
	e.pass(2 * day)
	e.tidy(true)
	for name, err := range map[string]error{"remove": e.svc.Remove(t.Context(), id), "clear": e.svc.Clear(t.Context(), id, "")} {
		if !errors.Is(err, browsersessions.ErrInUse) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := e.svc.Clear(t.Context(), id, "shop.example.com"); err != nil {
		t.Fatal(err)
	}
	if n, err := e.svc.RemoveUnused(t.Context()); n != 0 || err != nil || !e.onPhone(id) || !e.list()["work"].InUse {
		t.Fatal(n, err)
	}
	end()
	if e.list()["work"].InUse {
		t.Fatal("still in use")
	}
	if err := e.svc.Remove(t.Context(), id); err != nil || e.onPhone(id) {
		t.Fatal(err)
	}
	use, done, err := e.svc.Open(t.Context(), browsersessions.Scope{}, agenttools.Session{Name: "single"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Remove(t.Context(), use.Profile); !errors.Is(err, browsersessions.ErrInUse) {
		t.Fatal(err)
	}
	done(nil)
	if err := e.svc.Remove(t.Context(), use.Profile); err != nil {
		t.Fatal(err)
	}
}

func TestAtMostSixteen(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	alone := browsersessions.Scope{}
	for i := range browsersessions.Max {
		e.open(alone, fmt.Sprintf("s%02d", i), 0)
	}
	_, _, err := e.svc.Open(t.Context(), alone, agenttools.Session{Name: "more"})
	if !errors.Is(err, agenttools.ErrTooLarge) || !strings.Contains(err.Error(), "s00, s01") || !strings.Contains(err.Error(), "s15") {
		t.Fatal(err)
	}
	id := e.open(alone, "s03", 0)
	if err := e.svc.Remove(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	e.open(alone, "more", 0)
}

func TestARequestNeverMakesASession(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	alone := browsersessions.Scope{}
	ask := func(name string) error {
		_, done, err := e.svc.Ask(t.Context(), alone, agenttools.Session{Name: name})
		if err == nil {
			done(nil)
		}
		return err
	}
	if err := ask("work"); !errors.Is(err, agenttools.ErrNotFound) || !strings.Contains(err.Error(), "There are none now.") {
		t.Fatal(err)
	}
	e.open(alone, "home", 0)
	if err := ask("work"); !strings.Contains(err.Error(), "There are: home.") {
		t.Fatal(err)
	}
	if err := ask("home"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"display_0", "Display_3", "default", "a b", strings.Repeat("a", 33)} {
		if _, _, err := e.svc.Open(t.Context(), alone, agenttools.Session{Name: name}); !errors.Is(err, agenttools.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if use, _, err := e.svc.Open(t.Context(), alone, agenttools.Session{}); err != nil || use.Profile != "" || len(e.list()) != 2 {
		t.Fatal("the shared one became an entry", err)
	}
}

func TestASessionWhoseFirstPageFailedIsGivenUp(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	sc, end := e.run("one")
	defer end()
	_, done, err := e.svc.Open(t.Context(), sc, agenttools.Session{Name: "work"})
	if err != nil {
		t.Fatal(err)
	}
	done(errors.New("no window"))
	if s, ok := e.list()["work"]; ok && !s.Removing {
		t.Fatalf("%+v", s)
	}
	e.tidy(true)
	if _, ok := e.list()["work"]; ok {
		t.Fatal("still listed")
	}
	e.open(sc, "work", 0)
	_, done, err = e.svc.Open(t.Context(), sc, agenttools.Session{Name: "work"})
	if err != nil {
		t.Fatal(err)
	}
	done(errors.New("no window"))
	if s := e.list()["work"]; s.ID == "" || s.Removing {
		t.Fatalf("a later failure removed it: %+v", s)
	}
}

func TestTheListAndThePhoneAreCompared(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	kept := e.open(browsersessions.Scope{}, "kept", 0)
	e.srv.Update(func(st *deviceapitest.State) {
		st.BrowserSessions["stranger"] = &deviceapi.BrowserSession{Name: "stranger"}
	})
	e.tidy(false)
	if !e.onPhone("stranger") {
		t.Fatal("looked without need")
	}
	e.tidy(true)
	if e.onPhone("stranger") || !e.onPhone(kept) || !e.onPhone("") {
		t.Fatal(e.srv.State().BrowserSessions)
	}
	hide := func() {
		e.srv.Update(func(st *deviceapitest.State) { delete(st.BrowserSessions, kept) })
	}
	e.pass(day)
	hide()
	e.tidy(true)
	e.srv.Update(func(st *deviceapitest.State) { st.BrowserSessions[kept] = &deviceapi.BrowserSession{Name: kept} })
	e.pass(time.Hour)
	e.tidy(true)
	if _, ok := e.list()["kept"]; !ok || !e.onPhone(kept) {
		t.Fatal("one short answer of the phone lost the sign-ins")
	}
	hide()
	e.tidy(true)
	e.pass(time.Hour - time.Second)
	e.tidy(true)
	if _, ok := e.list()["kept"]; !ok {
		t.Fatal("dropped too early")
	}
	if err := e.svc.Clear(t.Context(), kept, ""); !errors.Is(err, browsersessions.ErrUnknown) {
		t.Fatal(err)
	}
	e.pass(time.Second)
	e.tidy(true)
	if _, ok := e.list()["kept"]; ok {
		t.Fatal("an entry of nothing stays")
	}
}

func TestManyStrangersGoInParts(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.srv.Update(func(st *deviceapitest.State) {
		st.BrowserSessions = map[string]*deviceapi.BrowserSession{}
		for i := range 130 {
			n := fmt.Sprintf("display_%d", i+1)
			st.BrowserSessions[n] = &deviceapi.BrowserSession{Name: n}
		}
	})
	e.tidy(true)
	if n := len(e.srv.State().BrowserSessions); n != 1 || !e.onPhone("") {
		t.Fatal(n)
	}
}

func TestALateCallOfAnEndedRunHoldsNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	sc, end := e.run("one")
	end()
	if _, _, err := e.svc.Open(t.Context(), sc, agenttools.Session{Name: "login", Keep: agenttools.KeepRun}); !errors.Is(err, agenttools.ErrInvalid) {
		t.Fatal(err)
	}
	id := e.open(sc, "work", 0)
	if e.list()["work"].InUse {
		t.Fatal("held by a run that is over")
	}
	if err := e.svc.Remove(t.Context(), id); err != nil {
		t.Fatal(err)
	}
}

func TestAskingForARunAgainStaysInTheSameSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	sc, end := e.run("one")
	defer end()
	id := e.open(sc, "login", agenttools.KeepRun)
	if err := e.svc.Keep(t.Context(), id, agenttools.KeepAlways); err != nil {
		t.Fatal(err)
	}
	if e.open(sc, "login", agenttools.KeepRun) != id {
		t.Fatal("the run lost its sign-in because the owner kept it")
	}
	other, endOther := e.run("two")
	defer endOther()
	if e.open(other, "login", agenttools.KeepRun) == id {
		t.Fatal("another run got it for its own")
	}
}

func TestRemoveUnused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	alone := browsersessions.Scope{}
	idle, always, shown := e.open(alone, "idle", 0), e.open(alone, "always", agenttools.KeepAlways), e.open(alone, "shown", 0)
	left := e.open(alone, "left", 0)
	sc, end := e.run("one")
	defer end()
	busy := e.open(sc, "busy", 0)
	e.srv.Update(func(st *deviceapitest.State) {
		st.Browsers = map[int]deviceapitest.BrowserTab{0: {TaskID: 9, Session: shown}, 2: {TaskID: 10, Session: left}, 3: {TaskID: 11, Session: busy}}
	})
	visible := true
	e.srv.Handle("web.pages", func(*deviceapitest.Call) (any, error) {
		return deviceapi.WebPages{Pages: []deviceapi.WebPage{{Page: "chrome_devtools_remote/T9", Visible: &visible}}}, nil
	})
	if n, err := e.svc.RemoveUnused(t.Context()); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	if e.onPhone(idle) || e.onPhone(left) || !e.onPhone(always) || !e.onPhone(shown) || !e.onPhone(busy) || !e.onPhone("") {
		t.Fatal(e.srv.State().BrowserSessions)
	}
	visible = false
	if n, err := e.svc.RemoveUnused(t.Context()); n != 1 || err != nil || e.onPhone(shown) {
		t.Fatal("a page behind the one on the screen keeps its session", n, err)
	}
}

func TestAPhoneWithoutSessions(t *testing.T) {
	t.Parallel()
	e := newEnv(t, "web")
	if err := e.svc.Tidy(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if l, err := e.svc.List(t.Context()); err != nil || l.State != browsersessions.StateOld || len(l.Sessions) != 1 || !l.Sessions[0].Shared {
		t.Fatalf("%+v %v", l, err)
	}
	if err := e.svc.Clear(t.Context(), browsersessions.SharedID, ""); !errors.Is(err, browsersessions.ErrOld) {
		t.Fatal(err)
	}
	e.turn(true)
	if l, _ := e.svc.List(t.Context()); l.State != browsersessions.StateOff {
		t.Fatalf("%+v", l)
	}
	if err := e.svc.Show(t.Context(), browsersessions.SharedID); !errors.Is(err, browsersessions.ErrPhone) {
		t.Fatal(err)
	}
}

func TestRunLooksAtThePhoneWhenItComesUp(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.srv.Update(func(st *deviceapitest.State) {
		st.BrowserSessions = map[string]*deviceapi.BrowserSession{"stranger": {Name: "stranger"}}
	})
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { e.svc.Run(ctx); close(ended) }()
	for end := time.Now().Add(10 * time.Second); e.onPhone("stranger"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("nobody looked")
		}
	}
	sc, over := e.run("one")
	id := e.open(sc, "mine", agenttools.KeepRun)
	over()
	for end := time.Now().Add(10 * time.Second); e.onPhone(id); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not removed when its run ended")
		}
	}
	cancel()
	<-ended
}

func TestAPI(t *testing.T) {
	t.Parallel()
	a := apitest.New(t)
	e := envOn(t, a.Store)
	browsersessions.Register(a.API, e.svc)
	a.Start()
	if code, _ := a.Do(http.MethodGet, "/api/v1/browser-sessions", ""); code != http.StatusUnauthorized {
		t.Fatal(code)
	}
	a.Owner()
	sc, end := e.run("shop")
	id := e.open(sc, "work", 0)
	e.srv.Update(func(st *deviceapitest.State) {
		st.BrowserSessions[id].Sites = []string{"shop.example.com", "b.example.com"}
	})
	base := "/api/v1/browser-sessions"
	for _, c := range []struct {
		method, path, body string
		code               int
		contains           string
	}{
		{http.MethodGet, "", "", 200, `"id":"shared"`},
		{http.MethodGet, "", "", 200, `"madeBy":{"kind":"skill","id":"shop","name":"shop"}`},
		{http.MethodPut, "/" + id + "/keep", `{"days":90}`, 200, `"days":90`},
		{http.MethodPut, "/" + id + "/keep", `{"always":true}`, 200, `"byOwner":true`},
		{http.MethodPut, "/" + id + "/keep", `{"days":366}`, 422, ""},
		{http.MethodPut, "/" + id + "/keep", `{}`, 422, "invalid"},
		{http.MethodPut, "/shared/keep", `{"days":3}`, 404, "unknown"},
		{http.MethodPost, "/" + id + "/clear", `{"site":"shop.example.com"}`, 200, `"sites":["b.example.com"]`},
		{http.MethodPost, "/" + id + "/clear", `{"site":"a b"}`, 422, "invalid"},
		{http.MethodPost, "/" + id + "/clear", `{}`, 409, "in-use"},
		{http.MethodPost, "/shared/clear", `{}`, 200, ""},
		{http.MethodPost, "/" + id + "/show", "", 204, ""},
		{http.MethodPost, "/shared/show", "", 204, ""},
		{http.MethodDelete, "/shared", "", 404, "unknown"},
		{http.MethodDelete, "/" + id, "", 409, "in-use"},
		{http.MethodPost, "/remove-unused", "", 200, id},
	} {
		if code, body := a.Do(c.method, base+c.path, c.body); code != c.code || !strings.Contains(body, c.contains) {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, code, body)
		}
	}
	end()
	if code, body := a.Do(http.MethodDelete, base+"/"+id, ""); code != 200 || strings.Contains(body, id) || e.onPhone(id) {
		t.Fatal(code, body)
	}
	e.turn(true)
	if code, body := a.Do(http.MethodPost, base+"/shared/clear", `{}`); code != http.StatusServiceUnavailable || !strings.Contains(body, "phone-off") {
		t.Fatal(code, body)
	}
}
