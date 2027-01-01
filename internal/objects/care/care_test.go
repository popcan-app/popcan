package care

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/desk"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	pictures = "notes-files"
	storage  = "sto_a"
)

type shelf struct {
	all    []desk.Kept
	page   objects.StoragesPage
	told   []string
	up     []string
	opened []string
	away   error
}

func (s *shelf) Kept(context.Context) ([]desk.Kept, error) { return slices.Clone(s.all), nil }

func (s *shelf) Up(_ context.Context, id string) error {
	s.up = append(s.up, id)
	return s.away
}

func (s *shelf) Reopen(_ context.Context, bucket string) error {
	s.opened = append(s.opened, bucket)
	s.close(bucket, "")
	return nil
}

func (s *shelf) CloseGone(_ context.Context, bucket string) error {
	s.close(bucket, objects.ClosedGone)
	return nil
}

func (s *shelf) close(bucket, why string) {
	for i := range s.all {
		if s.all[i].Name == bucket {
			s.all[i].Closed = why
		}
	}
}

func (s *shelf) Page(context.Context) (objects.StoragesPage, error) { return s.page, nil }

func (s *shelf) Told(context.Context) ([]string, error) { return slices.Clone(s.told), nil }

func (s *shelf) SetTold(_ context.Context, notice string, holds bool) error {
	s.told = slices.DeleteFunc(s.told, func(x string) bool { return x == notice })
	if holds {
		s.told = append(s.told, notice)
	}
	return nil
}

type rig struct {
	*Care
	t      *testing.T
	desk   *shelf
	engine *runtest.Fake
	copier *serverappstest.Copier
	world  *objectstest.World
	files  *objectstest.Store
	now    time.Time
	told   []Notice
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, engine: runtest.NewFake(time.Now), copier: &serverappstest.Copier{}, world: objectstest.NewWorld(), now: time.Now()}
	plan, err := own.Plan(objects.Storage{ID: storage, Kind: objects.Own})
	if err != nil {
		t.Fatal(err)
	}
	hidden := own.App(storage)
	if err := r.engine.Pull(t.Context(), []spec.Image{plan.Services[0].Image}, func(devices.Fetched) {}); err != nil {
		t.Fatal(err)
	}
	if err := r.engine.Prepare(t.Context(), run.Slot{Plan: plan, Placement: 1, Secrets: map[string]string{own.SecretRef: "a secret"}}); err != nil {
		t.Fatal(err)
	}
	if err := r.engine.Prepare(t.Context(), run.Slot{Plan: spec.Plan{App: "notes", Services: plan.Services[:1]}, Placement: 1}); err != nil {
		t.Fatal(err)
	}
	name := spec.BucketOf(pictures)
	r.desk = &shelf{all: []desk.Kept{
		{Name: pictures, App: "notes", Storage: storage, Own: true, Backup: true, Bytes: 5, At: run.BucketAt{Name: name, App: hidden, Placement: 1, Folder: own.Folder(pictures)}},
		{Name: "notes-far", App: "notes", Storage: "sto_b", Backup: false},
	}}
	r.files = r.world.Add(objects.Storage{ID: storage, Kind: objects.Own}, pictures)
	r.world.Set(objects.Bucket{Name: pictures, App: "notes", At: objects.Side{Storage: storage, Bucket: pictures}})
	r.world.Add(objects.Storage{ID: "sto_b", Kind: objects.Outside}, "far")
	r.world.Set(objects.Bucket{Name: "notes-far", App: "notes", At: objects.Side{Storage: "sto_b", Bucket: "far"}})
	r.engine.Write(name, "then")
	r.Care = New(Options{
		Gate: objectstest.NewGate(r.world), Desk: r.desk, Clients: r.world, Runtimes: serverappstest.Runtimes{"": r.engine},
		Copier: func() serverapps.Copier { return r.copier }, Now: func() time.Time { return r.now },
		Tell: func(_ context.Context, n Notice) { r.told = append(r.told, n) },
	})
	return r
}

func (r *rig) appCopy(id string) {
	r.t.Helper()
	if _, err := r.copier.Save(r.t.Context(), r.engine, serverapps.CopyOrder{ID: id, App: "notes", Placement: 1, Trigger: serverapps.CopyPlanned}, nil); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) kept() []serverapps.ServerAppCopy {
	r.t.Helper()
	x, err := r.copier.List(r.t.Context(), spec.BucketOf(pictures))
	r.ok(err)
	return x.Copies
}

