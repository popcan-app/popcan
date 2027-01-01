package podman

import (
	"context"
	"errors"
	"io"
	"io/fs"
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

type mine struct{}

func (mine) ID(context.Context) (string, error)          { return "own", nil }
func (mine) Save(context.Context) (io.ReadCloser, error) { return nil, errors.ErrUnsupported }

func offline(t *testing.T, dir string) *Runtime {
	t.Helper()
	r, err := New(Config{Dir: dir, Memory: filepath.Join(dir, "memory"), Image: mine{}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAnotherDiskIsRefusedAndNotTakenForTheMainOne(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := offline(t, dir)
	s := run.Slot{Plan: runtest.Bench{Image: spec.Image{Source: "docker.io/library/alpine", Digest: "sha256:" + strings.Repeat("a", 64)}}.Plan("notes", "1"), Placement: 1, Seat: "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"}
	if err := r.Prepare(t.Context(), s); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("something was made on the main disk:", err)
	}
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
	if err := errors.Join(r.f.putPlan(one, hash, nil), r.room(two), r.put("one", func(x *record) { x.Runs, x.Wanted = hash, true }), r.room(one)); err != nil {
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
	c := r.service(r.main(), s, "m", *x, imageConfig{ID: "id"}, func(v string) string { secrets = append(secrets, v); return "name" })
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
	was = mark("salt", "h", s)
	if s.Plan = s.Plan.WithWays(spec.WayMail); mark("salt", "h", s) == was {
		t.Error("a way opened by hand would reach no container")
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
		"/entry serve": {}, "/entry other": {Command: text("other")}, "/entry serve ": {Command: text()}, "sh": {Entrypoint: text("sh")}, "serve": {Entrypoint: text()}, "other ": {Entrypoint: text(), Command: text("other")}, "sh -c x": {Entrypoint: text("sh"), Command: text("-c", "x")},
	} {
		if got := strings.Join(words(x, i, run.Slot{}), " "); got != strings.TrimSpace(want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if health(spec.Service{}, i, run.Slot{}) != nil || health(spec.Service{Health: &spec.Health{Interval: time.Second}}, i, run.Slot{}) != nil {
		t.Error("a check out of nothing")
	}
	i.Config.Healthcheck = &healthConfig{Test: []string{"CMD", "x"}, Interval: time.Minute}
	if h := health(spec.Service{Health: &spec.Health{Retries: 7}}, i, run.Slot{}); h == nil || h.Interval != time.Minute || h.Retries != 7 || h.Timeout != checkTimeout {
		t.Errorf("%+v", h)
	}
	if health(spec.Service{Health: &spec.Health{Off: true}}, i, run.Slot{}) != nil {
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
	long := strings.Repeat("a", 50)
	for service, want := range map[string]string{"db": "db.two.internal", "My_db.1": "my-db-1.two.internal", "_": "app.two.internal", long: long + ".two.internal", long + "aaa": ""} {
		if got := hostname("two", service); got != want {
			t.Errorf("%s: %q, want %q", service, got, want)
		}
	}
	one, other := spec.Connection{From: "web", App: "two", Service: "db"}, spec.Connection{From: "web", App: "two", Service: "web"}
	if link("one", one) == link("one", other) || link("one", one) == link("three", one) || known(one) != "db.two.internal" {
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
		if err := errors.Join(r.f.putPlan(p, hash, nil), r.put(name, func(x *record) {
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

func TestAProcessEndedForWantOfMemoryIsSeen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := offline(t, dir)
	said := []Event{}
	r.c.Cgroups, r.c.Said = filepath.Join(dir, "cg"), func(e Event) { said = append(said, e) }
	write := func(text string) {
		t.Helper()
		if err := errors.Join(os.MkdirAll(filepath.Join(r.c.Cgroups, "one"), 0o700), os.WriteFile(filepath.Join(r.c.Cgroups, "one", "memory.events"), []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	p := runtest.Bench{}.Plan("one", "1")
	v, s := p.Services[0], &service{state: run.Healthy, killed: -1, events: "one/memory.events"}
	looks := func(want int, memory bool) {
		t.Helper()
		r.starved(t.Context(), p, v, s, "x")
		if len(said) != want || s.memory != memory {
			t.Fatalf("%+v %+v", said, s)
		}
	}
	looks(0, false)
	write("low 0\noom 5\noom_kill 3\noom_group_kill 0\n")
	looks(0, false)
	write("low 0\noom 6\noom_kill 5\n")
	looks(1, true)
	looks(1, true)
	write("low 0\noom 7\noom_kill 6\n")
	looks(1, true)
	s.said = s.said.Add(-starvedFor)
	write("low 0\noom 8\noom_kill 7\n")
	looks(2, true)
	if e := said[0]; e.Code != Memory || e.App != "one" || e.Service != "web" || s.state != run.Healthy {
		t.Errorf("%+v %+v", e, s)
	}
	if err := os.WriteFile(filepath.Join(dir, "memory.events"), []byte("oom_kill 9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, ok := r.killed("../memory.events"); ok {
		t.Error("a place outside is read", n)
	}
	for _, text := range []string{"", "oom_kill", "oom_kill x\n"} {
		write(text)
		if n, ok := r.killed("one/memory.events"); ok {
			t.Errorf("%q: %d", text, n)
		}
	}
}

func TestAfterARestartAppsComeUpAFewAtATime(t *testing.T) {
	t.Parallel()
	r := offline(t, t.TempDir())
	now := time.Unix(1_800_000_000, 0)
	r.c.Now = func() time.Time { return now }
	there := map[string]found{}
	for _, name := range []string{"third", "first", "off", "second", "runs", "fourth", "fifth"} {
		p := runtest.Bench{}.Plan(name, "1")
		hash, err := spec.Hash(p)
		if err := errors.Join(err, r.f.putPlan(p, hash, nil), r.put(name, func(x *record) {
			x.Next, x.Runs, x.RunsMark, x.Wanted = hash, hash, "m", name != "off"
			x.Since = now.Add(time.Duration(map[string]int{"first": 1, "second": 2, "third": 3, "fourth": 4, "fifth": 5}[name]) * time.Second)
		})); err != nil {
			t.Fatal(err)
		}
	}
	comes := func(name string, state run.State) {
		there[named(name, "m", "web")] = found{State: "running", Labels: map[string]string{labelApp: name, labelMark: "m", labelRole: roleService}}
		r.set(r.one(r.live(name), "web"), func(s *service) { s.seen, s.state = true, state })
	}
	comes("runs", run.Healthy)
	next := func(want ...string) {
		t.Helper()
		if got := r.next(r.records(), there); !slices.Equal(got, want) {
			t.Fatalf("%q, want %q", got, want)
		}
	}
	next("first", "second", "third")
	next("first", "second", "third")
	if s := r.state("fifth", r.record("fifth"), there); s.State != run.Starting || s.Services[0].State != run.Starting {
		t.Errorf("an app that waits for its turn: %+v", s)
	}
	comes("first", run.Starting)
	next("first", "second", "third")
	comes("first", run.Healthy)
	next("second", "third", "fourth")
	comes("second", run.Starting)
	now = now.Add(turnTime)
	next("third", "fourth", "fifth")
	now = now.Add(turnMost)
	next()
	r.setAway(true)
	clear(there)
	comes("runs", run.Healthy)
	next("first", "second", "third")
	r.live("first").later = now.Add(pause)
	next("second", "third", "fourth")
}

func TestWhatACopyLeavesOut(t *testing.T) {
	t.Parallel()
	plan := func(names ...string) spec.Plan {
		p := spec.Plan{}
		for _, n := range names {
			name, skip := strings.CutPrefix(n, "-")
			p.Folders = append(p.Folders, spec.Folder{Kind: spec.Own, Name: name})
			if skip {
				p.Copies.Folders = append(p.Copies.Folders, spec.FolderCopy{Folder: name, Take: "skip"})
			}
		}
		return p
	}
	for _, x := range []struct {
		p    spec.Plan
		want []string
	}{
		{plan("data", "-media"), []string{"media"}},
		{plan("-data/thumbs", "-data", "-database"), []string{"data", "database"}},
		{plan("-data", "data/db"), nil},
		{plan("-."), nil},
	} {
		if got := leftOut(x.p); !slices.Equal(got, x.want) {
			t.Errorf("%v, want %v", got, x.want)
		}
	}
	mounts := func(name string, ro bool) []spec.Mount {
		return []spec.Mount{{Kind: spec.FromOwn, Name: name, ReadOnly: ro}}
	}
	p := plan("db", "files")
	p.Services = []spec.Service{{Name: "db", Mounts: mounts("db", false)}, {Name: "web", Mounts: mounts("db", true)}}
	if shares(p, "db", "db") {
		t.Error("a reader keeps nothing there")
	}
	if p.Services[1].Mounts = mounts("db", false); !shares(p, "db", "db") || !shares(plan("db", "db/files"), "db", "db") {
		t.Error("files beside a database would be lost")
	}
}

func TestTheSharedFoldersOfAnAppAreCountedOnce(t *testing.T) {
	t.Parallel()
	sizes := map[string]int64{"Media": 5, "Papers": 7, "Other": 100}
	for want, names := range map[int64][]string{0: nil, 5: {"Media/Films", "Media/Songs"}, 12: {"Media", "Papers/2026"}, 112: {"Media", "."}} {
		p := spec.Plan{Folders: []spec.Folder{{Kind: spec.Own, Name: "Other"}}}
		for _, n := range names {
			p.Folders = append(p.Folders, spec.Folder{Kind: spec.Shared, Name: n})
		}
		if got := sharedSize(p, sizes); got != want {
			t.Errorf("%v: %d, want %d", names, got, want)
		}
	}
}

func TestOnePlanWithOtherContainersIsToComeNext(t *testing.T) {
	t.Parallel()
	r := offline(t, t.TempDir())
	for next, want := range map[string]string{"a": "", "b": "plan"} {
		if s := r.state("notes", record{Runs: "plan", RunsMark: "a", Next: "plan", NextMark: next}, nil); s.Next != want {
			t.Errorf("%s: %+v", next, s)
		}
	}
}
