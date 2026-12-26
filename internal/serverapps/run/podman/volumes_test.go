package podman

import (
	"archive/tar"
	"encoding/json"
	"errors"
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

// shelved is an engine that keeps volumes as Podman does. A container that is made brings none.
type shelved struct {
	mu      sync.Mutex
	volumes map[string]*shelfVolume
	apps    podmans
	free    int
}

type shelfVolume struct {
	nameless bool
	made     time.Time
	file     string
	// of is the container that has it.
	of string
}

// unreadable is a volume whose files the engine fails to read after it said that all is well.
const unreadable = "?"

func (s *shelved) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	_, path, _ := strings.Cut(q.URL.Path, "/libpod/")
	parts := strings.Split(path, "/")
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case path == "info":
		_ = json.NewEncoder(w).Encode(map[string]any{"host": map[string]any{"freeLocks": s.free}})
	case path == "secrets/json":
		_, _ = w.Write([]byte("[]"))
	case path == "volumes/json":
		out := []map[string]any{}
		for n, v := range s.volumes {
			if v.of == "" || !strings.Contains(q.URL.Query().Get("filters"), "dangling") {
				out = append(out, map[string]any{"Name": n, "Anonymous": v.nameless, "CreatedAt": v.made})
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	case parts[0] == "volumes" && len(parts) == 3:
		if s.volumes[parts[1]].file == unreadable {
			return
		}
		t := tar.NewWriter(w)
		if f := s.volumes[parts[1]].file; f != "" {
			_ = t.WriteHeader(&tar.Header{Name: f, Mode: 0o600})
		}
		_ = t.Close()
	case parts[0] == "volumes" && q.Method == http.MethodDelete:
		switch v := s.volumes[parts[1]]; {
		case v == nil:
			http.NotFound(w, q)
		case v.of != "":
			w.WriteHeader(http.StatusConflict)
		default:
			delete(s.volumes, parts[1])
		}
	case parts[0] == "networks" && q.Method == http.MethodDelete:
	case parts[0] == "containers" && len(parts) == 3 && parts[2] == "json":
		mounts := []map[string]string{{"Type": "bind"}}
		for n, v := range s.volumes {
			if v.of == parts[1] {
				mounts = append(mounts, map[string]string{"Type": "volume", "Name": n, "Destination": "/library"})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Mounts": mounts})
	default:
		if parts[0] == "containers" && q.Method == http.MethodDelete {
			for n, v := range s.volumes {
				if v.of != parts[1] {
					continue
				}
				if v.of = ""; v.nameless && q.URL.Query().Get("volumes") == "true" {
					delete(s.volumes, n)
				}
			}
		}
		s.apps.ServeHTTP(w, q)
	}
}

func (s *shelved) names() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []string{}
	for n := range s.volumes {
		out = append(out, n)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func shelf(t *testing.T) (*Runtime, *shelved) {
	t.Helper()
	r := offline(t, t.TempDir())
	if err := os.WriteFile(r.c.Memory, []byte("memory=1000000000"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := &shelved{volumes: map[string]*shelfVolume{}, apps: podmans{all: map[string]found{}, broken: map[string]string{}, health: map[string]string{}}, free: 2000}
	h := httptest.NewServer(e)
	t.Cleanup(h.Close)
	r.e = engine.New(h.URL)
	return r, e
}

func (s *shelved) has(name, role string) {
	s.apps.all[name] = found{Names: []string{name}, State: "exited", Labels: map[string]string{labelApp: "photos", labelMark: "m", labelRole: role, labelService: "web"}}
}

func TestAHelperLeavesNoVolume(t *testing.T) {
	t.Parallel()
	r, e := shelf(t)
	if c := box("x", "own", roleHelper, 1); c.Declared != "ignore" {
		t.Error("the image's own volume is made for a container of ours")
	}
	e.has("helper", roleHelper)
	e.volumes["one"] = &shelfVolume{nameless: true, file: "x", of: "helper"}
	e.volumes[cacheName] = &shelfVolume{of: "helper"}
	if err := r.drop(t.Context(), "helper"); err != nil || e.names() != cacheName {
		t.Error(err, e.names())
	}
}

func TestOnlyEmptyVolumesOfBeforeGoWhenTheEngineStarts(t *testing.T) {
	t.Parallel()
	r, e := shelf(t)
	now := time.Now()
	r.c.Now = func() time.Time { return now }
	old := now.Add(-time.Hour)
	e.volumes = map[string]*shelfVolume{
		"helpers":      {nameless: true, made: old},
		"photos":       {nameless: true, made: old, file: "library.db"},
		"empty-folder": {nameless: true, made: old, file: "uploads/"},
		"in-use":       {nameless: true, made: old, of: "something"},
		"named":        {made: old},
		"just-made":    {nameless: true, made: now},
		"no-time":      {nameless: true},
		"unreadable":   {nameless: true, made: old, file: unreadable},
	}
	if swept := r.watchLocks(t.Context(), time.Time{}); !swept.Equal(now) {
		t.Fatal(swept)
	}
	const want = "empty-folder in-use just-made named no-time photos unreadable"
	if got := e.names(); got != want {
		t.Fatalf("%q, want %q", got, want)
	}
	e.volumes["later"] = &shelfVolume{nameless: true, made: old}
	if r.watchLocks(t.Context(), now); !strings.Contains(e.names(), "later") {
		t.Error("it looks again while there are locks enough")
	}
}

func TestDataOutsideTheFoldersStaysUntilTheAppGoesWithItsData(t *testing.T) {
	t.Parallel()
	const real = "real=.popcan/web/library"
	for _, kept := range []bool{true, false} {
		r, e := shelf(t)
		if err := r.put("photos", func(x *record) { x.Placement = 1 }); err != nil {
			t.Fatal(err)
		}
		e.has("popcan-app-photos-m-web", roleService)
		e.volumes["real"] = &shelfVolume{nameless: true, file: "library.db", of: "popcan-app-photos-m-web"}
		e.volumes["bare"] = &shelfVolume{nameless: true, of: "popcan-app-photos-m-web"}
		there, err := r.list(t.Context())
		if err := errors.Join(err, r.sweep(t.Context(), "photos", there)); err != nil {
			t.Fatal(err)
		}
		if e.names() != "real" || r.record("photos").Volumes != real {
			t.Fatalf("after an update: %q, known %q", e.names(), r.record("photos").Volumes)
		}
		if kept {
			if err := r.Remove(t.Context(), "photos", 1, false); err != nil {
				t.Fatal(err)
			}
			if r.watchLocks(t.Context(), time.Time{}); e.names() != "real" || r.record("photos").Volumes != real {
				t.Fatalf("the data was kept: %q, known %q", e.names(), r.record("photos").Volumes)
			}
		}
		if err := r.Remove(t.Context(), "photos", 1, true); err != nil {
			t.Fatal(err)
		}
		if e.names() != "" || r.record("photos").Volumes != "" {
			t.Errorf("removed with its data: %q", e.names())
		}
	}
}

func TestTheOwnerHearsOfFewLocksOnceAndLongBeforeTheEnd(t *testing.T) {
	t.Parallel()
	r, e := shelf(t)
	now := time.Now()
	said := []Event{}
	r.c.Now, r.c.Said = func() time.Time { return now }, func(v Event) { said = append(said, v) }
	if err := errors.Join(r.put("notes", func(x *record) { x.Volumes = "a" }), r.put("photos", func(x *record) { x.Volumes = "b c" })); err != nil {
		t.Fatal(err)
	}
	var swept time.Time
	look := func(free, want int) {
		t.Helper()
		e.mu.Lock()
		e.free = free
		e.mu.Unlock()
		if swept = r.watchLocks(t.Context(), swept); len(said) != want {
			t.Fatalf("with %d free: %+v", free, said)
		}
	}
	look(1900, 0)
	look(manyLocks-1, 1)
	look(manyLocks+1, 1)
	look(manyLocks-1, 1)
	if said[0].Code != LocksLow || said[0].App != "photos" {
		t.Errorf("%+v", said)
	}
	e.mu.Lock()
	e.volumes["left"] = &shelfVolume{nameless: true, made: now.Add(-time.Hour)}
	e.mu.Unlock()
	now = now.Add(sweepEvery)
	if look(manyLocks-1, 1); e.names() != "" {
		t.Error("nothing empty is looked for while they are short")
	}
	look(1900, 1)
	look(3, 2)
}

func TestTheDataLeftLastIsTheOneBroughtIn(t *testing.T) {
	t.Parallel()
	r, e := shelf(t)
	e.has("popcan-app-photos-m-web", roleService)
	for name, v := range map[string]*shelfVolume{"old": {file: "x"}, "older": {file: "x"}, "bare": {}, "known": {file: "x"}, "now": {file: "x", of: "popcan-app-photos-m-web"}} {
		v.nameless = true
		e.volumes[name] = v
	}
	plan := func(places ...string) spec.Plan {
		return runtest.Bench{}.Plan("photos", "1").Keeping(map[string][]string{"web": places})
	}
	there, err := r.list(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for name, x := range map[string]struct {
		p     spec.Plan
		left  string
		there map[string]found
		want  map[string]string
	}{
		"what ran last wins":              {plan("/library"), "older old", there, map[string]string{".popcan/web/library": "now=.popcan/web/library"}},
		"one place and names alone":       {plan("/library"), "older old bare", nil, map[string]string{".popcan/web/library": "old"}},
		"two places and a name alone":     {plan("/library", "/cache"), "old known=.popcan/web/cache", nil, map[string]string{".popcan/web/cache": "known=.popcan/web/cache"}},
		"the place of another is no data": {plan("/cache"), "known=.popcan/web/library", nil, map[string]string{}},
	} {
		got, err := r.leftBehind(t.Context(), x.p, record{Volumes: x.left, NextMark: "new"}, x.there)
		if err != nil || !maps.Equal(got, x.want) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

func TestThePlanOfTheMainMachineComesBackAsItWas(t *testing.T) {
	t.Parallel()
	r := offline(t, t.TempDir())
	p := runtest.Bench{}.Plan("photos", "1")
	hash, err := spec.Hash(p)
	if err := errors.Join(err, r.f.putPlan(p, hash, map[string][]string{"web": {"/library"}}), r.put("photos", func(x *record) { x.Next, x.NextMark = hash, "m" })); err != nil {
		t.Fatal(err)
	}
	r.f.keepPlans("photos", hash)
	full, err := r.f.plan("photos", hash)
	if err != nil || len(full.Kept()["web"]) != 1 {
		t.Fatalf("%+v %v", full, err)
	}
	got, err := r.Plan(t.Context(), "photos")
	if is, bad := spec.Hash(got); err != nil || bad != nil || is != hash {
		t.Error("it has another hash", err, bad)
	}
	if s := r.state("photos", r.record("photos"), nil); len(s.Kept["web"]) != 1 {
		t.Errorf("%+v", s)
	}
	if mark("s", hash, run.Slot{Plan: p}) == mark("s", hash, run.Slot{Plan: full}) {
		t.Error("containers without the folder pass for those with it")
	}
	if err := r.f.putPlan(p, hash, nil); err != nil {
		t.Fatal(err)
	}
	if full, err = r.f.plan("photos", hash); err != nil || full.Kept() != nil {
		t.Errorf("%+v %v", full, err)
	}
}

func TestTheHelperThatReadsAVolumeOfBeforeHasTimeAndTakesNothing(t *testing.T) {
	t.Parallel()
	r, e := shelf(t)
	c := box("helper", "own", roleHelper, 1)
	reads(&c, []mount{bind("/engine/volumes/real/_data", "/images/volume-0", true)})
	if len(c.Volumes) != 0 || !slices.Contains(c.Mounts[0].Options, "ro") {
		t.Errorf("the engine would remove the volume with the helper: %+v", c)
	}
	e.has("helper", c.Labels[labelRole])
	r.tidy(t.Context(), map[string]found{"helper": {Labels: c.Labels, Created: time.Now().Add(-seedTime)}})
	if there, err := r.list(t.Context()); err != nil || len(there) != 1 {
		t.Errorf("a copy that takes long was cut: %v %v", there, err)
	}
}
