package serverapps_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

var arrangeScenes = []scene{
	{serverapps.Arrange, func(r *rig) {
		r.stop()
		r.arranger = works()
		r.server()
		r.serve()
		r.asks(app, version("1"), nil)
		r.arrangedTimes(1)
	}, func(r *rig) serverapps.ServerJob {
		return did[serverapps.ServerJob](r.t)(r.m.OrderArrange(r.t.Context(), app, false, owner))
	}},
}

func works() *serverapps.FakeArranger {
	return &serverapps.FakeArranger{Is: serverapps.ServerAppOneSignIn{Way: spec.WayOIDC, State: serverapps.OneSignInOn, Members: true}}
}

func arranging(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.arranger, r.address = works(), firstAddress
	r.server()
	r.serve()
	return r
}

// asks installs an app that asks Popcan who somebody is.
func (r *rig) asks(name, compose string, also func(p *spec.Plan)) {
	r.t.Helper()
	ctx := r.t.Context()
	c := did[serverapps.ServerAppCheck](r.t)(r.m.PutDraft(ctx, name, serverapps.ServerAppFiles{Compose: compose}, owner))
	row := did[db.ServerAppPlan](r.t)(r.st.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: name, Hash: c.Plan.Hash}))
	p := did[spec.Plan](r.t)(spec.Decode([]byte(row.Plan)))
	p.OneSignIn = &spec.OneSignIn{Way: spec.WayOIDC, Back: []string{"/back"}, Form: "/login", Who: &spec.Step{Method: "GET", Path: "/me", Status: 200, Keep: map[string]string{"who": "(.+)"}}}
	p.Settings = []spec.Setting{{Name: "books", Says: "A library", Do: []spec.Step{{Method: "PUT", Path: "/books", Status: 200}}, Check: &spec.Step{Method: "GET", Path: "/books", Status: 200}}}
	if also != nil {
		also(&p)
	}
	b, hash := did[[]byte](r.t)(spec.Encode(p)), did[string](r.t)(spec.Hash(p))
	if err := r.st.Q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: name, Hash: hash, Plan: string(b), Tree: row.Tree, CreatedAt: row.CreatedAt + 1}); err != nil {
		r.t.Fatal(err)
	}
	r.done(*did[serverapps.ServerAppApplied](r.t)(r.m.Apply(ctx, name, serverapps.ServerAppApply{Plan: hash, Yes: true}, owner)).Job, nil)
}

func (r *rig) arrangedTimes(n int) {
	r.t.Helper()
	r.until("the arrangements", func() bool {
		left := did[[]db.ServerJob](r.t)(r.st.Q.ServerJobsRunning(r.t.Context()))
		if got := r.arranger.Jobs(); got > n {
			r.t.Fatalf("%d arrangements, not %d", got, n)
		}
		return len(left) == 0 && !r.m.Works() && r.arranger.Jobs() == n
	})
}

func (r *rig) follows() {
	r.t.Helper()
	r.m.FollowArrangements(r.t.Context())
}

func (r *rig) signInRow(name string) db.ServerAppSignIn {
	r.t.Helper()
	return did[db.ServerAppSignIn](r.t)(r.st.Q.ServerAppSignInGet(r.t.Context(), name))
}

func TestAnAppIsArrangedOnceForWhatItIs(t *testing.T) {
	t.Parallel()
	r := arranging(t)
	r.asks(app, version("1"), nil)
	r.arrangedTimes(1)
	r.follows()
	r.arrangedTimes(1)
	if d := r.get(); d.Job == nil || d.Job.Kind != serverapps.Install || d.OneSignIn == nil {
		t.Errorf("%+v", d.Job)
	}
	starts := r.starts()
	r.opensAt(otherAddress)
	r.follows()
	r.arrangedTimes(1)
	r.follows()
	r.arrangedTimes(2)
	if got := r.signInRow(app).Address; got != otherAddress || r.starts() != starts {
		t.Errorf("%s, %d starts, not %d", got, r.starts(), starts)
	}
	r.opensAt("")
	r.follows()
	r.follows()
	r.arrangedTimes(2)
	r.arranger.Set(func(f *serverapps.FakeArranger) {
		f.Is.State, f.Is.Code = serverapps.OneSignInWaits, serverapps.CodeOneAddress
	})
	r.asks(app, slower(), nil)
	r.follows()
	r.arrangedTimes(3)
	r.follows()
	r.arrangedTimes(3)
	r.arranger.Set(func(f *serverapps.FakeArranger) { f.Is.State = serverapps.OneSignInOn })
	r.opensAt(otherAddress)
	r.follows()
	r.arrangedTimes(4)
	if got := r.arranger.Fresh(); !slices.Equal(got, []bool{true, true, false, false}) {
		t.Error(got)
	}
	r.sound()
	if n := r.notices(); len(n) != 0 {
		t.Errorf("%+v", n)
	}
}

