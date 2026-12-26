package podman

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func offline(t *testing.T, dir string) *Runtime {
	t.Helper()
	r, err := New(Config{Dir: dir, Memory: filepath.Join(dir, "memory")})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestWithoutTheNumberOfRootNothingIsAsked(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := offline(t, dir)
	if _, err := r.State(t.Context()); !errors.Is(err, run.ErrUnavailable) {
		t.Fatal(err)
	}
	for text, want := range map[string]int64{"memory=1000\n": 1000, "memory=0\n": 0, "memory=-5": 0, "1000": 0, "memory=x": 0, "": 0} {
		if err := os.WriteFile(r.c.Memory, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if n, ok := r.memory(); ok != (want > 0) || ok && n != want {
			t.Errorf("%q: %d %v", text, n, ok)
		}
	}
}

func TestAnAppHasToFitBesideTheOthers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := offline(t, dir)
	if err := os.WriteFile(r.c.Memory, []byte("memory=100000000"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := runtest.Bench{}
	one, two := b.Plan("one", "1"), b.Plan("two", "1")
	hash, err := spec.Hash(one)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(r.f.putPlan(one, hash), r.room(two), r.put("one", func(x *record) { x.Runs, x.Wanted = hash, true }), r.room(one)); err != nil {
		t.Fatal(err)
	}
	var short run.Short
	if err := r.room(two); !errors.Is(err, run.ErrMemory) || !errors.As(err, &short) || short.Missing != 2*64<<20-100_000_000 {
		t.Fatal(err, short)
	}
	again := offline(t, dir)
	if x := again.record("one"); !x.Wanted || x.Runs != hash || again.kept.Salt != r.kept.Salt {
		t.Errorf("after a restart: %+v", x)
	}
}

func TestNoSecretIsKeptBesideTheApps(t *testing.T) {
	t.Parallel()
	s := run.Slot{Plan: runtest.Bench{}.Plan("one", "1"), Secrets: map[string]string{"stash:one/KEY": "s3cret"}}
	s.Plan.Secrets = []spec.Secret{{Name: "KEY", Ref: "stash:one/KEY"}}
	s.Plan.Configs = []spec.Config{{Name: "c", Content: spec.Text{{Text: "a="}, {Secret: "stash:one/KEY"}}}}
	x := &s.Plan.Services[0]
	x.Env = append(x.Env, spec.Var{Name: "KEY", Value: spec.Text{{Text: "p-"}, {Secret: "stash:one/KEY"}}})
	x.Mounts = append(x.Mounts, spec.Mount{Kind: spec.FromConfig, Name: "c", Target: "/c"})
	r := offline(t, t.TempDir())
	var secrets []string
	c := r.service(s, "m", *x, imageConfig{ID: "id"}, func(v string) string { secrets = append(secrets, v); return "name" })
	if !slices.Equal(secrets, []string{"p-s3cret", "a=s3cret"}) || c.SecretEnv["KEY"] != "name" || c.Env["VERSION"] != "1" || len(c.Env) != 1 {
		t.Errorf("%q %+v", secrets, c)
	}
	if a, b := mark("salt", "h", s), mark("other", "h", s); a == b || strings.Contains(a, "s3cret") {
		t.Error("the mark tells", a, b)
	}
	was := mark("salt", "h", s)
	s.Secrets["stash:one/KEY"] = "other"
	if mark("salt", "h", s) == was {
		t.Error("another password changes nothing")
	}
}

func TestWordsAndChecks(t *testing.T) {
	t.Parallel()
	text := func(ss ...string) []spec.Text {
		out := []spec.Text{}
		for _, s := range ss {
			out = append(out, spec.Plain(s))
		}
		return out
	}
	i := imageConfig{}
	i.Config.Entrypoint, i.Config.Cmd = []string{"/entry"}, []string{"serve"}
	for want, x := range map[string]spec.Service{
		"/entry serve": {}, "/entry other": {Command: text("other")}, "/entry": {Command: text()}, "sh": {Entrypoint: text("sh")}, "sh -c x": {Entrypoint: text("sh"), Command: text("-c", "x")},
	} {
		if got := strings.Join(words(x, i, nil), " "); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if health(spec.Service{}, i, nil) != nil || health(spec.Service{Health: &spec.Health{Interval: time.Second}}, i, nil) != nil {
		t.Error("a check out of nothing")
	}
	i.Config.Healthcheck = &healthConfig{Test: []string{"CMD", "x"}, Interval: time.Minute}
	if h := health(spec.Service{Health: &spec.Health{Retries: 7}}, i, nil); h == nil || h.Interval != time.Minute || h.Retries != 7 || h.Timeout != checkTimeout {
		t.Errorf("%+v", h)
	}
	if health(spec.Service{Health: &spec.Health{Off: true}}, i, nil) != nil {
		t.Error("a check that is off")
	}
	for s, want := range map[string]int{"SIGTERM": 15, "INT": 2, "9": 9, "RTMIN+3": 37, "SIGRTMAX-1": 63, "": 0, "NONSENSE": 0} {
		if got := signal(s); got != want {
			t.Errorf("%s: %d", s, got)
		}
	}
}

func TestNoAppHasTheNetworkOfAnother(t *testing.T) {
	t.Parallel()
	seen := map[string]string{}
	for _, app := range []string{"a", "a-closed", "a-closed-closed"} {
		for _, exit := range []spec.Exit{spec.Direct, ""} {
			n := network(spec.Plan{App: app, Network: spec.Network{Exit: exit}})
			if other := seen[n]; other != "" || networks(app)[0] != n && networks(app)[1] != n {
				t.Errorf("%s of %s is also of %q", n, app, other)
			}
			seen[n] = app
		}
	}
}

func TestAStopThatWasCutOffIsFinished(t *testing.T) {
	t.Parallel()
	c := func(app, mark, state string) map[string]found {
		return map[string]found{"c": {State: state, Labels: map[string]string{labelApp: app, labelMark: mark}}}
	}
	stopped := record{RunsMark: "m"}
	if !leftover(c("a", "m", "running"), "a", stopped) {
		t.Error("it runs on")
	}
	for name, got := range map[string]bool{
		"it should run": leftover(c("a", "m", "running"), "a", record{RunsMark: "m", Wanted: true}),
		"it ended":      leftover(c("a", "m", "exited"), "a", stopped),
		"another app":   leftover(c("b", "m", "running"), "a", stopped),
		"another one":   leftover(c("a", "n", "running"), "a", stopped),
		"it never ran":  leftover(c("a", "", "running"), "a", record{}),
	} {
		if got {
			t.Error(name)
		}
	}
}

func TestAConnectionBringsNoShortNameAlong(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 60)
	for service, want := range map[string]string{"db": "db.two", "My_db.1": "my-db-1.two", "_": "app.two", long: long + ".two", long + "a": ""} {
		if got := hostname("two", service); got != want {
			t.Errorf("%s: %q, want %q", service, got, want)
		}
	}
	one, other := spec.Connection{From: "web", App: "two", Service: "db"}, spec.Connection{From: "web", App: "two", Service: "web"}
	if link("one", one) == link("one", other) || link("one", one) == link("three", one) || known(one) != "db.two" {
		t.Error("two connections share a network")
	}
}

func TestAMachineWithLessMemoryLeavesTheLastAppsOff(t *testing.T) {
	t.Parallel()
	r := offline(t, t.TempDir())
	if err := os.WriteFile(r.c.Memory, []byte("memory=150000000"), 0o600); err != nil {
		t.Fatal(err)
	}
	began := time.Unix(1_800_000_000, 0)
	for i, name := range []string{"first", "second", "third", "runs"} {
		p := runtest.Bench{}.Plan(name, "1")
		hash, err := spec.Hash(p)
		if err != nil {
			t.Fatal(err)
		}
		since := began.Add(time.Duration(i) * time.Hour)
		if err := errors.Join(r.f.putPlan(p, hash), r.put(name, func(x *record) {
			x.Next, x.Runs, x.NextMark, x.RunsMark, x.Wanted, x.Since = hash, hash, "m", "m", true, since
		})); err != nil {
			t.Fatal(err)
		}
	}
	there := map[string]found{"c": {State: "running", Labels: map[string]string{labelApp: "runs", labelMark: "m", labelRole: roleService}}}
	if err := r.fit(there); err != nil {
		t.Fatal(err)
	}
	for name, stays := range map[string]bool{"first": true, "second": false, "third": false, "runs": true} {
		x := r.record(name)
		if x.Wanted != stays {
			t.Errorf("%s: %+v", name, x)
		}
		if s := r.state(name, x, there); !stays && (s.State != run.Failing || s.Why != run.WhyRoom) {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

func TestOnlyAnAppThatGrewIsStoppedForTheDisk(t *testing.T) {
	t.Parallel()
	before := map[string]int64{"photos": 80 << 30, "notes": 1 << 20, "probe": 1 << 20}
	all := []string{"notes", "photos", "probe"}
	for name, x := range map[string]struct {
		now  map[string]int64
		want string
	}{
		"the one that grew":     {map[string]int64{"photos": 80<<30 + 100<<20, "notes": 2 << 20, "probe": 9 << 30}, "probe"},
		"nobody grew by much":   {map[string]int64{"photos": 80 << 30, "notes": 3 << 20, "probe": 1 << 20}, ""},
		"no measurement of now": {nil, "photos"},
	} {
		if got := largest(all, before, x.now); got != x.want {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := largest(all[:1], before, map[string]int64{"probe": 9 << 30}); got != "" {
		t.Error("an app that does not run", got)
	}
}