func (r *rig) ok(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) is(err, want error) {
	r.t.Helper()
	if !errors.Is(err, want) {
		r.t.Fatalf("%v, want %v", err, want)
	}
}

func TestABucketIsCopiedAfterItsApp(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.ok(r.copies(t.Context()))
	if len(r.kept()) != 0 {
		t.Fatal("a bucket was copied before its app")
	}
	r.appCopy("a")
	for range 2 {
		r.ok(r.copies(t.Context()))
	}
	if len(r.kept()) != 1 {
		t.Fatalf("%+v", r.kept())
	}
	r.appCopy("b")
	r.desk.all[0].Backup = false
	r.ok(r.copies(t.Context()))
	if len(r.kept()) != 1 {
		t.Fatal("a bucket was copied that the owner took out")
	}
	r.desk.all[0].Backup, r.desk.all[0].Closed = true, objects.ClosedGone
	r.ok(r.copies(t.Context()))
	if len(r.kept()) != 1 {
		t.Fatal("a bucket was copied whose files are gone")
	}
	r.desk.all[0].Closed = ""
	r.ok(r.copies(t.Context()))
	if len(r.kept()) != 2 || len(r.desk.all) != 2 {
		t.Fatalf("%+v", r.kept())
	}
}

func TestACopyThatFailsRestsUntilTheNextOfTheApp(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.appCopy("a")
	r.copier.Fail(serverapps.ErrCopy)
	r.is(r.copies(t.Context()), serverapps.ErrCopy)
	r.copier.Fail(nil)
	r.ok(r.copies(t.Context()))
	if len(r.kept()) != 0 {
		t.Fatal("it did not rest")
	}
	r.now = r.now.Add(copyAgain)
	r.ok(r.copies(t.Context()))
	if len(r.kept()) != 1 {
		t.Fatal("it was not tried again")
	}
	r.appCopy("b")
	r.desk.all[0].Bytes, r.copier.Room = 45<<30, 48<<30
	r.is(r.copies(t.Context()), run.ErrDisk)
}

func TestABucketIsCopiedAsLongAsItsStorageTakesFiles(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.desk.all[0].Bytes, r.copier.Room = 1<<20, own.Floor+100<<20
	r.appCopy("a")
	r.ok(r.copies(t.Context()))
	r.desk.all[0].Bytes, r.copier.Room = 60<<20, own.Floor+100<<20
	r.is(r.SaveBuckets(t.Context(), "notes", serverapps.CopyBeforeRestore, nil), run.ErrDisk)
	r.ok(r.copier.SetPlan(t.Context(), spec.BucketOf(pictures), serverapps.ServerAppCopyPlan{Preset: "light", Places: []string{"here", "far"}}))
	r.o.OnDisk = func(places []string, _ string) bool { return !slices.Contains(places, "far") }
	r.is(r.SaveBuckets(t.Context(), "notes", serverapps.CopyBeforeRestore, nil), run.ErrDisk)
	r.ok(r.copier.SetPlan(t.Context(), spec.BucketOf(pictures), serverapps.ServerAppCopyPlan{Preset: "light", Places: []string{"far"}}))
	r.ok(r.SaveBuckets(t.Context(), "notes", serverapps.CopyBeforeRestore, nil))
}

func TestEachDiskKeepsItsOwnRoomFree(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.desk.all[0].Disk, r.desk.all[0].Bytes = "big", 60<<20
	r.ok(r.copier.SetPlan(t.Context(), spec.BucketOf(pictures), serverapps.ServerAppCopyPlan{Preset: "light", Places: []string{"far"}}))
	lies := ""
	r.o.OnDisk = func(_ []string, disk string) bool { return disk == lies }
	r.copier.Room = own.FloorOf("big") + 100<<20
	lies = "big"
	r.is(r.SaveBuckets(t.Context(), "notes", serverapps.CopyBeforeRestore, nil), run.ErrDisk)
	lies = ""
	r.ok(r.SaveBuckets(t.Context(), "notes", serverapps.CopyBeforeRestore, nil))
	for disk, want := range map[string]objects.Warning{"": objects.SameDisk, "big": ""} {
		if _, w := r.Backed(t.Context(), pictures, disk); w != want {
			t.Errorf("%q: %q, want %q", disk, w, want)
		}
	}
}