func TestAnAppThatHoldsItsAddressIsRestartedFirst(t *testing.T) {
	t.Parallel()
	r := arranging(t)
	r.asks(app, version("1"), func(p *spec.Plan) {
		p.Services[0].Env = append(p.Services[0].Env, spec.Var{Name: "URL", Value: spec.Text{{Address: spec.AddressWhole}}})
	})
	r.arrangedTimes(1)
	r.opensAt(otherAddress)
	r.follows()
	r.follows()
	r.arrangedTimes(1)
	r.m.FollowAddresses(t.Context())
	r.m.FollowAddresses(t.Context())
	r.until("the restart", func() bool {
		return r.rowOf(app).Address == otherAddress && r.rowOf(app).State == string(serverapps.Running)
	})
	r.follows()
	r.follows()
	r.arrangedTimes(2)
	if n := r.restartsOf(app); n != 1 {
		t.Error(n)
	}
}

func TestAnAppWithoutAnAddressStartsAndIsArrangedAgainWithOne(t *testing.T) {
	t.Parallel()
	r := arranging(t)
	r.opensAt("")
	r.arranger.Set(func(f *serverapps.FakeArranger) {
		f.Is.State, f.Is.Code = serverapps.OneSignInWaits, serverapps.CodeOneAddress
	})
	r.asks(app, version("1"), nil)
	r.arrangedTimes(1)
	r.follows()
	r.arrangedTimes(1)
	if err := r.m.Seen(t.Context(), app, firstAddress); err != nil {
		t.Fatal(err)
	}
	r.arranger.Set(func(f *serverapps.FakeArranger) { f.Is.State = serverapps.OneSignInOn })
	r.follows()
	r.arrangedTimes(2)
	if got := r.signInRow(app); got.Address != firstAddress || got.State != string(serverapps.OneSignInOn) {
		t.Errorf("%+v", got)
	}
}

func TestAFailedArrangementIsTriedAgainAndToldOnce(t *testing.T) {
	t.Parallel()
	for name, bad := range map[string]error{"the job fails": errors.New("no"), "the job ends": nil} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := arranging(t)
			r.arranger.Set(func(f *serverapps.FakeArranger) { f.Is.State, f.Bad = serverapps.OneSignInFails, bad })
			r.asks(app, version("1"), nil)
			r.arrangedTimes(1)
			for i, rest := range []time.Duration{time.Minute, 10 * time.Minute} {
				r.advance(rest - 5*time.Second)
				r.follows()
				r.arrangedTimes(i + 1)
				r.until("the next try", func() bool {
					r.advance(time.Second)
					r.follows()
					return r.arranger.Jobs() == i+2
				})
				r.arrangedTimes(i + 2)
			}
			r.until("a notice", func() bool { return len(r.notices()) > 0 })
			r.advance(time.Hour)
			r.follows()
			r.arrangedTimes(3)
			if n := r.notices(); len(n) != 1 || n[0].Kind != serverapps.NoticeSignIn || n[0].App != app {
				t.Errorf("%+v", n)
			}
			r.arranger.Set(func(f *serverapps.FakeArranger) { f.Is.State, f.Bad = serverapps.OneSignInOn, nil })
			if _, err := r.m.OrderArrange(t.Context(), app, false, agent); !errors.Is(err, serverapps.ErrYes) {
				t.Error(err)
			}
			r.done(r.m.OrderArrange(t.Context(), app, false, owner))
			r.follows()
			r.arrangedTimes(4)
		})
	}
}

