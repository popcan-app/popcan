package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// visited lets a Visitor work on the fake: its data is the text of one file.
type visited struct {
	engine.Engine
	dir string
}

func (v visited) SaveBy(ctx context.Context, a engine.Area, by engine.Visitor, tags []string, said func(engine.Progress)) (engine.Snapshot, error) {
	if _, err := by.Save(ctx, engine.Visit{Tags: tags}, said); err != nil {
		return engine.Snapshot{}, err
	}
	return v.Backup(ctx, a, engine.Source{Folder: v.dir}, tags, said)
}

func (v visited) BringBy(ctx context.Context, a engine.Area, snapshot string, by engine.Visitor, said func(engine.Progress)) error {
	if err := errors.Join(os.RemoveAll(v.dir), v.Restore(ctx, a, snapshot, "", engine.Target{Folder: v.dir}, said)); err != nil {
		return err
	}
	return by.Bring(ctx, engine.Visit{}, said)
}

type appRig struct {
	*rig
	v    visited
	text string
}

func withApps(t *testing.T) *appRig {
	r := &appRig{rig: rigged(t)}
	return r.with(r.fake)
}

func (r *appRig) with(e engine.Engine) *appRig {
	r.v = visited{e, filepath.Join(r.t.TempDir(), "app")}
	r.real = r.v
	r.wire()
	return r
}

func (r *appRig) by() engine.Visitor {
	file := filepath.Join(r.v.dir, "x")
	return engine.Visitor{
		Save: func(context.Context, engine.Visit, func(engine.Progress)) (engine.Snapshot, error) {
			return engine.Snapshot{}, errors.Join(os.MkdirAll(r.v.dir, 0o700), os.WriteFile(file, []byte(r.text), 0o600))
		},
		Bring: func(context.Context, engine.Visit, func(engine.Progress)) error {
			b, err := os.ReadFile(file)
			r.text = string(b)
			return err
		},
	}
}