// endless is a Copier whose copies of buckets go on until they are cut, except those with its turn.
type endless struct {
	*serverappstest.Copier
	begun chan struct{}
	turns []string
}

type turn struct{}

func (e *endless) KeepTurn(ctx context.Context) (context.Context, func()) {
	e.turns = append(e.turns, "kept")
	return context.WithValue(ctx, turn{}, true), func() { e.turns = append(e.turns, "left") }
}

func (e *endless) Save(ctx context.Context, rt run.Runtime, o serverapps.CopyOrder, said func(devices.Fetched)) (serverapps.ServerAppCopy, error) {
	if ctx.Value(turn{}) == nil && e.begun != nil {
		e.begun <- struct{}{}
		<-ctx.Done()
		return serverapps.ServerAppCopy{}, ctx.Err()
	}
	if ctx.Value(turn{}) != nil {
		e.turns = append(e.turns, "copy")
	}
	return e.Copier.Save(ctx, rt, o, said)
}

func (r *rig) endless() (*endless, chan error) {
	r.t.Helper()
	r.appCopy("a")
	e := &endless{Copier: r.copier, begun: make(chan struct{})}
	r.o.Copier = func() serverapps.Copier { return e }
	ended := make(chan error, 1)
	go func() { ended <- r.copies(r.t.Context()) }()
	<-e.begun
	return e, ended
}

func TestTheCopyOfABucketEndsWithItsApp(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	e, ended := r.endless()
	r.EndCopies(t.Context(), "other")
	select {
	case err := <-ended:
		t.Fatal("the copy ended with another app", err)
	default:
	}
	r.EndCopies(t.Context(), "notes")
	r.ok(<-ended)
	e.begun = nil
	r.ok(r.copies(t.Context()))
	if len(r.kept()) != 0 {
		t.Fatal("a bucket that is deleted was copied again")
	}
	r.now = r.now.Add(goneFor)
	r.ok(r.copies(t.Context()))
	if len(r.kept()) != 1 {
		t.Fatal("a bucket that stayed is never copied again")
	}
}

func TestAnAppThatStandsStillGoesFirst(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	e, ended := r.endless()
	r.ok(r.SaveStill(t.Context(), "notes", serverapps.CopyBeforeRestore, func(ctx context.Context) error {
		if _, _, ok := r.copying.begin(ctx, "photos-files"); ok || ctx.Value(turn{}) == nil {
			t.Error("another copy gets in between")
		}
		return nil
	}))
	if r.ok(<-ended); !slices.Equal(e.turns, []string{"kept", "copy", "left"}) || len(r.kept()) != 1 {
		t.Fatal(e.turns, r.kept())
	}
	e.begun, e.turns = nil, nil
	r.ok(r.SaveBuckets(t.Context(), "notes", serverapps.CopyBeforeRestore, func(context.Context) error {
		e.turns = append(e.turns, "halt")
		return nil
	}))
	if !slices.Equal(e.turns, []string{"kept", "halt", "copy", "left"}) {
		t.Fatal(e.turns)
	}
	r.now = r.now.Add(time.Minute)
	r.appCopy("b")
	r.ok(r.copies(t.Context()))
	if len(r.kept()) != 4 {
		t.Fatalf("the copy that was cut is not made again: %+v", r.kept())
	}
}

func TestTheCopyOfABucketGoesWithTheOneOfTheApp(t *testing.T) {
	t.Parallel()
	x := func(id string, at int64, status string) serverapps.ServerAppCopy {
		return serverapps.ServerAppCopy{ID: id, Created: at, Status: status}
	}
	all := []serverapps.ServerAppCopy{x("d", 40, "failed"), x("c", 30, "done"), x("b", 20, "done"), x("a", 10, "done")}
	for at, want := range map[int64]string{5: "a", 10: "a", 11: "b", 25: "c", 35: "c", 0: "c"} {
		if got, ok := beside(all, at); !ok || got.ID != want {
			t.Errorf("%d: %q, want %q", at, got.ID, want)
		}
	}
	if _, ok := beside(all[:1], 5); ok {
		t.Error("a copy that failed was chosen")
	}
}

