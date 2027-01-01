package podman

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const big = "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"

// another is a second disk of a machine.
type another struct {
	mu sync.Mutex
	d  Disk
}

func (a *another) set(change func(*Disk)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	change(&a.d)
}

func (a *another) plug(in bool) { a.set(func(d *Disk) { d.Ready = in }) }

func (a *another) see() []Disk {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.d.Ready {
		return []Disk{{ID: a.d.ID, Free: -1}}
	}
	return []Disk{a.d}
}

func twoDisks(t *testing.T, r *Runtime) *another {
	t.Helper()
	a := &another{d: Disk{ID: big, Ready: true, Folder: t.TempDir(), Device: "0:50", Free: 1 << 20, Size: 4 << 40}}
	if err := os.Mkdir(filepath.Join(a.d.Folder, "cards"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.c.Disks = a.see
	return a
}

func seated(t *testing.T, r *Runtime, p spec.Plan) {
	t.Helper()
	g, err := r.ground(big)
	if err := errors.Join(err, r.putCard(g, p, "h", 1), r.put(p.App, func(x *record) { x.Seat, x.Placement = big, 1 })); err != nil {
		t.Fatal(err)
	}
}

func stateOf(t *testing.T, r *Runtime, app string) run.AppState {
	t.Helper()
	all, err := r.State(t.Context())
	i := slices.IndexFunc(all, func(s run.AppState) bool { return s.App == app })
	if err != nil || i < 0 {
		t.Fatalf("%+v %v", all, err)
	}
	return all[i]
}

func TestAnAppEndsWithItsDiskAndComesBackWithIt(t *testing.T) {
	t.Parallel()
	r, e := watched(t, once("films", nil, spec.RestartUnasked), once("notes", nil, spec.RestartUnasked))
	d := twoDisks(t, r)
	seated(t, r, once("films", nil, spec.RestartUnasked))
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { defer close(ended); r.Run(ctx) }()
	defer func() { stop(); <-ended }()
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("not %s: %+v", what, stateOf(t, r, "films"))
			}
		}
	}
	runs := func(app string) bool {
		there, err := r.list(t.Context())
		return err == nil && there[named(app, "m", "web")].runs()
	}
	until("both run", func() bool { return runs("films") && runs("notes") })
	d.plug(false)
	until("ended", func() bool { return !runs("films") })
	until("forgotten", func() bool { return !r.stirred("films") })
	if s := stateOf(t, r, "films"); s.State != run.Stopped || s.Why != run.WhyAway || s.Seat != big || s.Services[0].State != run.Stopped || !r.record("films").Wanted {
		t.Fatalf("%+v", s)
	}
	if s := stateOf(t, r, "notes"); s.Why != "" || !runs("notes") {
		t.Fatalf("an app of the main disk: %+v", s)
	}
	if err := r.Start(t.Context(), "films", 1, 0); !errors.Is(err, run.ErrAway) {
		t.Fatal(err)
	}
	e.started()
	d.plug(true)
	until("back", func() bool { return runs("films") })
	if s := stateOf(t, r, "films"); s.Why != "" {
		t.Fatalf("%+v", s)
	}
}

func TestATrialOfAnAppEndsWithItsDisk(t *testing.T) {
	t.Parallel()
	p := once("films", nil, spec.RestartUnasked)
	r, _ := watched(t, p)
	d := twoDisks(t, r)
	seated(t, r, p)
	if err := r.put("films", func(x *record) { x.Until = time.Now().Add(time.Hour) }); err != nil {
		t.Fatal(err)
	}
	d.plug(false)
	var work sync.WaitGroup
	r.attend(t.Context(), &work, "films")
	work.Wait()
	if x := r.record("films"); x.Wanted || !x.Until.IsZero() {
		t.Fatalf("it would come back on two machines: %+v", x)
	}
}