func TestNobodyIsToldThatMembersAreOutWhileTheyGetIn(t *testing.T) {
	t.Parallel()
	r := arranging(t)
	r.arranger.Set(func(f *serverapps.FakeArranger) { f.Is.State, f.Is.Open = serverapps.OneSignInFails, true })
	r.asks(app, version("1"), nil)
	r.arrangedTimes(1)
	for i := range 2 {
		r.until("the next try", func() bool {
			r.advance(20 * time.Second)
			r.follows()
			return r.arranger.Jobs() == i+2
		})
		r.arrangedTimes(i + 2)
	}
	r.advance(time.Hour)
	r.follows()
	if n := r.notices(); len(n) != 0 {
		t.Errorf("%+v", n)
	}
}

func TestTheLoginOfTheOwnerLetsAnArrangementGoOn(t *testing.T) {
	t.Parallel()
	r := arranging(t)
	r.arranger.Set(func(f *serverapps.FakeArranger) {
		f.Is.State, f.Is.Code = serverapps.OneSignInWaits, serverapps.CodeOneAccount
	})
	r.asks(app, version("1"), nil)
	r.arrangedTimes(1)
	r.arranger.Set(func(f *serverapps.FakeArranger) { f.Is.State = serverapps.OneSignInOn })
	s := did[serverapps.ServerAppSignIn](t)(r.m.ChangeSignIn(t.Context(), app, "a", serverapps.ServerAppSignInChange{Login: "jo", Password: "a password of jo"}))
	if !s.Always {
		t.Errorf("%+v", s)
	}
	r.follows()
	r.arrangedTimes(2)
}

func TestAnewIsTheFirstTimeAgain(t *testing.T) {
	t.Parallel()
	r := arranging(t)
	r.asks(app, version("1"), nil)
	r.arrangedTimes(1)
	r.advance(time.Hour)
	r.done(r.m.OrderArrange(t.Context(), app, true, owner))
	if got := r.signInRow(app); got.OnAt != r.clock().Unix() || got.BegunAt != got.OnAt {
		t.Errorf("%+v", got)
	}
	r.ended(order((*serverapps.Manager).Stop)(r).ID)
	if _, err := r.m.OrderArrange(t.Context(), app, false, owner); !errors.Is(err, serverapps.ErrState) {
		t.Error(err)
	}
}

func TestAnAppThatAsksPopcanStaysOnItsServer(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.arranger = works()
	r.attic()
	r.asks(app, kept("1"), nil)
	r.arrangedTimes(1)
	stays := func() bool {
		for _, x := range did[[]serverapps.ServerAppTarget](t)(r.m.Targets(t.Context(), app)) {
			if slices.ContainsFunc(x.Problems, func(p machines.Problem) bool { return p.Code == machines.ProblemSignIn && p.Hard }) {
				return !x.Here
			}
		}
		return false
	}
	if stays() {
		t.Error("nobody depends on it yet")
	}
	r.done(r.m.Move(t.Context(), app, serverapps.ServerAppMove{Machine: attic}, owner))
	r.arrangedTimes(2)
	r.arranger.Set(func(f *serverapps.FakeArranger) { f.Asks = true })
	if stays() {
		t.Error("it may not go home")
	}
	r.done(r.m.Move(t.Context(), app, serverapps.ServerAppMove{Machine: home}, owner))
	r.arrangedTimes(3)
	if !stays() || r.get().Back != nil {
		t.Errorf("it may go: %+v", r.get().Back)
	}
	if _, err := r.m.Move(t.Context(), app, serverapps.ServerAppMove{Machine: attic}, owner); !errors.Is(err, serverapps.ErrFit) {
		t.Error(err)
	}
	if _, err := r.m.GoBack(t.Context(), app, owner); !errors.Is(err, serverapps.ErrFit) {
		t.Error(err)
	}
}

