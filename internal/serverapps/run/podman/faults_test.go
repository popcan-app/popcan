package podman

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// pair is an app with a page and a service at its side.
func pair(app string, needs ...spec.Need) spec.Plan {
	p := once(app, &spec.Web{Service: "web", Port: 80}, spec.RestartUnasked)
	side := p.Services[0]
	side.Name = "side"
	p.Services[0].Needs = needs
	p.Services, p.Order = append(p.Services, side), []string{"side", "web"}
	return p
}

func (r *Runtime) well(app string, services ...string) {
	for _, name := range services {
		r.set(r.one(r.live(app), name), func(s *service) { s.state = run.Healthy })
	}
}

func (p *podmans) checked(app, service, answer string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := named(app, "m", service)
	p.all[n].Labels[labelCheck] = "30s"
	p.health[n] = answer
}

func TestOneCrashIsNoFailure(t *testing.T) {
	t.Parallel()
	r, e := watched(t, once("unifi", nil, spec.RestartUnasked))
	now := time.Now()
	r.c.Now = func() time.Time { return now }
	r.turnOf(t, "unifi")
	for range manyEnds - 1 {
		e.ends("unifi", "web", 14)
		if s := r.turnOf(t, "unifi"); s.State != run.Starting || s.Why != "" || s.Services[0].State != run.Starting || s.Services[0].Exit != 14 {
			t.Fatalf("while its restart is due: %+v", s)
		}
	}
	now = now.Add(time.Minute)
	if r.turnOf(t, "unifi"); e.started() != "web web web" {
		t.Error("it was not started again")
	}
	r.well("unifi", "web")
	if s := r.stateOf(t, "unifi"); s.State != run.Healthy {
		t.Fatalf("%+v", s)
	}
}

func TestAServiceOthersWaitForMayCrashOnce(t *testing.T) {
	t.Parallel()
	r, e := watched(t, pair("unifi", spec.Need{Service: "side", Until: spec.Healthy}))
	if err := r.put("unifi", func(x *record) { x.Wanted = false }); err != nil {
		t.Fatal(err)
	}
	e.checked("unifi", "side", "starting")
	e.mu.Lock()
	e.crash = named("unifi", "m", "side")
	e.mu.Unlock()
	if err := r.Start(t.Context(), "unifi", 0, 0); err != nil {
		t.Fatal(err)
	}
	if got := e.started(); got != "side side web" {
		t.Errorf("%q", got)
	}
}

func TestOnlyTheServiceThatEndsIsGivenUp(t *testing.T) {
	t.Parallel()
	r, e := watched(t, pair("dify"))
	now, said := time.Now(), []Event{}
	r.c.Now, r.c.Said = func() time.Time { return now }, func(e Event) { said = append(said, e) }
	r.turnOf(t, "dify")
	r.well("dify", "web")
	for range manyEnds {
		e.ends("dify", "side", 1)
		r.turnOf(t, "dify")
		now = now.Add(time.Minute)
		r.turnOf(t, "dify")
	}
	runs := func(when string) {
		t.Helper()
		s := r.stateOf(t, "dify")
		if s.State != run.Healthy || s.Why != "" || s.Services[0].State != run.Healthy || s.Services[1].State != run.Failing || !r.record("dify").Wanted {
			t.Fatalf("%s: %+v", when, s)
		}
	}
	r.well("dify", "web")
	runs("given up")
	if len(said) != 1 || said[0].Code != Crashed || said[0].Service != "side" {
		t.Errorf("%+v", said)
	}
	e.started()
	r.turnOf(t, "dify")
	r.setAway(true)
	r.setAway(false)
	r.turnOf(t, "dify")
	r.well("dify", "web")
	if runs("after a restart of the server"); e.started() != "" {
		t.Error("it was started again by itself")
	}
	r.set(r.one(r.live("dify"), "web"), func(s *service) { s.state = run.Failing })
	if s := r.stateOf(t, "dify"); s.State != run.Failing {
		t.Fatalf("its page does not answer: %+v", s)
	}
	if err := errors.Join(r.Stop(t.Context(), "dify", 0), r.Start(t.Context(), "dify", 0, 0)); err != nil {
		t.Fatal(err)
	}
	if got := e.started(); got != "side web" {
		t.Errorf("the owner starts it: %q", got)
	}
}

func TestASlowPageIsWaitedForWithoutTheServiceAtItsSide(t *testing.T) {
	t.Parallel()
	r, e := watched(t, pair("dify"))
	now := time.Now()
	r.c.Now = func() time.Time { return now }
	r.turnOf(t, "dify")
	for range manyEnds {
		e.ends("dify", "side", 1)
		r.turnOf(t, "dify")
		now = now.Add(time.Minute)
		r.turnOf(t, "dify")
	}
	if s := r.stateOf(t, "dify"); !r.record("dify").lost("side") || s.State != run.Starting || s.Why != "" || s.Services[1].State != run.Failing {
		t.Fatalf("%+v", s)
	}
}