func TestFilesComeBackAndGoBack(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx, name := t.Context(), spec.BucketOf(pictures)
	r.appCopy("a")
	r.ok(r.copies(ctx))
	r.engine.Write(name, "now")
	app, err := r.copier.List(ctx, "notes")
	r.ok(err)
	files, err := r.BucketsBeside(ctx, "notes", app.Copies)
	r.ok(err)
	if files.Own != 1 || files.Outside != 1 || files.Moving || files.Made["a"] != r.kept()[0].Created {
		t.Fatalf("%+v", files)
	}
	at := app.Copies[0].Created
	if x, err := r.ChooseBuckets(ctx, "notes", at, false); err != nil || len(x) != 0 {
		t.Fatalf("%v %v", x, err)
	}
	chosen, err := r.ChooseBuckets(ctx, "notes", at, true)
	r.ok(err)
	if len(chosen) != 1 || chosen[pictures] != r.kept()[0].ID || !slices.Contains(r.desk.up, storage) || slices.Contains(r.desk.up, "sto_b") {
		t.Fatalf("%v %v", chosen, r.desk.up)
	}
	r.ok(r.BringBucket(ctx, pictures, chosen[pictures], "job", func(devices.Fetched) {}))
	for range 2 {
		r.ok(r.SwapBucket(ctx, pictures, "job", false, false))
	}
	if r.engine.Text(name) != "then" || len(r.desk.opened) == 0 {
		t.Fatal(r.engine.Text(name))
	}
	for range 2 {
		r.ok(r.SwapBucket(ctx, pictures, "job", true, false))
	}
	if r.engine.Text(name) != "now" {
		t.Fatal(r.engine.Text(name))
	}
	r.ok(r.DropBucket(ctx, pictures, "job"))
	r.ok(r.DropBucket(ctx, "nobody", "job"))
	if len(r.engine.Beside()) != 0 {
		t.Fatal(r.engine.Beside())
	}
	r.ok(r.SwapBucket(ctx, pictures, "job", true, false))

	r.desk.all[0].Moving = true
	r.is(r.SwapBucket(ctx, pictures, "job", false, false), objects.ErrState)
	if x, err := r.ChooseBuckets(ctx, "notes", at, true); err != nil || len(x) != 0 {
		t.Fatalf("%v %v", x, err)
	}
	r.desk.all[0].Moving, r.desk.all[0].Closed = false, objects.ClosedGone
	if x, err := r.ChooseBuckets(ctx, "notes", at, false); err != nil || len(x) != 1 {
		t.Fatalf("%v %v", x, err)
	}
	r.desk.away = objects.ErrAway
	_, err = r.ChooseBuckets(ctx, "notes", at, false)
	r.is(err, objects.ErrAway)
}

func TestFilesThatAreLostAgainComeBackTheNextTime(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx, name := t.Context(), spec.BucketOf(pictures)
	r.ok(r.SaveBuckets(ctx, "notes", serverapps.CopyByHand, nil))
	r.engine.Write(name, "")
	r.desk.close(pictures, objects.ClosedGone)
	for _, job := range []string{"one", "two"} {
		chosen, err := r.ChooseBuckets(ctx, "notes", 0, false)
		r.ok(err)
		lost, err := r.LostBuckets(ctx, "notes")
		r.ok(err)
		if len(chosen) != 1 || !slices.Equal(lost, []string{pictures}) {
			t.Fatalf("%s: %v %v", job, chosen, lost)
		}
		r.ok(r.BringBucket(ctx, pictures, chosen[pictures], job, func(devices.Fetched) {}))
		r.ok(r.SwapBucket(ctx, pictures, job, false, true))
		if r.engine.Text(name) != "then" || r.desk.all[0].Closed != "" {
			t.Fatalf("%q %+v", r.engine.Text(name), r.desk.all[0])
		}
		for range 2 {
			r.ok(r.SwapBucket(ctx, pictures, job, true, true))
		}
		r.ok(r.DropBucket(ctx, pictures, job))
	}
}