func TestARestoreOfAnAppThatAsksPopcanIsNotRefused(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.arranger = works()
	r.attic()
	r.asks(app, kept("1"), nil)
	r.arrangedTimes(1)
	r.done(r.m.Copy(t.Context(), app, owner))
	made := byHand(r.copies())
	r.arranger.Set(func(f *serverapps.FakeArranger) { f.Asks = true })
	r.done(r.m.Remove(t.Context(), app, false, owner))
	r.advance(time.Hour)
	r.done(r.m.Restore(t.Context(), app, serverapps.ServerAppRestore{Copy: made.ID}, owner))
	if got := r.arranger.Restored(); !slices.Equal(got, []int64{made.Created}) {
		t.Errorf("%v, not %d", got, made.Created)
	}
	r.arrangedTimes(2)
}

func TestAWayBackFromAnUpdateForgetsWhatCameAfterIt(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.arranger = works()
	r.offered()
	r.done(r.update(), nil)
	if got := r.arranger.Restored(); len(got) != 0 {
		t.Error(got)
	}
	all := r.copies()
	made := all[slices.IndexFunc(all, func(c serverapps.ServerAppCopy) bool { return c.ID == r.ways()[0].Copy })].Created
	r.advance(time.Hour)
	r.done(r.m.GoBack(t.Context(), app, owner))
	if got := r.arranger.Restored(); !slices.Equal(got, []int64{made}) {
		t.Errorf("%v, made at %d", got, made)
	}
}

func TestAnOpeningAsksNothingAndFallsBackToThePassword(t *testing.T) {
	t.Parallel()
	s := &site{users: map[string]string{"anna": "of anna"}}
	r := demo(t, s.ServeHTTP)
	r.arranger = &serverapps.FakeArranger{}
	r.server()
	r.serve()
	r.installDemo(false)
	made := did[[]db.ServerAppSecret](t)(r.st.Q.ServerAppSecrets(t.Context(), "demo"))
	s.mu.Lock()
	s.users["owner"] = did[string](t)(r.stash.Value(t.Context(), made[0].Secret, "test"))
	s.mu.Unlock()
	ask := serverapps.Visit{Session: "a", Address: demoAt}
	if _, err := r.m.Enter(t.Context(), "demo", ask); !errors.Is(err, serverapps.ErrNoSignIn) {
		t.Error("nobody was asked", err)
	}
	broken := errors.New("broken")
	r.arranger.Set(func(f *serverapps.FakeArranger) {
		f.Is = serverapps.ServerAppOneSignIn{Way: spec.WayOIDC, State: serverapps.OneSignInOn}
		f.In = func(v serverapps.Visit) (serverapps.Entry, error) {
			return serverapps.Entry{Cookies: []string{"sid=round-" + v.Person}}, nil
		}
	})
	if is := did[serverapps.ServerAppSignIn](t)(r.m.SignIn(t.Context(), "demo", "a")); !is.Always {
		t.Errorf("%+v", is)
	}
	if e := r.enters(ask); !slices.Equal(e.Cookies, []string{"sid=round-"}) {
		t.Errorf("%+v", e)
	}
	if e := r.enters(serverapps.Visit{Person: "ben", Session: "b"}); !slices.Equal(e.Cookies, []string{"sid=round-ben"}) {
		t.Errorf("%+v", e)
	}
	r.arranger.Set(func(f *serverapps.FakeArranger) {
		f.In = func(serverapps.Visit) (serverapps.Entry, error) { return serverapps.Entry{}, broken }
	})
	if e := r.enters(ask); !slices.Equal(e.Cookies, []string{"sid=of-owner; Path=/"}) {
		t.Errorf("%+v", e)
	}
	if is := did[serverapps.ServerAppSignIn](t)(r.m.SignIn(t.Context(), "demo", "a")); is.Last != serverapps.SignInPassword {
		t.Errorf("%+v", is)
	}
	if _, err := r.m.Enter(t.Context(), "demo", serverapps.Visit{Person: "ben", Session: "b", Address: demoAt}); !errors.Is(err, broken) {
		t.Error("a member without a password hears why not", err)
	}
	r.arranger.Set(func(f *serverapps.FakeArranger) { f.In = nil })
	if e := r.enters(ask); !slices.Equal(e.Cookies, []string{"sid=of-owner; Path=/"}) {
		t.Errorf("%+v", e)
	}
}

