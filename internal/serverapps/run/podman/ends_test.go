package podman

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// podmans answers as far as the watch of apps without folders asks.
type podmans struct {
	mu     sync.Mutex
	all    map[string]found
	starts []string
	broken map[string]string
	// health is what the check of a container answers, output what it wrote.
	health map[string]string
	output string
	// crash is a container that ends with 14 right after its first start.
	crash string
	test  []string
	// torn is how often a log is read while its last line is being written.
	torn int
}

func (p *podmans) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, path, ok := strings.Cut(q.URL.Path, "/libpod/")
	if !ok {
		_, _ = io.WriteString(w, `{"Components":[{"Name":"Podman Engine"}]}`)
		return
	}
	parts := strings.Split(path, "/")
	if path == "images/own/json" {
		_, _ = io.WriteString(w, "{}")
		return
	}
	if path == "networks/json" || path == "secrets/json" {
		_, _ = io.WriteString(w, "[]")
		return
	}
	if path == "containers/create" {
		var c container
		_ = json.NewDecoder(q.Body).Decode(&c)
		p.all[c.Name] = found{Names: []string{c.Name}, State: "created", Labels: c.Labels}
		return
	}
	if q.Method == http.MethodDelete {
		delete(p.all, parts[len(parts)-1])
		return
	}
	if path == "containers/json" {
		_ = json.NewEncoder(w).Encode(slices.Collect(func(yield func(found) bool) {
			for _, c := range p.all {
				if !yield(c) {
					return
				}
			}
		}))
		return
	}
	if q.Method == http.MethodDelete && len(parts) == 2 {
		delete(p.all, parts[1])
		return
	}
	if len(parts) != 3 || parts[0] != "containers" {
		http.NotFound(w, q)
		return
	}
	c, ok := p.all[parts[1]]
	if !ok {
		http.NotFound(w, q)
		return
	}
	if parts[2] == "logs" && p.torn > 0 {
		p.torn--
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"unable to read log file: 'oken=piece' is not a valid container log line"}`)
		return
	}
	if why := p.broken[parts[2]]; why != "" {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": why})
		return
	}
	switch parts[2] {
	case "start":
		if name := c.Labels[labelService]; name != "" {
			p.starts = append(p.starts, name)
		}
		c.State, c.ExitCode, c.StartedAt = "running", 0, time.Now().Unix()
		if parts[1] == p.crash {
			c.State, c.ExitCode, p.crash = "exited", 14, ""
			p.health[parts[1]] = "healthy"
		}
	case "stop":
		c.State = "exited"
	case "json":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Config": map[string]any{"Healthcheck": map[string]any{"Test": p.test}},
			"State":  map[string]any{"ExitCode": c.ExitCode, "Health": map[string]any{"Log": []any{map[string]any{"Output": p.output}}}},
		})
	case "logs":
		_, _ = io.WriteString(w, "{}")
	case "healthcheck":
		_ = json.NewEncoder(w).Encode(map[string]any{"Status": p.health[parts[1]]})
	}
	p.all[parts[1]] = c
}

func (p *podmans) ends(app, service string, code int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := named(app, "m", service)
	c := p.all[n]
	c.State, c.ExitCode = "exited", code
	p.all[n] = c
}

func (p *podmans) started() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := strings.Join(p.starts, " ")
	p.starts = nil
	return out
}

func watched(t *testing.T, plans ...spec.Plan) (*Runtime, *podmans) {
	t.Helper()
	r := offline(t, t.TempDir())
	if err := os.WriteFile(r.c.Memory, []byte("memory=1000000000"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := &podmans{all: map[string]found{}, broken: map[string]string{}, health: map[string]string{}}
	s := httptest.NewServer(e)
	t.Cleanup(s.Close)
	r.e = engine.New(s.URL)
	for _, p := range plans {
		hash, err := spec.Hash(p)
		if err := errors.Join(err, r.f.putPlan(p, hash, nil), r.put(p.App, func(x *record) {
			x.Next, x.Runs, x.NextMark, x.RunsMark, x.Wanted, x.Memory = hash, hash, "m", "m", true, p.Memory()
		})); err != nil {
			t.Fatal(err)
		}
		for _, v := range p.Services {
			n := named(p.App, "m", v.Name)
			e.all[n] = found{Names: []string{n}, State: "exited", Labels: map[string]string{labelApp: p.App, labelMark: "m", labelRole: roleService, labelService: v.Name}}
		}
		if piped(p) {
			n := named(p.App, "m", "-pipe")
			e.all[n] = found{Names: []string{n}, State: "running", Labels: map[string]string{labelApp: p.App, labelMark: "m", labelRole: rolePipe}}
		}
	}
	return r, e
}

func once(app string, web *spec.Web, when spec.RestartWhen) spec.Plan {
	p := runtest.Bench{}.Plan(app, "1")
	p.Folders, p.Services[0].Mounts, p.Web = nil, nil, web
	p.Services[0].Restart = spec.Restart{When: when}
	return p
}

func (r *Runtime) turnOf(t *testing.T, app string) run.AppState {
	t.Helper()
	x := r.record(app)
	p, err := r.f.plan(app, x.Runs)
	if err != nil {
		t.Fatal(err)
	}
	if x.Wanted {
		if err := r.tend(t.Context(), r.live(app), p, x.RunsMark); err != nil {
			t.Fatal(err)
		}
	}
	return r.stateOf(t, app)
}

func (r *Runtime) stateOf(t *testing.T, app string) run.AppState {
	t.Helper()
	all, err := r.State(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range all {
		if s.App == app {
			return s
		}
	}
	t.Fatal("no state of", app)
	return run.AppState{}
}

func TestOnlyWhatEndedByItselfIsFinished(t *testing.T) {
	t.Parallel()
	r, e := watched(t, once("site", &spec.Web{Service: "web", Port: 80}, spec.RestartNever))
	if s := r.turnOf(t, "site"); e.started() != "web" || s.State != run.Starting {
		t.Fatalf("after a stop of the machine: %+v", s)
	}
	r.setAway(true)
	e.ends("site", "web", 0)
	r.setAway(false)
	if s := r.turnOf(t, "site"); e.started() != "web" || s.State != run.Starting {
		t.Fatalf("after another stop of the machine: %+v", s)
	}
	e.ends("site", "web", 0)
	if s := r.turnOf(t, "site"); e.started() != "" || s.State != run.Failing || s.Why != run.WhyEnded || s.Services[0].State != run.Stopped {
		t.Fatalf("the service of its page ended by itself: %+v", s)
	}
	r.setAway(true)
	r.setAway(false)
	if s := r.turnOf(t, "site"); e.started() != "" || s.State != run.Failing || s.Why != run.WhyEnded {
		t.Fatalf("a restart of the server later: %+v", s)
	}
	if err := r.Start(t.Context(), "site", 0, 0); err != nil {
		t.Fatal(err)
	}
	if s := r.stateOf(t, "site"); e.started() != "web" || s.State != run.Starting {
		t.Fatalf("the owner starts it: %+v", s)
	}
}

func TestALogIsReadAgainWhenALineWasHalfWritten(t *testing.T) {
	t.Parallel()
	r, e := watched(t, once("job", nil, spec.RestartNever))
	var said strings.Builder
	r.log = slog.New(slog.NewTextHandler(&said, nil))
	for torn, want := range map[int]error{tornTries - 1: nil, tornTries: run.ErrUnavailable} {
		e.mu.Lock()
		e.torn = torn
		e.mu.Unlock()
		res, err := r.askLogs(t.Context(), named("job", "m", "web"), nil)
		if !errors.Is(err, want) {
			t.Errorf("%d times: %v", torn, err)
		}
		if err == nil {
			_ = res.Body.Close()
		}
	}
	if said.Len() != 0 {
		t.Errorf("a piece of the app's log is in the log of Popcan: %s", said.String())
	}
}

func TestAnAppWithNothingLeftToDoIsNotHealthy(t *testing.T) {
	t.Parallel()
	r, e := watched(t, once("job", nil, spec.RestartNever))
	r.turnOf(t, "job")
	e.ends("job", "web", 0)
	if s := r.turnOf(t, "job"); s.State != run.Failing || s.Why != run.WhyEnded {
		t.Fatalf("%+v", s)
	}
}

func TestAJobThatIsDoneLeavesTheAppHealthy(t *testing.T) {
	t.Parallel()
	p := once("shop", nil, spec.RestartUnasked)
	job := p.Services[0]
	job.Name, job.Restart.When = "job", spec.RestartNever
	p.Services, p.Order = append(p.Services, job), []string{"job", "web"}
	r, e := watched(t, p)
	r.turnOf(t, "shop")
	e.ends("shop", "job", 0)
	r.turnOf(t, "shop")
	r.set(r.one(r.live("shop"), "web"), func(s *service) { s.state = run.Healthy })
	if s := r.stateOf(t, "shop"); s.State != run.Healthy || s.Services[1].State != run.Stopped || !r.record("shop").done("job") {
		t.Fatalf("%+v", s)
	}
	e.ends("shop", "job", 1)
	if err := r.put("shop", func(x *record) { x.setDone("job", false) }); err != nil {
		t.Fatal(err)
	}
	r.set(r.one(r.live("shop"), "job"), func(s *service) { s.state = run.Starting })
	r.turnOf(t, "shop")
	if s := r.stateOf(t, "shop"); s.State != run.Failing || s.Why != run.WhyEnded || s.Services[1].Exit != 1 {
		t.Fatalf("a job that failed: %+v", s)
	}
}

func TestAnAppThatIsGivenUpHasEnded(t *testing.T) {
	t.Parallel()
	r, e := watched(t, once("loop", nil, spec.RestartUnasked))
	now := time.Now()
	r.c.Now = func() time.Time { return now }
	for range manyEnds {
		r.turnOf(t, "loop")
		e.ends("loop", "web", 0)
		r.turnOf(t, "loop")
		now = now.Add(time.Minute)
	}
	if s := r.stateOf(t, "loop"); s.State != run.Failing || s.Why != run.WhyEnded || r.record("loop").Wanted {
		t.Fatalf("%+v", s)
	}
}

func TestAPlanThatCannotBeReadCostsItsAppAlone(t *testing.T) {
	t.Parallel()
	good, bad := once("good", nil, spec.RestartUnasked), once("bad", nil, spec.RestartUnasked)
	r, e := watched(t, good, bad)
	r.turnOf(t, "good")
	r.turnOf(t, "bad")
	if err := os.WriteFile(r.c.Dir+"/apps/bad/"+r.record("bad").Runs+".json", []byte(`{"app":"bad","later":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := r.stateOf(t, "bad"); s.State != run.Failing || s.Why != run.WhyPlan || len(s.Services) != 1 || s.Memory != bad.Memory() {
		t.Fatalf("%+v", s)
	}
	if s := r.stateOf(t, "good"); s.State != run.Starting {
		t.Fatalf("%+v", s)
	}
	if err := r.room(once("third", nil, spec.RestartUnasked)); err != nil {
		t.Error("no other app has room", err)
	}
	if err := os.WriteFile(r.c.Memory, []byte("memory=150000000"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.room(once("third", nil, spec.RestartUnasked)); !errors.Is(err, run.ErrMemory) {
		t.Error("its room is not counted", err)
	}
	if err := r.Stop(t.Context(), "bad", 0); err != nil {
		t.Fatal(err)
	}
	if s := r.stateOf(t, "bad"); s.State != run.Stopped || s.Why != run.WhyPlan || e.all[named("bad", "m", "web")].runs() {
		t.Fatalf("%+v", s)
	}
}

func TestAnAppWithoutRoomComesBackWhenItFits(t *testing.T) {
	t.Parallel()
	r, _ := watched(t, once("a", nil, spec.RestartUnasked), once("b", nil, spec.RestartUnasked), once("c", nil, spec.RestartUnasked))
	now := time.Unix(1_800_000_000, 0)
	r.c.Now = func() time.Time { return now }
	for i, n := range []string{"a", "b", "c"} {
		if err := r.put(n, func(x *record) { x.Since = now.Add(time.Duration(i-9) * time.Hour) }); err != nil {
			t.Fatal(err)
		}
	}
	size := func(text string) {
		t.Helper()
		if err := os.WriteFile(r.c.Memory, []byte("memory="+text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runs := func(want string) {
		t.Helper()
		if err := r.back(); err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, n := range []string{"a", "b", "c"} {
			if r.record(n).Wanted {
				got = append(got, n)
			}
		}
		if strings.Join(got, "") != want {
			t.Fatalf("%q, want %q", got, want)
		}
	}
	size("70000000")
	if err := r.fit(nil); err != nil {
		t.Fatal(err)
	}
	runs("a")
	size("140000000")
	runs("ab")
	if err := r.Stop(t.Context(), "a", 0); err != nil {
		t.Fatal(err)
	}
	runs("b")
	now = now.Add(roomAfter)
	runs("bc")
	size("1000000000")
	runs("bc")
}

func TestWhatKeepsAnAppFromComingUpIsSaid(t *testing.T) {
	t.Parallel()
	r, e := watched(t, once("one", nil, spec.RestartUnasked))
	e.broken["init"] = "write /x: no space left on device"
	x := r.record("one")
	p, err := r.f.plan("one", x.Runs)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.tend(t.Context(), r.live("one"), p, "m"); !errors.Is(err, run.ErrDisk) {
		t.Fatal(err)
	}
	if s := r.stateOf(t, "one"); s.State != run.Failing || s.Why != run.WhyDisk {
		t.Fatalf("%+v", s)
	}
}

func TestACheckThatCannotBeAskedIsNoGoodAnswer(t *testing.T) {
	t.Parallel()
	r, e := watched(t, once("one", nil, spec.RestartUnasked))
	n := named("one", "m", "web")
	c := e.all[n]
	c.State, c.Labels[labelCheck] = "running", "30s"
	e.all[n] = c
	now := time.Now()
	r.c.Now = func() time.Time { return now }
	r.turnOf(t, "one")
	r.set(r.one(r.live("one"), "web"), func(s *service) { s.state = run.Healthy })
	e.broken["healthcheck"] = "no such command"
	for range 4 {
		now = now.Add(time.Minute)
		r.turnOf(t, "one")
	}
	if s := r.stateOf(t, "one"); s.State != run.Failing {
		t.Fatalf("%+v", s)
	}
}

func TestLocalhostIsOneAddress(t *testing.T) {
	t.Parallel()
	p := once("one", nil, spec.RestartUnasked)
	p.Services[0].Hosts = []spec.Host{{Name: "other", Address: "192.0.2.1"}}
	c := offline(t, t.TempDir()).service(ground{}, run.Slot{Plan: p}, "m", p.Services[0], imageConfig{}, nil)
	if !slices.Equal(c.Hosts, []string{"localhost:127.0.0.1", "other:192.0.2.1"}) {
		t.Errorf("%q", c.Hosts)
	}
}

func TestAStateReadBesideAnEndIsNoFailure(t *testing.T) {
	t.Parallel()
	p := once("shop", nil, spec.RestartUnasked)
	job := p.Services[0]
	job.Name, job.Restart.When = "job", spec.RestartNever
	p.Services, p.Order = append(p.Services, job), []string{"job", "web"}
	r, e := watched(t, p)
	r.turnOf(t, "shop")
	before := r.record("shop")
	e.ends("shop", "job", 0)
	r.turnOf(t, "shop")
	there, err := r.list(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if s := r.state("shop", before, there); s.State != run.Starting || s.Why != "" {
		t.Errorf("%+v", s)
	}
	if err := r.put("shop", func(x *record) { x.setDone("job", false) }); err != nil {
		t.Fatal(err)
	}
	if r.turnOf(t, "shop"); !r.record("shop").done("job") {
		t.Error("an end that could not be written down is forgotten")
	}
}

func TestAnAppThatIsDoneHoldsUpNoOther(t *testing.T) {
	t.Parallel()
	r, _ := watched(t, once("done", nil, spec.RestartNever), once("waits", nil, spec.RestartUnasked))
	if err := r.put("done", func(x *record) { x.setDone("web", true) }); err != nil {
		t.Fatal(err)
	}
	if got := r.next(r.records(), nil); !slices.Equal(got, []string{"waits"}) {
		t.Errorf("%q", got)
	}
}

func TestAStartThatFailsMakesNothingDone(t *testing.T) {
	t.Parallel()
	r, e := watched(t, once("site", &spec.Web{Service: "web", Port: 80}, spec.RestartNever))
	r.turnOf(t, "site")
	e.ends("site", "web", 0)
	r.turnOf(t, "site")
	e.started()
	e.broken["init"] = "busy"
	if err := r.Start(t.Context(), "site", 0, 0); err == nil {
		t.Fatal("it started")
	}
	delete(e.broken, "init")
	if s := r.turnOf(t, "site"); e.started() != "web" || s.State != run.Starting {
		t.Errorf("%+v", s)
	}
}

func TestWhatLeftOrWasOnTrialDoesNotComeBackWithTheRoom(t *testing.T) {
	t.Parallel()
	r, _ := watched(t, once("a", nil, spec.RestartUnasked), once("b", nil, spec.RestartUnasked), once("c", nil, spec.RestartUnasked))
	now := time.Unix(1_800_000_000, 0)
	r.c.Now = func() time.Time { return now }
	for i, n := range []string{"a", "b", "c"} {
		if err := r.put(n, func(x *record) {
			if x.Since = now.Add(time.Duration(i-9) * time.Hour); n == "b" {
				x.Until = now.Add(time.Hour)
			}
		}); err != nil {
			t.Fatal(err)
		}
	}
	size := func(text string) {
		if err := os.WriteFile(r.c.Memory, []byte("memory="+text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	size("70000000")
	if err := r.fit(nil); err != nil {
		t.Fatal(err)
	}
	if b, c := r.record("b"), r.record("c"); b.Wanted || b.GaveUp != "" || !b.Until.IsZero() || c.GaveUp != NoRoom {
		t.Fatalf("%+v %+v", b, c)
	}
	size("1000000000")
	now = now.Add(roomAfter)
	if err := errors.Join(r.Belong("another"), r.back()); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a", "b", "c"} {
		if x := r.record(n); x.Wanted || x.GaveUp != "" || !x.Before {
			t.Errorf("%s: %+v", n, x)
		}
	}
}

func TestOnlyAnOldContainerOfACopyIsForgotten(t *testing.T) {
	t.Parallel()
	r, e := watched(t)
	never := time.Time{}.Unix()
	for name, c := range map[string]found{
		"begins":  {State: "created", Created: time.Now(), StartedAt: never},
		"runs":    {State: "running", Created: time.Now().Add(-time.Hour), StartedAt: time.Now().Unix()},
		"left":    {State: "created", Created: time.Now().Add(-carryMost - time.Hour), StartedAt: never},
		"too old": {State: "running", Created: time.Now().Add(-carryMost - time.Hour), StartedAt: time.Now().Unix()},
	} {
		c.Names, c.Labels = []string{name}, map[string]string{labelRole: roleCarry}
		e.all[name] = c
	}
	there, err := r.list(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	r.tidy(t.Context(), there)
	if left := slices.Sorted(maps.Keys(e.all)); !slices.Equal(left, []string{"begins", "runs"}) {
		t.Errorf("%q", left)
	}
}