func TestNothingStaysBesideTheBucketsOfAnApp(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := t.Context()
	r.ok(r.SaveBuckets(ctx, "notes", serverapps.CopyByHand, nil))
	bring := func(jobs ...string) {
		for _, job := range jobs {
			r.ok(r.BringBucket(ctx, pictures, r.kept()[0].ID, job, func(devices.Fetched) {}))
		}
	}
	bring("one", "two")
	r.ok(r.DropBuckets(ctx, "other"))
	if len(r.engine.Beside()) != 2 {
		t.Fatal(r.engine.Beside())
	}
	r.ok(r.DropBuckets(ctx, "notes"))
	if len(r.engine.Beside()) != 0 {
		t.Fatal(r.engine.Beside())
	}
	bring("one", "two")
	r.desk.all[0].Own, r.desk.all[0].At = false, run.BucketAt{}
	r.ok(r.DropBucket(ctx, pictures, "one"))
	r.desk.all = nil
	r.ok(r.DropBucket(ctx, pictures, "two"))
	if len(r.engine.Beside()) != 0 {
		t.Fatal("a bucket that went to a provider or was deleted leaves files", r.engine.Beside())
	}
}

func TestAnAppStandsStillForNoOtherBucket(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	other, err := r.alone(t.Context())
	r.ok(err)
	ctx, stop := context.WithCancel(t.Context())
	halted, ended := false, make(chan error, 1)
	go func() {
		ended <- r.SaveBuckets(ctx, "notes", serverapps.CopyBeforeRestore, func(context.Context) error { halted = true; return nil })
	}()
	stop()
	if r.is(<-ended, context.Canceled); halted || len(r.kept()) != 0 {
		t.Fatal("the app was stopped while another bucket was copied")
	}
	other()
	r.ok(r.SaveBuckets(t.Context(), "notes", serverapps.CopyBeforeRestore, func(ctx context.Context) error {
		if len(r.kept()) != 1 {
			t.Error("the files were not copied while the app ran")
		}
		short, end := context.WithCancel(ctx)
		end()
		if _, err := r.alone(short); err == nil {
			t.Error("another bucket gets in between")
		}
		r.engine.Write(spec.BucketOf(pictures), "last")
		return nil
	}))
	if len(r.kept()) != 2 {
		t.Fatalf("%+v", r.kept())
	}
	r.is(r.SaveBuckets(t.Context(), "notes", serverapps.CopyBeforeRestore, func(context.Context) error { return run.ErrDisk }), run.ErrDisk)
}

// late moves the bucket to another storage on this server while its copy waits for its turn.
type late struct {
	*serverappstest.Copier
	turn func()
}

func (l late) Save(ctx context.Context, rt run.Runtime, o serverapps.CopyOrder, said func(devices.Fetched)) (serverapps.ServerAppCopy, error) {
	l.turn()
	return l.Copier.Save(ctx, rt, o, said)
}

type places struct {
	run.Runtime
	run.Copies
	run.Buckets
	read []string
}

func (p *places) SaveBucket(ctx context.Context, b run.BucketAt, v run.Vault, said func(devices.Fetched)) (run.Saved, error) {
	p.read = append(p.read, b.Folder)
	return p.Buckets.SaveBucket(ctx, b, v, said)
}

func TestABucketIsReadWhereItLiesWhenItsTurnComes(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	p := &places{Runtime: r.engine, Copies: r.engine, Buckets: r.engine}
	r.o.Runtimes = serverappstest.Runtimes{"": p}
	turn := func() { r.desk.all[0].At.Folder = "after" }
	r.o.Copier = func() serverapps.Copier { return late{r.copier, func() { turn() }} }
	r.appCopy("a")
	r.ok(r.copies(t.Context()))
	if !slices.Equal(p.read, []string{"after"}) || len(r.kept()) != 1 {
		t.Fatalf("%v %+v", p.read, r.kept())
	}
	turn = func() { r.desk.all[0].Own = false }
	r.appCopy("b")
	r.is(r.copies(t.Context()), run.ErrState)
	if len(p.read) != 1 || len(r.kept()) != 1 {
		t.Fatal("a side that was left is taken for the bucket", p.read)
	}
}

func TestNoFileIsWrittenWhileTheFoldersAreExchanged(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	h, err := r.o.Gate.Hold(t.Context(), pictures, time.Minute)
	r.ok(err)
	r.is(r.SwapBucket(t.Context(), pictures, "job", false, false), objects.ErrState)
	h.Release()
	r.is(r.SwapBucket(t.Context(), pictures, "job", false, false), run.ErrNotFound)
}