func TestNothingIsPreparedWithoutItsDisk(t *testing.T) {
	t.Parallel()
	p := once("films", nil, spec.RestartUnasked)
	p.Services[0].Image = spec.Image{Source: "docker.io/library/alpine", Digest: "sha256:" + strings.Repeat("a", 64)}
	r, _ := watched(t)
	d := twoDisks(t, r)
	s := run.Slot{Plan: p, Placement: 1, Seat: big}
	d.plug(false)
	if err := r.Prepare(t.Context(), s); !errors.Is(err, run.ErrAway) {
		t.Fatal(err)
	}
	if x := r.record("films"); x != (record{}) {
		t.Fatalf("it left something: %+v", x)
	}
	for what, x := range map[string]record{
		"the same number":     {Placement: 1, Next: "h"},
		"one that should run": {Placement: 1, Next: "h", Runs: "h", Wanted: true},
	} {
		if err := r.put("films", func(y *record) { *y = x }); err != nil {
			t.Fatal(err)
		}
		if s.Placement = 1; x.Wanted {
			s.Placement = 2
		}
		if err := r.Prepare(t.Context(), s); !errors.Is(err, run.ErrState) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func TestDataOnADiskThatIsAwayIsNotCountedAsRemoved(t *testing.T) {
	t.Parallel()
	p := once("films", nil, spec.RestartUnasked)
	r, _ := watched(t, p)
	d := twoDisks(t, r)
	seated(t, r, p)
	d.plug(false)
	if err := r.Stop(t.Context(), "films", 1); err != nil {
		t.Fatal(err)
	}
	if err := r.Remove(t.Context(), "films", 1, true); !errors.Is(err, run.ErrAway) || r.record("films").Removed {
		t.Fatal(err)
	}
	if err := r.Remove(t.Context(), "films", 1, false); err != nil {
		t.Fatal(err)
	}
	if x := r.record("films"); !x.Removed || x.Empty || x.Seat != big {
		t.Fatalf("nobody knows any more where its data is: %+v", x)
	}
	if err := r.Remove(t.Context(), "films", 1, true); !errors.Is(err, run.ErrAway) {
		t.Fatal(err)
	}
}

func TestAnotherDiskMakesOtherContainers(t *testing.T) {
	t.Parallel()
	s := run.Slot{Plan: once("films", nil, spec.RestartUnasked), Placement: 1}
	here := mark("salt", "h", s)
	s.Seat = big
	if mark("salt", "h", s) == here {
		t.Error("they would have the folders of the other disk")
	}
	s.Plan = runtest.Bench{}.Plan("films", "1")
	s.Plan.Services[0].Mounts = append(s.Plan.Services[0].Mounts, spec.Mount{Kind: spec.FromShared, Name: "Media", Target: "/media"})
	r := offline(t, t.TempDir())
	twoDisks(t, r)
	g, err := r.ground(big)
	if err != nil {
		t.Fatal(err)
	}
	c := r.service(g, s, "m", s.Plan.Services[0], imageConfig{}, nil)
	if c.Mounts[0].Source != g.disk.Folder+"/apps/data/films/data" || c.Mounts[1].Source != DefaultFolders+"/shared/Media" {
		t.Errorf("%+v", c.Mounts)
	}
}

func TestACardTellsWhatLiesOnADisk(t *testing.T) {
	t.Parallel()
	r := offline(t, t.TempDir())
	r.c.Popcan = func() string { return "pop_demo" }
	r.c.Now = func() time.Time { return time.Unix(1_800_000_000, 0) }
	d := twoDisks(t, r)
	p := spec.Plan{App: "films", Title: "Films", Secrets: []spec.Secret{{Name: "KEY", Ref: "stash:films/KEY"}}}
	g, err := r.ground(big)
	if err := errors.Join(err, r.putCard(r.main(), p, "h", 7), r.putCard(g, p, "h", 7)); err != nil {
		t.Fatal(err)
	}
	at := filepath.Join(d.d.Folder, "cards", "app.films.json")
	b, err := os.ReadFile(at)
	if err != nil || string(b) != `{"format":1,"popcan":"pop_demo","kind":"app","app":"films","title":"Films","placement":7,"plan":"h","state":"here","at":1800000000}` {
		t.Fatalf("%s %v", b, err)
	}
	r.c.Now = func() time.Time { return time.Unix(1_900_000_000, 0) }
	if err := r.putCard(g, p, "h", 7); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(at); string(again) != string(b) {
		t.Errorf("the same card was written again: %s", again)
	}
	if err := r.lies(g, "films", 7); err != nil {
		t.Error(err)
	}
	if err := r.lies(g, "films", 8); !errors.Is(err, run.ErrGone) {
		t.Error("the card of an earlier number counts:", err)
	}
	outside := filepath.Join(t.TempDir(), "card")
	if err := errors.Join(os.WriteFile(outside, b, 0o600), os.Remove(at), os.Symlink(outside, at)); err != nil {
		t.Fatal(err)
	}
	if r.lies(g, "films", 7) == nil {
		t.Error("a link was followed")
	}
	if err := errors.Join(r.dropCard(g, "films"), r.dropCard(g, "films")); err != nil {
		t.Fatal(err)
	}
	if err := r.lies(g, "films", 7); !errors.Is(err, run.ErrGone) {
		t.Error("an app without its card starts:", err)
	}
}

func TestEachDiskHasItsOwnRoom(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		seat      string
		free, all int64
		want      level
	}{
		"the main disk":       {"", 6 << 30, 100 << 30, level{false, false, 6 << 30}},
		"it takes less":       {"", 4 << 30, 100 << 30, level{true, false, 4 << 30}},
		"another needs more":  {big, 9 << 30, 100 << 30, level{true, false, 9 << 30}},
		"it has too little":   {big, 4 << 30, 100 << 30, level{true, true, 4 << 30}},
		"it has enough there": {big, 11 << 30, 4 << 40, level{false, false, 11 << 30}},
	} {
		if got := levelOf(x.seat, x.free, x.all); got != x.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
	r := offline(t, t.TempDir())
	twoDisks(t, r)
	g, err := r.ground(big)
	if err != nil {
		t.Fatal(err)
	}
	said := []Event{}
	r.c.Said = func(e Event) { said = append(said, e) }
	r.watchDisk(t.Context(), g)
	if !r.full(big) || !r.almostFull(big) || r.full("") || r.almostFull("") || !r.anyFull() || len(said) != 0 {
		t.Errorf("%+v %+v", r.levels, said)
	}
	if err := r.fits(t.Context(), g, 0); !errors.Is(err, run.ErrDisk) {
		t.Error(err)
	}
	roomy := g
	roomy.disk.Free = -1
	if free, _, _ := r.free(t.Context(), roomy); !r.tooFull(t.Context(), g) || free > seatFloor && r.tooFull(t.Context(), roomy) {
		t.Errorf("with %d free it is asked no second time", free)
	}
	if r.keepLevels([]ground{r.main()}); r.full(big) {
		t.Error("a disk that went holds something back")
	}
	g.disk.Free = -1
	free, _, ok := r.free(t.Context(), g)
	if !ok || free < seatFloor+1<<30 {
		t.Skip("the disk of the tests is too full itself")
	}
	if err := r.fits(t.Context(), g, 0); err != nil {
		t.Error(err)
	}
	if err := r.fits(t.Context(), g, free-seatFloor/2); !errors.Is(err, run.ErrDisk) {
		t.Error(err)
	}
}

func TestAFullDiskStopsOnlyWhatGrowsThere(t *testing.T) {
	t.Parallel()
	films, photos, notes := once("films", nil, spec.RestartUnasked), once("photos", nil, spec.RestartUnasked), once("notes", nil, spec.RestartUnasked)
	r, _ := watched(t, films, photos, notes)
	twoDisks(t, r)
	seated(t, r, films)
	seated(t, r, photos)
	r.sizes = map[string]int64{"films": 10 << 30, "photos": 90 << 30, "notes": 500 << 30}
	r.layers = map[string]int64{"photos": 85 << 30, "notes": 1 << 30}
	said := []Event{}
	r.c.Said = func(e Event) { said = append(said, e) }
	if got := r.on("", r.sizes, r.layers); got["films"] != 0 || got["photos"] != 85<<30 || got["notes"] != 500<<30 {
		t.Errorf("the main disk: %v", got)
	}
	r.stopLargest(t.Context(), big, 1<<20)
	if len(said) != 1 || said[0] != (Event{Code: DiskFull, App: "films", Seat: big, Bytes: 1 << 20}) {
		t.Fatalf("%+v", said)
	}
	for app, wanted := range map[string]bool{"films": false, "photos": true, "notes": true} {
		if r.record(app).Wanted != wanted {
			t.Errorf("%s: %+v", app, r.record(app))
		}
	}
	r.stopLargest(t.Context(), "", 1<<20)
	if r.record("notes").Wanted || !r.record("photos").Wanted {
		t.Error("the main disk was not freed by its largest app")
	}
}

func TestACopyToOneDiskDoesNotEndForAnother(t *testing.T) {
	t.Parallel()
	r, e := watched(t)
	twoDisks(t, r)
	for app, seat := range map[string]string{"films": big, "notes": ""} {
		if err := r.put(app, func(x *record) { x.Seat = seat }); err != nil {
			t.Fatal(err)
		}
		n := "popcan-carry-" + app
		e.all[n] = found{Names: []string{n}, State: "running", Labels: map[string]string{labelRole: roleCarry, labelCarry: app, labelSide: string(run.Take)}}
	}
	if !r.endTakes(t.Context(), big) || len(e.all) != 1 || e.all["popcan-carry-notes"].Names == nil {
		t.Errorf("%+v", e.all)
	}
}

func TestAnAppWhoseFilesLeftItsDiskSaysSoAndDoesNotStartEmpty(t *testing.T) {
	t.Parallel()
	p := once("films", nil, spec.RestartUnasked)
	r, e := watched(t, p)
	d := twoDisks(t, r)
	seated(t, r, p)
	if err := r.put("films", func(x *record) { x.Laid = 1 }); err != nil {
		t.Fatal(err)
	}
	if s := stateOf(t, r, "films"); s.Why != "" {
		t.Fatalf("%+v", s)
	}
	if err := os.Remove(filepath.Join(d.d.Folder, "cards", "app.films.json")); err != nil {
		t.Fatal(err)
	}
	if s := stateOf(t, r, "films"); s.Why != run.WhyGone || s.State != run.Stopped {
		t.Fatalf("%+v", s)
	}
	_ = r.tend(t.Context(), r.live("films"), p, "m")
	if err := r.Start(t.Context(), "films", 1, 0); !errors.Is(err, run.ErrGone) || len(e.started()) != 0 {
		t.Fatal(err)
	}
	d.plug(false)
	if s := stateOf(t, r, "films"); s.Why != run.WhyAway {
		t.Fatalf("%+v", s)
	}
}

func TestADiskWithFilesOfAnotherAppOfThatNameIsLeftAlone(t *testing.T) {
	t.Parallel()
	p := once("films", nil, spec.RestartUnasked)
	p.Services[0].Image = spec.Image{Source: "docker.io/library/alpine", Digest: "sha256:" + strings.Repeat("a", 64)}
	r, _ := watched(t)
	d := twoDisks(t, r)
	g, err := r.ground(big)
	if err := errors.Join(err, r.putCard(g, p, "h", 3)); err != nil {
		t.Fatal(err)
	}
	at := filepath.Join(d.d.Folder, "cards", "app.films.json")
	before, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	for what, was := range map[string]record{
		"nobody knows it":       {},
		"it was on the main":    {Placement: 1},
		"it went with its data": {Placement: 1, Seat: big, Removed: true, Empty: true},
	} {
		if err := r.put("films", func(x *record) { *x = was }); err != nil {
			t.Fatal(err)
		}
		if err := r.Prepare(t.Context(), run.Slot{Plan: p, Placement: 2, Seat: big}); !errors.Is(err, run.ErrLeft) || r.record("films") != was {
			t.Errorf("%s: %v %+v", what, err, r.record("films"))
		}
	}
	if b, err := os.ReadFile(at); err != nil || string(b) != string(before) {
		t.Fatalf("%s %v", b, err)
	}
	left := record{Placement: 1, Laid: 1, Seat: big, Removed: true}
	if err := errors.Join(r.strange(g, "films", left, false), r.strange(r.main(), "films", record{}, false)); err != nil {
		t.Error("an app that was removed and left its files there:", err)
	}
	if err := os.Remove(at); err != nil {
		t.Fatal(err)
	}
	if err := r.strange(g, "films", left, false); !errors.Is(err, run.ErrGone) {
		t.Error("it would begin empty:", err)
	}
	if err := r.strange(g, "films", left, true); err != nil {
		t.Error("its files come from a copy:", err)
	}
}