func TestAnotherPlanForgetsTheInnerHost(t *testing.T) {
	t.Parallel()
	r, _ := watched(t, pair("dify"))
	p, err := r.f.plan("dify", r.record("dify").Runs)
	if err != nil {
		t.Fatal(err)
	}
	for _, next := range []string{r.record("dify").Runs, "other"} {
		if err := errors.Join(r.put("dify", func(x *record) { x.Host, x.Next = "localhost:80", next }), r.want("dify", p, true, time.Time{})); err != nil {
			t.Fatal(err)
		}
		if got := r.record("dify").Host != ""; got != (next != "other") {
			t.Errorf("%s: %v", next, got)
		}
	}
}

func TestTheServiceOfThePageTakesTheAppWithIt(t *testing.T) {
	t.Parallel()
	r, e := watched(t, pair("dify"))
	now := time.Now()
	r.c.Now = func() time.Time { return now }
	for range manyEnds {
		r.turnOf(t, "dify")
		e.ends("dify", "web", 1)
		r.turnOf(t, "dify")
		now = now.Add(time.Minute)
	}
	if s := r.stateOf(t, "dify"); s.State != run.Failing || s.Why != run.WhyEnded || r.record("dify").Wanted {
		t.Fatalf("%+v", s)
	}
}

func TestACheckWithoutItsProgramIsNone(t *testing.T) {
	t.Parallel()
	for said, state := range map[string]run.State{"/bin/sh: 1: curl: not found\n": run.Healthy, "curl: (7) Failed to connect\n": run.Failing} {
		r, e := watched(t, once("tasking", nil, spec.RestartUnasked))
		now := time.Now()
		r.c.Now = func() time.Time { return now }
		e.output, e.test = said, []string{"CMD-SHELL", "curl -f http://localhost || exit 1"}
		e.checked("tasking", "web", "unhealthy")
		for range 4 {
			r.turnOf(t, "tasking")
			now = now.Add(time.Minute)
		}
		if s := r.stateOf(t, "tasking"); s.State != state {
			t.Errorf("%q: %+v", said, s)
		}
	}
}

func TestAnEngineThatRefusesEverythingIsNoFaultOfTheApp(t *testing.T) {
	t.Parallel()
	r, e := watched(t, once("one", nil, spec.RestartUnasked), once("two", nil, spec.RestartUnasked))
	x := r.record("one")
	p, err := r.f.plan("one", x.Runs)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	r.c.Now = func() time.Time { return now }
	r.turnOf(t, "two")
	e.broken["init"] = "lstat merged/home: permission denied"
	if err := r.tend(t.Context(), r.live("one"), p, "m"); errors.Is(err, run.ErrEngine) || !errors.Is(err, run.ErrUnavailable) {
		t.Fatal("the engine starts other things", err)
	}
	e.broken["start"] = e.broken["init"]
	now = now.Add(pause)
	if err := r.tend(t.Context(), r.live("one"), p, "m"); !errors.Is(err, run.ErrEngine) || errors.Is(err, run.ErrUnavailable) {
		t.Fatal(err)
	}
	if s := r.stateOf(t, "one"); s.State != run.Failing || s.Why != run.WhyEngine {
		t.Fatalf("%+v", s)
	}
	e.ends("two", "web", 1)
	two, err := r.f.plan("two", r.record("two").Runs)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 * manyEnds {
		_ = r.tend(t.Context(), r.live("two"), two, "m")
		now = now.Add(time.Minute)
	}
	if s := r.stateOf(t, "two"); s.State != run.Failing || s.Why != run.WhyEngine || !r.record("two").Wanted {
		t.Fatalf("a service that ended meanwhile: %+v", s)
	}
	e.mu.Lock()
	clear(e.broken)
	left := []string{}
	for n, c := range e.all {
		if c.Labels[labelRole] == roleHelper {
			left = append(left, n)
		}
	}
	e.mu.Unlock()
	if len(left) > 0 {
		t.Error("left behind", left)
	}
	for _, app := range []string{"one", "two"} {
		if s := r.turnOf(t, app); s.State != run.Starting || s.Why != "" {
			t.Errorf("the engine is well again: %+v", s)
		}
	}
	if err := r.Stop(t.Context(), "one", 0); err != nil {
		t.Fatal(err)
	}
	e.broken["init"], e.broken["start"] = "no", "no"
	if err := r.Start(t.Context(), "one", 0, 0); !errors.Is(err, run.ErrEngine) {
		t.Error(err)
	}
}