func TestWhatThePageSaysAboutABackup(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	says := func(want objects.Warning, there bool) {
		t.Helper()
		if x, w := r.Backed(t.Context(), pictures, ""); w != want || (x.Last != 0) != there {
			t.Fatalf("%+v %q, want %q", x, w, want)
		}
	}
	says(objects.NoBackup, false)
	r.appCopy("a")
	r.ok(r.SaveBuckets(t.Context(), "notes", serverapps.CopyByHand, nil))
	says(objects.SameDisk, true)
	r.o.OnDisk = func([]string, string) bool { return false }
	says("", true)
	r.ok(r.copier.SetPlan(t.Context(), spec.BucketOf(pictures), serverapps.ServerAppCopyPlan{Preset: planOff}))
	says(objects.NoBackup, true)
	r.Forget(t.Context(), pictures)
	says(objects.NoBackup, false)
}

func TestPopcanIsBackedUpAfterAMove(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	moved, asked, fails := time.Time{}, []time.Time{}, error(nil)
	r.o.Moved = func(context.Context) (time.Time, error) { return moved, nil }
	r.o.Popcan = func(_ context.Context, after time.Time) error { asked = append(asked, after); return fails }
	r.ok(r.afterMoves(t.Context()))
	if len(asked) != 0 {
		t.Fatal(asked)
	}
	moved, fails = r.now, serverapps.ErrBusy
	r.ok(r.afterMoves(t.Context()))
	fails = serverapps.ErrCopy
	r.is(r.afterMoves(t.Context()), serverapps.ErrCopy)
	r.ok(r.afterMoves(t.Context()))
	if len(asked) != 2 || !asked[0].After(moved) {
		t.Fatal(asked)
	}
	moved, fails = moved.Add(time.Minute), nil
	r.ok(r.afterMoves(t.Context()))
	if len(asked) != 3 {
		t.Fatal(asked)
	}
}

