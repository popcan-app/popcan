package agreements

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
)

type phone struct {
	mu  sync.Mutex
	srv *deviceapitest.Server
	c   *deviceapi.Client
	up  bool
	get func(context.Context)
}

func (p *phone) Get(ctx context.Context) (fleet.Device, error) {
	if p.get != nil {
		p.get(ctx)
		return fleet.Device{}, ctx.Err()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return fleet.Device{State: devices.Running, Connected: p.up, Ready: p.up, Features: p.srv.State().Features}, nil
}

func (p *phone) Do(_ context.Context, f func(*deviceapi.Client) error) error {
	p.mu.Lock()
	c, up := p.c, p.up
	p.mu.Unlock()
	if !up {
		return fleet.ErrNotRunning
	}
	return f(c)
}

func (p *phone) set(up bool) {
	p.mu.Lock()
	p.up = up
	p.mu.Unlock()
}

// boot is another phone in its place: a new image, a restored copy, a fresh one.
func (p *phone) boot(t *testing.T, features ...string) {
	t.Helper()
	st := deviceapitest.Default()
	st.Features = append(st.Features, features...)
	srv := deviceapitest.New(st)
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	p.mu.Lock()
	p.srv, p.c, p.up = srv, c, true
	p.mu.Unlock()
}

type env struct {
	*testing.T
	st  *store.Store
	s   *Service
	k   *Keeper
	p   *phone
	now time.Time
}

var served = []string{deviceapi.FeatureServices, deviceapi.FeatureGoogleAccounts, deviceapi.FeatureProfiles}

func setup(t *testing.T, st *store.Store) *env {
	t.Helper()
	if st == nil {
		var err error
		if st, err = store.Open(t.Context(), ":memory:"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
	}
	e := &env{T: t, st: st, p: &phone{}, now: time.Unix(1_800_000_000, 0)}
	e.p.boot(t, served...)
	e.serve(Current())
	return e
}

// serve starts Popcan again with these agreements.
func (e *env) serve(list []Agreement) {
	now := func() time.Time { return e.now }
	e.s = New(Options{Store: e.st, Now: now, Agreements: list})
	e.k = NewKeeper(e.s, KeeperOptions{Phone: e.p, Now: now})
}

func (e *env) decide(cs ...Choice) {
	e.Helper()
	if err := e.s.Decide(e.Context(), "owner", cs); err != nil {
		e.Fatal(err)
	}
}

func (e *env) phoneHas(microg, store bool) {
	e.Helper()
	if got := e.p.srv.State().Services; got.MicroG != microg || got.Store != store {
		e.Fatalf("the phone has microg=%v store=%v", got.MicroG, got.Store)
	}
}

func (e *env) states() []State {
	e.Helper()
	seen, _, err := e.k.Report(e.Context())
	if err != nil {
		e.Fatal(err)
	}
	return []State{seen[0].State, seen[1].State}
}

func (e *env) is(want ...State) {
	e.Helper()
	if got := e.states(); !slices.Equal(got, want) {
		e.Fatalf("shown %v, want %v", got, want)
	}
}

func raised() []Agreement {
	l := Current()
	l[0].Version, l[0].Text = 2, "microgV2"
	return l
}

func configured(srv *deviceapitest.Server) int { return srv.State().Services.Configured }

func TestNothingRunsBeforeTheOwnersWord(t *testing.T) {
	e := setup(t, nil)
	e.is(StateWaiting, StateWaiting)
	e.k.Scan(t.Context())
	e.phoneHas(false, false)
	e.is(StateOff, StateOff)
	for _, id := range []ServiceID{MicroG, Store} {
		if err := e.s.Allowed(t.Context(), id); !errors.Is(err, ErrPending) {
			t.Fatal(id, err)
		}
	}
	list, _ := e.s.Standings(t.Context())
	if !list[0].Pending() || !list[1].Pending() {
		t.Fatal("not asked")
	}
}

func TestDecide(t *testing.T) {
	e := setup(t, nil)
	for name, c := range map[string]struct {
		in   []Choice
		want error
	}{
		"nothing":         {nil, ErrInvalid},
		"twice":           {[]Choice{{Service: Store}, {Service: Store}}, ErrInvalid},
		"unknown":         {[]Choice{{Service: "aurora", On: true, Version: 1}}, ErrInvalid},
		"no version":      {[]Choice{{Service: Store, On: true}}, ErrVersion},
		"another text":    {[]Choice{{Service: Store, On: true, Version: 2}}, ErrVersion},
		"half is refused": {[]Choice{{Service: MicroG, On: true, Version: 1}, {Service: Store, On: true, Version: 9}}, ErrVersion},
	} {
		if err := e.s.Decide(t.Context(), "owner", c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	rows, _ := e.st.Q.AgreementAcceptances(t.Context())
	choices, _ := e.st.Q.AgreementChoices(t.Context())
	if len(rows)+len(choices) != 0 {
		t.Fatalf("a refused choice left %v %v", rows, choices)
	}
	e.decide(Choice{Service: MicroG, On: true, Version: 1}, Choice{Service: Store})
	list, _ := e.s.Standings(t.Context())
	if !list[0].Allowed() || list[0].AcceptedV != 1 || list[0].AcceptedAt != e.now.Unix() || list[1].Pending() || list[1].Allowed() {
		t.Fatalf("%+v", list)
	}
	if err := e.s.Allowed(t.Context(), Store); !errors.Is(err, ErrOff) {
		t.Fatal(err)
	}
	e.decide(Choice{Service: MicroG})
	e.now = e.now.Add(time.Hour)
	e.decide(Choice{Service: MicroG, On: true, Version: 1})
	rows, _ = e.st.Q.AgreementAcceptances(t.Context())
	if len(rows) != 1 || rows[0].AcceptedAt == e.now.Unix() || rows[0].AuditID == 0 || rows[0].Text != "microgV1" {
		t.Fatalf("the first acceptance is the record: %+v", rows)
	}
	var log []string
	q, err := e.st.DB.QueryContext(t.Context(), `SELECT actor || ' ' || action || ' ' || target FROM audit ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	for q.Next() {
		var s string
		_ = q.Scan(&s)
		log = append(log, s)
	}
	if q.Err() != nil {
		t.Fatal(q.Err())
	}
	want := []string{"owner agreement-accepted.v1 microg", "owner service-on microg", "owner agreement-declined.v1 store", "owner service-off microg", "owner service-on microg"}
	if !slices.Equal(log, want) {
		t.Fatalf("audit %q", log)
	}
}

func TestARaisedVersionSwitchesOffUntilTheOwnerAnswers(t *testing.T) {
	e := setup(t, nil)
	e.decide(Choice{Service: MicroG, On: true, Version: 1}, Choice{Service: Store, On: true, Version: 1})
	e.k.Scan(t.Context())
	e.phoneHas(true, true)
	e.serve(raised())
	if err := e.s.Allowed(t.Context(), MicroG); !errors.Is(err, ErrPending) {
		t.Fatal(err)
	}
	e.k.Scan(t.Context())
	e.phoneHas(false, true)
	list, _ := e.s.Standings(t.Context())
	if !list[0].Pending() || list[0].AcceptedV != 1 || list[1].Pending() {
		t.Fatalf("%+v", list)
	}
	if err := e.s.Decide(t.Context(), "owner", []Choice{{Service: MicroG, On: true, Version: 1}}); !errors.Is(err, ErrVersion) {
		t.Fatal("an old page accepted a text it never showed:", err)
	}
	e.decide(Choice{Service: MicroG, On: true, Version: 2})
	e.k.Scan(t.Context())
	e.phoneHas(true, true)

	e.serve(Current())
	e.decide(Choice{Service: MicroG})
	e.serve(raised())
	if list, _ := e.s.Standings(t.Context()); list[0].Pending() {
		t.Fatal("a declined service asks again")
	}
}

func TestAnOlderPopcanKeepsToItsOwnText(t *testing.T) {
	e := setup(t, nil)
	e.serve(raised())
	e.decide(Choice{Service: MicroG, On: true, Version: 2}, Choice{Service: Store})
	e.serve(Current())
	if err := e.s.Allowed(t.Context(), MicroG); !errors.Is(err, ErrPending) {
		t.Fatal("a newer acceptance stands for an older text:", err)
	}
}

func TestTheKeeperHoldsThePhone(t *testing.T) {
	e := setup(t, nil)
	ctx := t.Context()
	on := []Choice{{Service: MicroG, On: true, Version: 1}, {Service: Store, On: true, Version: 1}}
	e.p.set(false)
	e.decide(on...)
	e.k.Scan(ctx)
	e.is(StateWaiting, StateWaiting)
	e.p.set(true)
	e.is(StateWaiting, StateWaiting)
	e.k.Scan(ctx)
	e.phoneHas(true, true)
	e.is(StateOn, StateOn)
	if err := e.k.Running(ctx, MicroG); err != nil {
		t.Fatal(err)
	}

	n := configured(e.p.srv)
	for range 5 {
		e.k.Scan(ctx)
	}
	if configured(e.p.srv) != n {
		t.Fatal("configures a phone that is right")
	}

	e.p.srv.Update(func(s *deviceapitest.State) { s.Services.Store = false })
	e.k.Scan(ctx)
	e.phoneHas(true, true)

	e.p.srv.Update(func(s *deviceapitest.State) {
		s.Profiles = append(s.Profiles, deviceapi.AndroidProfile{User: 12, Type: "clone", Name: "Second"})
	})
	n = configured(e.p.srv)
	e.k.Scan(ctx)
	if configured(e.p.srv) == n {
		t.Fatal("a new profile was not looked after")
	}
	n = configured(e.p.srv)
	e.k.Event(deviceapi.Event{Name: fleet.EventReconnected})
	e.k.Scan(ctx)
	if configured(e.p.srv) == n {
		t.Fatal("not repeated after a reconnect")
	}

	for range 2 {
		e.p.boot(t, served...)
		e.k.Event(deviceapi.Event{Name: deviceapi.EventDeviceReady})
		e.k.Scan(ctx)
		e.phoneHas(true, true)
	}

	e.decide(Choice{Service: MicroG}, Choice{Service: Store})
	e.p.boot(t, served...)
	e.p.srv.Update(func(s *deviceapitest.State) { s.Services.MicroG, s.Services.Store = true, true })
	e.k.Scan(ctx)
	e.phoneHas(false, false)
	e.is(StateOff, StateOff)
	e.p.set(false)
	e.k.Scan(ctx)
	e.is(StateOff, StateOff)
}

func TestAnOldImage(t *testing.T) {
	e := setup(t, nil)
	e.p.boot(t)
	e.p.srv.Update(func(s *deviceapitest.State) {
		s.Packages = append(s.Packages, deviceapi.Package{Package: deviceapi.PackageGoogleServices, Enabled: true, System: true})
	})
	e.decide(Choice{Service: MicroG, On: true, Version: 1}, Choice{Service: Store})
	e.k.Scan(t.Context())
	e.is(StateOldImage, StateOldImage)
	if _, leftover, _ := e.k.Report(t.Context()); !leftover {
		t.Fatal("the microG of before is not told")
	}
	if slices.Contains(e.p.srv.Calls(), "services.configure") || e.k.Running(t.Context(), MicroG) == nil {
		t.Fatal("asked an image without the services")
	}
	e.p.boot(t, served...)
	e.k.Event(deviceapi.Event{Name: deviceapi.EventDeviceReady})
	e.k.Scan(t.Context())
	e.phoneHas(true, false)
	e.is(StateOn, StateOff)
	if _, leftover, _ := e.k.Report(t.Context()); leftover {
		t.Fatal("leftover on a new image")
	}
}

func TestAFailureIsShownAndTriedLessAndLess(t *testing.T) {
	e := setup(t, nil)
	ctx := t.Context()
	calls := 0
	real := e.p.srv.Handler("services.configure")
	broken := true
	e.p.srv.Handle("services.configure", func(c *deviceapitest.Call) (any, error) {
		if broken && strings.Contains(string(c.Params), "microg") {
			calls++
			return nil, &deviceapi.Error{Code: "timeout"}
		}
		return real(c)
	})
	e.decide(Choice{Service: MicroG, On: true, Version: 1}, Choice{Service: Store, On: true, Version: 1})
	for range 3 {
		e.k.Scan(ctx)
		e.k.Event(deviceapi.Event{Name: deviceapi.EventServicesChanged})
	}
	e.phoneHas(false, true)
	e.is(StateFailed, StateOn)
	seen, _, _ := e.k.Report(ctx)
	if calls != 1 || seen[0].Code != "timeout" {
		t.Fatalf("%d calls, %+v", calls, seen)
	}
	for range 120 {
		e.now = e.now.Add(15 * time.Second)
		e.k.Scan(ctx)
	}
	if calls < 5 || calls > 9 {
		t.Fatalf("%d tries in half an hour", calls)
	}
	broken = false
	e.decide(Choice{Service: MicroG, On: true, Version: 1})
	e.k.Scan(ctx)
	e.is(StateOn, StateOn)
}

func TestAWordTakenBackWhileThePhoneWorks(t *testing.T) {
	e := setup(t, nil)
	real := e.p.srv.Handler("services.configure")
	e.p.srv.Handle("services.configure", func(c *deviceapitest.Call) (any, error) {
		if strings.Contains(string(c.Params), `"microg":true`) {
			if err := e.s.Decide(context.Background(), "owner", []Choice{{Service: MicroG}}); err != nil {
				t.Error(err)
			}
		}
		return real(c)
	})
	e.decide(Choice{Service: MicroG, On: true, Version: 1})
	e.k.Scan(t.Context())
	if s := e.states()[0]; s == StateOn {
		t.Fatal("shown on against the owner's word")
	}
	e.k.Scan(t.Context())
	e.phoneHas(false, false)
}

func TestRunFollowsADecisionAtOnce(t *testing.T) {
	e := setup(t, nil)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { e.k.Run(ctx, time.Hour); close(done) }()
	defer func() { stop(); <-done }()
	e.decide(Choice{Service: Store, On: true, Version: 1})
	for end := time.Now().Add(5 * time.Second); !e.p.srv.State().Services.Store; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not applied")
		}
	}
}

func TestOnlyTheOwnersSessionDecides(t *testing.T) {
	a := apitest.New(t)
	e := setup(t, a.Store)
	Register(a.API, e.k)
	a.Start()
	const path = "/api/v1/agreements"
	yes := `{"choices":[{"service":"microg","on":true,"version":1},{"service":"store","on":true,"version":1}]}`
	if c, _ := a.Do(http.MethodPost, path, yes); c != 401 {
		t.Fatal(c)
	}
	owner := a.Owner()
	for _, scopes := range [][]string{{"*"}, {"devices.*", "settings.write", "agent.chat"}} {
		_, tok, err := a.Auth.CreateAPIToken(t.Context(), "Client", scopes)
		if err != nil {
			t.Fatal(err)
		}
		a.Token = tok
		for _, m := range []string{http.MethodGet, http.MethodPost} {
			body := ""
			if m == http.MethodPost {
				body = yes
			}
			if c, b := a.Do(m, path, body); c != 403 {
				t.Fatalf("%v %s: %d %s", scopes, m, c, b)
			}
		}
	}
	if rows, _ := a.Store.Q.AgreementChoices(t.Context()); len(rows) != 0 {
		t.Fatal("a token decided")
	}
	a.Token = owner
	if c, b := a.Do(http.MethodGet, path, ""); c != 200 || !strings.Contains(b, `"pending":true`) {
		t.Fatal(c, b)
	}
	if c, _ := a.Do(http.MethodPost, path, strings.ReplaceAll(yes, `"version":1`, `"version":3`)); c != 409 {
		t.Fatal(c)
	}
	if c, b := a.Do(http.MethodPost, path, yes); c != 200 || !strings.Contains(b, `"pending":false,"leftover"`) || !strings.Contains(b, `"acceptedVersion":1`) {
		t.Fatal(c, b)
	}
}

func TestAPhoneThatAnswersNonsenseIsNotShownOn(t *testing.T) {
	e := setup(t, nil)
	ctx := t.Context()
	e.decide(Choice{Service: MicroG, On: true, Version: 1}, Choice{Service: Store})
	e.k.Scan(ctx)
	e.is(StateOn, StateOff)
	e.p.srv.Handle("services.state", func(*deviceapitest.Call) (any, error) { return map[string]any{"microg": "yes"}, nil })
	e.k.Scan(ctx)
	e.is(StateOn, StateOff)
	for range 3 {
		e.now = e.now.Add(time.Minute)
		e.k.Scan(ctx)
	}
	e.is(StateFailed, StateFailed)
	if err := e.k.Running(ctx, MicroG); !errors.Is(err, ErrPhone) {
		t.Fatal(err)
	}
}

func TestADockerThatHangsDoesNotHoldTheAnswer(t *testing.T) {
	e := setup(t, nil)
	e.p.get = func(ctx context.Context) { <-ctx.Done() }
	done := make(chan struct{})
	go func() { _, _, _ = e.k.Report(t.Context()); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the panel waits for the phone before it opens")
	}
}

func TestARestoredDatabaseKeepsTheNewestAnswer(t *testing.T) {
	old, now := setup(t, nil), setup(t, nil)
	old.decide(Choice{Service: MicroG}, Choice{Service: Store, On: true, Version: 1})
	now.decide(Choice{Service: MicroG, On: true, Version: 1}, Choice{Service: Store})
	ctx := t.Context()
	acc, _ := now.st.Q.AgreementAcceptances(ctx)
	ch, _ := now.st.Q.AgreementChoices(ctx)
	for range 2 {
		if err := old.s.Keep(ctx, Answers{Acceptances: acc, Choices: ch}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := old.s.Standings(ctx)
	if err != nil || !list[0].Allowed() || list[1].Wanted || list[1].AcceptedV != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	if err := old.s.Keep(ctx, Answers{}); err != nil {
		t.Fatal(err)
	}
	if list, _ := old.s.Standings(ctx); !list[0].Allowed() {
		t.Fatal("a server without an answer takes away the restored one")
	}
}