type clients struct{ oidc.Service }

func (clients) Client(app string) (id, secret string) { return app, "the-secret-of-" + app }

func TestContainersGetTheSignInOnlyBesidePopcan(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.asked = clients{}
	r.server()
	set := map[string][]spec.Var{"web": {{Name: "ASK", Value: spec.Text{{Given: "PopcanSignInSecret"}}}}}
	p := spec.Plan{App: app, OneSignIn: &spec.OneSignIn{Way: spec.WayOIDC, Set: set}, Services: []spec.Service{{Name: "web"}}}
	on := r.m.WithSignIn(run.Slot{Plan: p, Given: map[string]string{"other": "x"}}, "")
	if !on.Plan.OneSignIn.Use || len(on.Plan.Services[0].Env) != 1 || p.OneSignIn.Use || len(on.Given) != 4 || on.Given["other"] != "x" {
		t.Errorf("%+v", on)
	}
	if on.Given["PopcanSignInSecret"] != "the-secret-of-notes" || on.Given["PopcanSignInClient"] != app || on.Given["PopcanSignInIssuer"] != oidc.Issuer {
		t.Errorf("%v", on.Given)
	}
	if far := r.m.WithSignIn(run.Slot{Plan: p}, attic); far.Plan.OneSignIn.Use || far.Given != nil {
		t.Errorf("on another server: %+v", far)
	}
	p.Services[0].Env = []spec.Var{{Name: "ASK"}}
	if taken := r.m.WithSignIn(run.Slot{Plan: p}, ""); taken.Plan.OneSignIn.Use || taken.Given != nil {
		t.Errorf("one of the owner: %+v", taken)
	}
	p.Services[0].Env = []spec.Var{{Name: "SCHEME", Value: spec.Text{{Given: "PopcanScheme"}}}}
	for address, want := range map[string]string{"": "http", firstAddress: "http", "https://notes.example.org": "https"} {
		if got := r.m.WithSignIn(run.Slot{Plan: p, Address: address}, attic).Given["PopcanScheme"]; got != want {
			t.Errorf("%q: %q", address, got)
		}
	}
}

func TestTheSecretOfTheSignInIsInNoLog(t *testing.T) {
	t.Parallel()
	r := arranging(t)
	r.asks(app, version("1"), nil)
	r.arrangedTimes(1)
	r.stop()
	r.asked = clients{}
	r.server()
	r.box.lines = []run.Line{{Service: "web", Text: "secret the-secret-of-notes"}}
	if lines := did[[]run.Line](t)(r.m.Logs(t.Context(), app, serverapps.ServerAppLogQuery{Most: 10})); len(lines) != 1 || strings.Contains(lines[0].Text, "the-secret") {
		t.Errorf("%+v", lines)
	}
}

func TestAReportSaysHowTheArrangementIs(t *testing.T) {
	t.Parallel()
	set := func(states ...serverapps.ServerAppSettingState) (out []serverapps.ServerAppSetting) {
		for _, s := range states {
			out = append(out, serverapps.ServerAppSetting{State: s})
		}
		return out
	}
	for want, is := range map[string]*serverapps.ServerAppOneSignIn{
		"":                                 nil,
		"works one-signin works settings ": {State: serverapps.OneSignInOn, Settings: set(serverapps.SettingDone, serverapps.SettingYours)},
		"fails one-signin fails settings ": {State: serverapps.OneSignInFails, Settings: set(serverapps.SettingDone, serverapps.SettingFailed)},
		"works settings ":                  {State: serverapps.OneSignInFails, Open: true, Settings: set(serverapps.SettingDone)},
		"works one-signin ":                {State: serverapps.OneSignInOn, Settings: set(serverapps.SettingDone, serverapps.SettingWanted)},
	} {
		var got strings.Builder
		for _, l := range serverapps.ProvedArranged(is) {
			got.WriteString(string(l.List) + " " + string(l.Code) + " ")
		}
		if got.String() != want {
			t.Errorf("%q, not %q", got.String(), want)
		}
	}
}