func TestOldUploadsEndUnlessAClockIsWrong(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	begin := func(key string, ago time.Duration) {
		r.files.Now = func() time.Time { return time.Now().Add(-ago) }
		_, err := r.files.Upload(t.Context(), pictures, key, objects.Object{})
		r.ok(err)
	}
	left := func() string {
		t.Helper()
		all, err := r.files.Uploads(t.Context(), pictures)
		r.ok(err)
		out := []string{}
		for _, u := range all {
			out = append(out, u.Key)
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	begin("old", 8*24*time.Hour)
	begin("new", 24*time.Hour)
	r.files.Now = time.Now
	real := r.now
	r.began, r.seen = real.Add(-2*time.Hour), real.Add(-time.Minute)
	r.now = real.Add(2 * time.Hour)
	r.ok(r.sweep(t.Context()))
	if left() != "new old" {
		t.Fatal("the clocks differ, and an upload was ended:", left())
	}
	r.now, r.seen, r.swept = real, real.Add(-2*clockJump), time.Time{}
	r.ok(r.sweep(t.Context()))
	if left() != "new old" {
		t.Fatal("the clock jumped, and an upload was ended:", left())
	}
	r.jumped = time.Time{}
	r.ok(r.sweep(t.Context()))
	if left() != "new" {
		t.Fatal(left())
	}
}

func (r *rig) hears(want ...string) {
	r.t.Helper()
	r.told = nil
	r.ok(r.look(r.t.Context()))
	got := []string{}
	for _, n := range r.told {
		s := string(n.Kind) + " " + n.Key
		if n.Over {
			s += " over"
		}
		got = append(got, s)
	}
	if !slices.Equal(got, want) {
		r.t.Fatalf("%q, want %q", got, want)
	}
}

func (r *rig) restarts() {
	r.Care = New(r.o)
	r.began = r.now
}

func TestANoticeOfOldFilesIsTakenBack(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.desk.all = r.desk.all[:1]
	files := func(moves ...string) {
		r.desk.page.Old = nil
		for _, m := range moves {
			r.desk.page.Old = append(r.desk.page.Old, objects.StorageOldFiles{Move: m, Bucket: pictures, Since: 1})
		}
	}
	files("kept", "gone", "later")
	r.hears("old kept", "old gone", "old later", "gone notes-files over")
	r.desk.page.Old[0].Kept = true
	r.hears("old kept over")
	files("later")
	r.restarts()
	r.hears("gone notes-files over", "old gone over")
	files()
	r.desk.all[0].Closed = objects.ClosedMoved
	r.hears()
	files("later")
	r.desk.all[0].Closed = ""
	r.hears()
	files()
	r.hears("old later over")
	r.hears()
}

func TestNothingIsToldAgainAfterARestart(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.desk.all = nil
	card := objects.StorageCard{ID: storage, Name: "Home", State: objects.Away, Buckets: 1, Since: r.now.Add(-awayFor).Unix()}
	set := func(s objects.StorageState) { card.State = s; r.desk.page.Storages = []objects.StorageCard{card} }
	set(objects.Away)
	r.hears("away sto_a")
	r.restarts()
	card.Since = r.now.Unix()
	set(objects.Works)
	r.hears()
	set(objects.Away)
	r.now = r.now.Add(awayFor)
	r.hears()
	set(objects.Works)
	r.hears("low sto_a over", "full sto_a over", "away sto_a over")
	r.restarts()
	card.Since = r.now.Add(-awayFor).Unix()
	set(objects.Away)
	r.hears("away sto_a")
}

func TestTheOwnerHearsOnceAndIsToldWhenItIsOver(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	look := r.hears
	card := objects.StorageCard{ID: storage, Name: "Home", State: objects.Works, Buckets: 1, Since: r.now.Unix()}
	set := func(s objects.StorageState) { card.State = s; r.desk.page.Storages = []objects.StorageCard{card} }
	set(objects.Works)
	look("low sto_a over", "full sto_a over", "away sto_a over", "gone notes-files over", "gone notes-far over")
	look()
	set(objects.NearlyFull)
	look("low sto_a")
	look()
	set(objects.NoWrites)
	look("full sto_a", "low sto_a over")
	set(objects.Away)
	look()
	r.now = r.now.Add(awayFor + time.Second)
	look("away sto_a")
	set(objects.Works)
	r.desk.all[0].Closed = objects.ClosedGone
	look("gone notes-files", "full sto_a over", "away sto_a over")
	r.desk.page.Old = []objects.StorageOldFiles{{Move: "m", Bucket: pictures, Since: r.now.Unix()}, {Move: "k", Bucket: pictures, Since: 1, Kept: true}}
	look()
	r.now = r.now.Add(oldFiles)
	look("old m")
	r.desk.all = r.desk.all[1:]
	set(objects.NearlyFull)
	look("low sto_a", "gone notes-files over")
	r.desk.page.Storages = nil
	look("low sto_a over")
	look()
	r.Forget(t.Context(), "notes-far")
	if n := r.told; len(n) != 1 || n[0].Kind != NoticeGone || n[0].Key != "notes-far" || !n[0].Over {
		t.Fatalf("%+v", n)
	}
}

func TestCareWithoutBackupsKeepsNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.o.Copier = nil
	r.ok(r.copies(t.Context()))
	_, err := r.BucketsBeside(t.Context(), "notes", nil)
	r.is(err, objects.ErrNotBuilt)
	r.is(r.SaveBuckets(t.Context(), "notes", serverapps.CopyByHand, nil), objects.ErrNotBuilt)
	r.Forget(t.Context(), pictures)
}

func TestOnlyLostFilesWithoutACopyWaitForTheBackups(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	reads := 0
	r.o.Read = func(context.Context, string) (bool, error) { reads++; return true, nil }
	choose := func(at int64, waits bool) {
		t.Helper()
		reads = 0
		_, err := r.ChooseBuckets(t.Context(), "notes", at, true)
		r.ok(err)
		if (reads > 0) != waits {
			t.Fatalf("asked %d times", reads)
		}
	}
	choose(1, false)
	r.desk.all[0].Closed = objects.ClosedGone
	choose(1, true)
	r.desk.all[0].Closed = ""
	r.ok(r.SaveBuckets(t.Context(), "notes", serverapps.CopyByHand, nil))
	r.desk.all[0].Closed = objects.ClosedGone
	at := r.kept()[0].Created
	choose(at, false)
	choose(at+1, true)
}