func (r *appRig) save(app, text string, o AppOrder) AppCopy {
	r.t.Helper()
	r.text = text
	if o.ID == "" {
		o.ID = NewAppCopy()
	}
	if o.App, o.Plan = app, "h-"+text; o.Trigger == "" {
		o.Trigger = triggerSchedule
	}
	c, err := r.SaveApp(r.t.Context(), o, r.by(), nil)
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

func (r *appRig) of(app string) []AppCopy {
	r.t.Helper()
	st, err := r.AppCopies(r.t.Context(), app)
	if err != nil {
		r.t.Fatal(err)
	}
	return st.Copies
}

func TestAnAppHasItsOwnCopies(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	far := r.disk("far")
	if err := r.SetAppPlan(ctx, "notes", presetLight, []string{far}); err != nil {
		t.Fatal(err)
	}
	if err := r.WarmApp(ctx, "notes", r.by(), nil); err != nil {
		t.Fatal(err)
	}
	one := r.save("notes", "one", AppOrder{Images: []string{"example.org/notes:1"}, Tree: "0a1b"})
	other := r.save("notes-2", "other", AppOrder{})
	r.pumped()
	r.c.t = r.c.t.Add(24 * time.Hour)
	two := r.save("notes", "two", AppOrder{Trigger: triggerRestore, Days: 7})
	if again := r.save("notes", "changed", AppOrder{ID: two.ID}); again.Plan != "h-two" {
		t.Errorf("a copy that is whole was made again: %+v", again)
	}
	all := r.of("notes")
	if len(all) != 2 || all[0].ID != two.ID || all[1].Plan != "h-one" || all[1].Tree != "0a1b" || !slices.Equal(all[1].Images, []string{"example.org/notes:1"}) || !all[1].Until.IsZero() || !all[0].Until.Equal(time.Unix(two.Created, 0).AddDate(0, 0, 7)) {
		t.Fatalf("%+v", all)
	}
	if r.state(one.ID, far) != spotDone || len(r.items()) != 0 {
		t.Error(r.state(one.ID, far), r.items())
	}
	if err := r.BringApp(ctx, "notes", one.ID, r.by(), nil); err != nil || r.text != "one" {
		t.Error(r.text, err)
	}
	for what, err := range map[string]error{
		"bring":  r.BringApp(ctx, "notes", other.ID, r.by(), nil),
		"delete": r.DeleteApp(ctx, "notes", other.ID),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s of another app: %v", what, err)
		}
	}
	if err := r.DeleteApp(ctx, "notes", one.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.ForgetApp(ctx, "notes-2"); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	if len(r.of("notes")) != 1 || len(r.of("notes-2")) != 0 {
		t.Error(r.of("notes"), r.of("notes-2"))
	}
	if left, _ := filepath.Glob(filepath.Join(AreasDir(r.data), "app-notes-2*")); len(left) != 0 {
		t.Error("something is left:", left)
	}
}

func TestCopiesOfAnAppGoByTheirPlan(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	before := r.save("notes", "before", AppOrder{Trigger: triggerUpdate, Days: 7})
	for range 12 {
		r.c.t = r.c.t.Add(24 * time.Hour)
		r.save("notes", "x", AppOrder{})
	}
	r.pumped()
	all := r.of("notes")
	if slices.ContainsFunc(all, func(c AppCopy) bool { return c.ID == before.ID }) || len(all) >= 12 || len(all) < RulesLight.Keep.Daily {
		t.Fatalf("%d %+v", len(all), all)
	}
	if err := r.SetAppPlan(ctx, "notes", presetOff, nil); err != nil {
		t.Fatal(err)
	}
	r.c.t = r.c.t.Add(48 * time.Hour)
	if is, err := r.AppDue(ctx, "notes", r.c.t.Add(-24*time.Hour)); is || err != nil {
		t.Error(is, err)
	}
}

func TestTheFileOfAnAppPlansItsCopies(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	far := r.disk("far")
	wish := AppWish{Keep: BackupKeep{Daily: 3}, Places: []string{"far"}}
	r.SetApps(func(context.Context, string) AppWish { return wish })
	st, err := r.AppCopies(ctx, "notes")
	if err != nil || st.Plan.Rules.Keep.Daily != 3 || !slices.Equal(st.Plan.Places, []string{far}) || st.Problem != "" {
		t.Fatalf("%+v %v", st, err)
	}
	came := r.c.t
	is := func(want bool) {
		t.Helper()
		if got, err := r.AppDue(ctx, "notes", came); got != want || err != nil {
			t.Error(got, err)
		}
	}
	is(false)
	r.c.t = r.c.t.Add(25 * time.Hour)
	is(true)
	first := r.save("notes", "x", AppOrder{})
	is(false)
	if id := r.AppTrial(ctx, "notes"); id != first.ID {
		t.Error("no trial is due:", id)
	}
	if err := r.AppTried(ctx, "notes", first.ID, engine.ErrDamaged); err != nil || r.AppTrial(ctx, "notes") != "" {
		t.Error("a trial is due again:", err)
	}
	r.c.t = r.c.t.Add(25 * time.Hour)
	is(true)
	wish.When = "weekly"
	is(false)
	r.c.t = r.c.t.Add(6 * 24 * time.Hour)
	is(true)
	wish.When = presetOff
	is(false)
}

func TestThePlanOfAnAppThatIsNotThereYet(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	x, err := r.PlanFor(ctx, "new", AppWish{})
	if err != nil || x.Off() || !slices.Equal(x.Places, []string{places.Here}) {
		t.Fatalf("%+v %v", x, err)
	}
	far := r.disk("far")
	if x, err = r.PlanFor(ctx, "new", AppWish{Places: []string{"far"}}); err != nil || !slices.Equal(x.Places, []string{far}) {
		t.Fatalf("%+v %v", x, err)
	}
	if x, err = r.PlanFor(ctx, "new", AppWish{Places: []string{"far", "here"}}); err != nil || !slices.Equal(x.Places, []string{places.Here, far}) {
		t.Fatalf("%+v %v", x, err)
	}
	if x, err = r.PlanFor(ctx, "new", AppWish{When: presetOff}); err != nil || !x.Off() {
		t.Fatalf("%+v %v", x, err)
	}
	if err := r.SetAppPlan(ctx, "new", presetLight, nil); err != nil {
		t.Fatal(err)
	}
	if x, err = r.PlanFor(ctx, "new", AppWish{When: presetOff}); err != nil || x.Off() {
		t.Fatalf("the choice of the owner does not hold: %+v %v", x, err)
	}
}

func TestACopyOfAnAppThatFails(t *testing.T) {
	r := withApps(t)
	by := r.by()
	by.Save = func(context.Context, engine.Visit, func(engine.Progress)) (engine.Snapshot, error) {
		return engine.Snapshot{}, errors.Join(engine.ErrElsewhere, engine.ErrNoSpace)
	}
	o := AppOrder{ID: NewAppCopy(), App: "notes", Plan: "h", Trigger: triggerManual}
	if _, err := r.SaveApp(t.Context(), o, by, nil); TroubleOf(err) != TroubleNoSpace {
		t.Fatal(err)
	}
	if all := r.of("notes"); len(all) != 1 || all[0].Status != itemFailed || all[0].Error != TroubleNoSpace {
		t.Fatalf("%+v", all)
	}
	r.text = "x"
	if c, err := r.SaveApp(t.Context(), o, r.by(), nil); err != nil || c.Status != itemDone || len(r.of("notes")) != 1 {
		t.Fatal(c, err)
	}
	for _, app := range []string{"", "Notes", "../x", strings.Repeat("a", 200)} {
		if _, err := r.SaveApp(t.Context(), AppOrder{ID: NewAppCopy(), App: app}, r.by(), nil); !errors.Is(err, ErrInvalid) {
			t.Error(app, err)
		}
	}
}

func (r *appRig) follow(file bool) *appRig {
	r.t.Helper()
	ctx := r.t.Context()
	key := r.keyText()
	if _, err := r.st.DB.ExecContext(ctx, "INSERT INTO owner (id, name, webauthn_id, created_at) VALUES (1, 'Me', x'00', 1)"); err != nil {
		r.t.Fatal(err)
	}
	if !file {
		r.made()
		r.pumped()
	}
	var name string
	var b []byte
	if file {
		name, b = r.fileOf("")
	}
	n := &appRig{rig: r.next()}
	n.v = visited{r.v.Engine, filepath.Join(r.t.TempDir(), "app")}
	n.real = n.v
	n.disks, n.fake = r.disks, r.fake
	n.wire()
	var err error
	if file {
		if _, err = n.StartUpload(ctx, name, int64(len(b))); err == nil {
			_, err = n.Upload(ctx, 0, bytes.NewReader(b))
		}
	} else {
		_, err = n.UsePlace(ctx, onDisk("far"))
	}
	if err != nil {
		r.t.Fatal(err)
	}
	n.wants("locked")
	x := n.opened(key)
	if _, err := n.TakeArrival(ctx, x.Found[0].ID, false); err != nil {
		r.t.Fatal(err)
	}
	n.wants("ready")
	n.restart()
	return n
}

func TestTheAppsComeAlongInTheFile(t *testing.T) {
	r := &appRig{rig: realRig(t)}
	r.with(r.real)
	ctx := t.Context()
	one := r.save("notes", "one", AppOrder{})
	r.save("notes", "replaced", AppOrder{Trigger: triggerRestore, Days: 7})
	n := r.follow(true)
	n.pumped()
	if got := n.ArrivingApps(ctx); len(got) != 1 || got["notes"] != one.ID {
		t.Fatalf("%+v %+v", got, n.of("notes"))
	}
	if err := n.BringApp(ctx, "notes", one.ID, n.by(), nil); err != nil || n.text != "one" {
		t.Fatal(n.text, err)
	}
	if err := n.AppArrived("notes"); err != nil || len(n.ArrivingApps(ctx)) != 0 {
		t.Fatal(err)
	}
	if c := n.save("notes", "two", AppOrder{}); len(n.of("notes")) != 2 {
		t.Fatal(c)
	}
}

func TestTheAppsComeFromAPlaceThatIsAccepted(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	far := r.disk("far")
	if err := r.SetAppPlan(ctx, "notes", presetLight, []string{far}); err != nil {
		t.Fatal(err)
	}
	one := r.save("notes", "one", AppOrder{})
	r.pumped()
	if r.state(one.ID, far) != spotDone {
		t.Fatal(r.state(one.ID, far))
	}
	n := r.follow(false)
	if got := n.ArrivingApps(ctx); len(got) != 0 {
		t.Fatal(got)
	}
	pl, err := n.Places(ctx)
	if err != nil || len(pl.Suggested) != 1 {
		t.Fatalf("%+v %v", pl, err)
	}
	if x, err := n.AcceptPlace(ctx, pl.Suggested[0].ID, places.OffUnsaid); err != nil || x.Place == nil {
		t.Fatalf("%+v %v", x, err)
	}
	n.pumped()
	if got := n.ArrivingApps(ctx); got["notes"] != one.ID {
		t.Fatalf("%+v %+v", got, n.of("notes"))
	}
	if err := n.BringApp(ctx, "notes", one.ID, n.by(), nil); err != nil || n.text != "one" {
		t.Fatal(n.text, err)
	}
}

func TestATrialTakesNoTurnAndIsCut(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	one := r.save("notes", "one", AppOrder{})
	if err := r.s.turn(ctx); err != nil {
		t.Fatal(err)
	}
	r.text = ""
	if err := r.TryApp(ctx, "notes", one.ID, r.by()); err != nil || r.text != "one" {
		t.Fatalf("it waits for other copies: %q %v", r.text, err)
	}
	r.end()

	spots, err := r.q.BackupSpotsOf(ctx, []string{one.ID})
	if err != nil || len(spots) != 1 {
		t.Fatal(spots, err)
	}
	by := r.by()
	by.Bring = func(ctx context.Context, _ engine.Visit, _ func(engine.Progress)) error {
		go func() {
			if _, leave, err := r.sole(t.Context(), spots[0].AreaID, true); err == nil {
				leave()
			}
		}()
		<-ctx.Done()
		return ctx.Err()
	}
	if err := r.TryApp(ctx, "notes", one.ID, by); TroubleOf(err) != TroubleInterrupted {
		t.Fatal(err)
	}
}

func TestAnAppWhoseCopyCannotBeReadStaysOutOfTheFile(t *testing.T) {
	r := &appRig{rig: realRig(t)}
	r.with(r.real)
	one := r.save("notes", "one", AppOrder{})
	r.save("wiki", "broken", AppOrder{})
	packs, err := filepath.Glob(filepath.Join(AreasDir(r.data), "app-wiki", "data", "*", "*"))
	if err != nil || len(packs) == 0 {
		t.Fatal(packs, err)
	}
	for _, x := range packs {
		if err := os.Remove(x); err != nil {
			t.Fatal(err)
		}
	}
	n := r.follow(true)
	n.pumped()
	if got := n.ArrivingApps(t.Context()); len(got) != 1 || got["notes"] != one.ID {
		t.Fatalf("%+v", got)
	}
	if x, err := r.Move(t.Context()); err != nil || !slices.Equal(x.Things, []string{ThingPopcan, appThing + "notes"}) {
		t.Fatalf("%+v %v", x, err)
	}
	for _, why := range []error{engine.ErrMemory, engine.ErrInterrupted} {
		if r.stays(t.Context(), appThing+"notes", why) {
			t.Errorf("an app stays out of the file after %v", why)
		}
	}
}

func TestACopyThatFailedGoesWithItsAppAndSaysWhy(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	var log bytes.Buffer
	r.o.Log = slog.New(slog.NewTextHandler(&log, nil))
	order := func(app string) AppOrder {
		return AppOrder{ID: NewAppCopy(), App: app, Plan: "h", Trigger: triggerSchedule}
	}
	by := engine.Visitor{Save: func(context.Context, engine.Visit, func(engine.Progress)) (engine.Snapshot, error) {
		return engine.Snapshot{}, fmt.Errorf("%w: the cable was pulled", engine.ErrInterrupted)
	}}
	for _, app := range []string{"notes", "notes-2"} {
		if _, err := r.SaveApp(ctx, order(app), by, nil); err == nil {
			t.Fatal("it was made")
		}
	}
	if !strings.Contains(log.String(), "the cable was pulled") {
		t.Errorf("the log does not say what cut it: %s", log.String())
	}
	if len(r.of("notes")) != 1 {
		t.Fatal(r.of("notes"))
	}
	if err := r.ForgetApp(ctx, "notes"); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	if len(r.of("notes")) != 0 || len(r.of("notes-2")) != 1 {
		t.Error(r.of("notes"), r.of("notes-2"))
	}
}

func TestACopyIsDoneOnlyWhereItLies(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	far := r.slice("far")
	if err := r.SetAppPlan(ctx, "notes", presetLight, []string{places.Here, far}); err != nil {
		t.Fatal(err)
	}
	r.save("notes", "one", AppOrder{})
	behind := func(waiting []string, apps ...string) {
		t.Helper()
		got, err := r.AppsBehind(ctx)
		if c := r.of("notes")[0]; err != nil || !slices.Equal(c.Waiting, waiting) || !slices.Equal(got, apps) {
			t.Errorf("%v %v %v", c.Waiting, got, err)
		}
	}
	behind([]string{far})
	r.c.t = r.c.t.Add(behindAfter + time.Minute)
	behind([]string{far}, "notes")
	r.c.t = r.c.t.Add(24 * time.Hour)
	r.save("notes", "two", AppOrder{})
	behind([]string{far}, "notes")
	r.pumped()
	behind([]string{})
}

func TestAPlaceCountsAllThatIsOnItsWay(t *testing.T) {
	t.Parallel()
	r := withApps(t)
	h := &handset{r: r.rig, dir: t.TempDir(), peers: map[string]*uint32{}, size: 1000}
	r.fake.Volumes = h.dir
	h.write("x")
	r.SetPhone(h)
	ctx := t.Context()
	far := r.slice("far")
	r.pumped()
	shared := spec.SharedOf("")
	if _, err := r.SetPhonePlan(ctx, BackupPlanChange{Preset: presetFull, Places: []string{places.Here, far}}); err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{"notes", "wiki", shared} {
		if err := r.SetAppPlan(ctx, app, presetLight, []string{places.Here, far}); err != nil {
			t.Fatal(err)
		}
	}
	waits := func(want int) {
		t.Helper()
		if x, err := r.placeNow(ctx, far); err != nil || x.Waiting != want {
			t.Errorf("%d wait, want %d: %v", x.Waiting, want, err)
		}
	}
	waits(0)
	r.save("notes", "one", AppOrder{})
	waits(1)
	r.save("wiki", "one", AppOrder{})
	r.save(shared, "one", AppOrder{})
	waits(3)
	phone := r.phoneMade(r.beforeUpdate)
	own := r.made()
	waits(5)
	if r.state(own.ID, far) != spotWaiting || r.state(phone.ID, far) != spotWaiting {
		t.Error("a backup does not say that it is on its way:", r.state(own.ID, far), r.state(phone.ID, far))
	}
	r.pumped()
	waits(0)
	r.save("notes", "two", AppOrder{})
	waits(1)
	own = r.made()
	waits(2)
	r.pumped()
	waits(0)
	if r.state(own.ID, far) != spotDone {
		t.Error(r.state(own.ID, far))
	}
}

func TestWhatIsKnownOfTheCopiesOfAnAppThatWasLost(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	far := r.disk("far")
	if err := r.SetAppPlan(ctx, "notes", presetLight, []string{far}); err != nil {
		t.Fatal(err)
	}
	r.save("notes", "one", AppOrder{})
	r.pumped()
	n := r.follow(false)
	n.pumped()
	is := func(app string, want LeftApp) {
		t.Helper()
		if got, err := n.LeftApp(ctx, app); err != nil || got != want {
			t.Errorf("%s: %q, want %q: %v", app, got, want, err)
		}
	}
	id := n.suggested().ID
	is("notes", LeftWaits)
	n.accepts(id, BackupPlaceTest{}, true)
	is("notes", LeftLooks)
	if x, err := n.AcceptPlace(ctx, id, places.OffLost); err != nil || x.Place == nil {
		t.Fatalf("%+v %v", x, err)
	}
	is("notes", LeftHas)
	n.pumped()
	is("wiki", LeftNone)
}

// pairs answers a list only while another one is asked for too.
type pairs struct {
	engine.Engine
	meet chan struct{}
}

func (p pairs) List(ctx context.Context, a engine.Area) ([]engine.Snapshot, error) {
	select {
	case p.meet <- struct{}{}:
	case <-p.meet:
	case <-time.After(10 * time.Second):
		return nil, engine.ErrLocked
	}
	return p.Engine.List(ctx, a)
}

func TestTheAreasOfAPlaceAreReadSideBySideAndKnownAtOnce(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	far := r.disk("far")
	if err := r.SetAppPlan(ctx, "notes", presetLight, []string{far}); err != nil {
		t.Fatal(err)
	}
	one := r.save("notes", "one", AppOrder{})
	r.pumped()
	n := r.follow(false)
	id := n.suggested().ID
	left, err := n.takeAll(ctx, n.book.Suggested()[0], engine.NewSecret(n.keyNow().Key), places.OffLost)
	if err != nil || len(left) != 2 {
		t.Fatalf("%+v %v", left, err)
	}
	n.eng = pairs{n.fake, make(chan struct{})}
	if left, err = n.takeAll(ctx, n.book.Suggested()[0], engine.NewSecret(n.keyNow().Key), places.OffLost); err != nil || len(left) != 2 {
		t.Fatalf("one after the other: %+v %v", left, err)
	}
	n.eng = n.fake
	if x, err := n.AcceptPlace(ctx, id, places.OffLost); err != nil || x.Place == nil {
		t.Fatalf("%+v %v", x, err)
	}
	if got := n.ArrivingApps(ctx); got["notes"] != one.ID {
		t.Error("its copy waits for the next look:", got)
	}
}

func TestSharedFoldersAreCopiedOnlyWhenTheOwnerWants(t *testing.T) {
	r := &appRig{rig: realRig(t)}
	r.with(r.real)
	ctx, name := t.Context(), spec.SharedOf("")
	if st, err := r.AppCopies(ctx, name); err != nil || st.Plan.Preset != presetOff {
		t.Fatalf("%+v %v", st.Plan, err)
	}
	if due, err := r.AppDue(ctx, name, time.Time{}); due || err != nil {
		t.Fatal(due, err)
	}
	if err := r.SetAppPlan(ctx, name, presetLight, nil); err != nil {
		t.Fatal(err)
	}
	if due, err := r.AppDue(ctx, name, time.Time{}); !due || err != nil {
		t.Fatal(due, err)
	}
	one := r.save(name, "one", AppOrder{Trigger: triggerSchedule})
	if all, err := r.Shared(ctx); err != nil || !slices.Equal(all, []string{name}) {
		t.Fatal(all, err)
	}
	n := r.follow(true)
	n.pumped()
	if got := n.ArrivingApps(ctx); len(got) != 1 || got[name] != one.ID {
		t.Fatalf("%+v", got)
	}
	if err := n.BringApp(ctx, name, one.ID, n.by(), nil); err != nil || n.text != "one" {
		t.Fatal(n.text, err)
	}
	if st, err := n.AppCopies(ctx, name); err != nil || st.Plan.Preset != presetLight {
		t.Fatalf("the plan did not come along: %+v %v", st.Plan, err)
	}
}

func TestTheDataOfAnAppComesBackWhileAnotherIsCopied(t *testing.T) {
	r := withApps(t)
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	one := r.save("notes", "one", AppOrder{})
	if err := r.s.turn(ctx); err != nil {
		t.Fatal(err)
	}
	r.doing(ctx, BackupWork{Kind: "backup", Thing: appThing + "wiki"})
	defer r.end()
	r.text = ""
	if err := r.BringApp(ctx, "notes", one.ID, r.by(), nil); err != nil || r.text != "one" {
		t.Fatalf("%q %v", r.text, err)
	}
}

// TestTheCopiesOfAppsAreKnownBeforeALongDownload has a server that knows of two apps only what its tables say, and brings the
// first one back from a place whose turn that takes.
func TestTheCopiesOfAppsAreKnownBeforeALongDownload(t *testing.T) {
	for what, broken := range map[string]bool{"all are read": false, "one cannot be read": true} {
		t.Run(what, func(t *testing.T) {
			r := withApps(t)
			ctx := t.Context()
			far := r.slice("far")
			ids := map[string]string{}
			for _, app := range []string{"films", "notes"} {
				if err := r.SetAppPlan(ctx, app, presetLight, []string{places.Here, far}); err != nil {
					t.Fatal(err)
				}
				ids[app] = r.save(app, app, AppOrder{}).ID
			}
			r.pumped()
			for _, app := range []string{"films", "notes"} {
				here, err := r.appHere(ctx, app)
				if err != nil {
					t.Fatal(err)
				}
				if err := r.drop(ctx, &here); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.RemoveAll(AreasDir(r.data)); err != nil {
				t.Fatal(err)
			}
			r.restart()
			if err := r.svc.turn(ctx); err != nil {
				t.Fatal(err)
			}
			err := r.prepare(ctx)
			r.end()
			if err != nil {
				t.Fatal(err)
			}
			if read, err := r.AppRead(ctx, "notes"); err != nil || read {
				t.Fatal("known before anybody looked:", read, err)
			}
			if broken {
				r.fake.Fail("app-notes-"+far, enginetest.List, engine.ErrPlaceGone)
			}
			by, looked := r.by(), false
			bring := by.Bring
			by.Bring = func(ctx context.Context, v engine.Visit, said func(engine.Progress)) error {
				r.round(ctx)
				read, err := r.AppRead(ctx, "notes")
				if looked = true; err != nil || read == broken {
					t.Errorf("while the first app comes back the copies of the other are known: %t %v", read, err)
				}
				return bring(ctx, v, said)
			}
			if err := r.BringApp(ctx, "films", ids["films"], by, nil); err != nil || r.text != "films" || !looked {
				t.Fatal(r.text, looked, err)
			}
			r.svc.Wait()
		})
	}
}

func TestAPlaceThatHangsIsAskedOnceForAllApps(t *testing.T) {
	t.Parallel()
	r := withApps(t)
	disk := r.disk("nas")
	apps := []string{"notes", "photos", "books"}
	for _, app := range apps {
		if err := r.SetAppPlan(t.Context(), app, presetLight, []string{disk}); err != nil {
			t.Fatal(err)
		}
		r.save(app, "x", AppOrder{})
	}
	r.pumped()
	r.wire()
	r.lookFirst(t.Context(), "")
	r.fake.Fail("", enginetest.Any, engine.ErrPlaceGone)
	seen := len(r.fake.Calls())
	asked := func() int {
		areas := map[string]bool{}
		for _, c := range r.fake.Calls()[seen:] {
			areas[c.Area] = true
		}
		return len(areas)
	}
	r.lookFirst(t.Context(), disk)
	r.lookFirst(t.Context(), disk)
	if n := asked(); n != 1 {
		t.Fatalf("an app waits for %d answers of a place that gives none", n)
	}
	r.fake.Fail("", enginetest.Any, nil)
	r.c.t = r.c.t.Add(restFirst + time.Second)
	r.lookFirst(t.Context(), disk)
	for _, app := range apps {
		if read, err := r.AppRead(t.Context(), app); err != nil || !read {
			t.Errorf("%s was not looked at again: %v", app, err)
		}
	}
}
