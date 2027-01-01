package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (r *rig) pull(name string) {
	r.t.Helper()
	if err := os.Rename(filepath.Join(r.disks.Root, name), filepath.Join(r.disks.Root, ".drawer-"+name)); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) plugAgain(name string) {
	r.t.Helper()
	if err := os.Rename(filepath.Join(r.disks.Root, ".drawer-"+name), filepath.Join(r.disks.Root, name)); err != nil {
		r.t.Fatal(err)
	}
}

func (r *appRig) keeps(app string, in ...string) {
	r.t.Helper()
	if err := r.SetAppPlan(r.t.Context(), app, presetLight, in); err != nil {
		r.t.Fatal(err)
	}
}

func TestTheFirstCopyOfAnAppIsMadeOnAnotherDisk(t *testing.T) {
	t.Parallel()
	r := withApps(t)
	far := r.disk("far")
	r.keeps("notes", places.Here, far)
	c := r.save("notes", "x", AppOrder{})
	if r.state(c.ID, far) != spotDone || r.state(c.ID, places.Here) != spotWaiting {
		t.Fatalf("%+v", c.Places)
	}
	r.pumped()
	if r.state(c.ID, places.Here) != spotDone {
		t.Fatalf("it never came to this server: %+v", r.of("notes"))
	}
	if behind, err := r.AppsBehind(t.Context()); err != nil || len(behind) != 0 {
		t.Error(behind, err)
	}
	r.keeps("films", far)
	c = r.save("films", "y", AppOrder{})
	r.pumped()
	if r.state(c.ID, far) != spotDone || r.state(c.ID, places.Here) != "" || there(filepath.Join(AreasDir(r.data), "app-films")) {
		t.Fatalf("the main disk fills with what the owner keeps on another one: %+v", r.of("films"))
	}
	r.text = ""
	if err := r.BringApp(t.Context(), "films", c.ID, r.by(), nil); err != nil || r.text != "y" {
		t.Fatal(r.text, err)
	}
}

func TestWhereTheFirstCopyGoes(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		here  bool
		slice bool
		away  bool
		// lies says that the app is on that other disk.
		lies  bool
		space int64
		want  string
		err   error
	}{
		"another disk":                    {here: true, want: "far"},
		"the same drive":                  {here: true, slice: true, want: places.Here},
		"the same drive and nothing else": {slice: true, want: "far"},
		"the disk is away":                {here: true, away: true, want: places.Here},
		"away and nothing else":           {away: true, err: engine.ErrPlaceGone},
		"the disk is nearly full":         {here: true, space: diskSpare - 1, want: places.Here},
		"nearly full and nothing else":    {space: diskSpare - 1, err: errNoRoom},
		"the app is on that disk":         {here: true, lies: true, want: places.Here},
		"on that disk and nothing else":   {lies: true, want: "far"},
		"just enough room":                {here: true, space: diskSpare, want: "far"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := rigged(t)
			if x.slice {
				r.disks.OnMain("far")
			}
			far := r.disk("far")
			if r.space = x.space; x.away {
				r.pull("far")
			}
			plan := BackupPlan{Preset: presetLight, Places: []string{far}}
			if x.here {
				plan.Places = []string{places.Here, far}
			}
			if x.lies {
				if err := errors.Join(r.st.Q.ServerAppCreate(t.Context(), db.ServerAppCreateParams{ID: "films", State: "running"}), func() error {
					_, err := r.st.Q.ServerAppSeatSet(t.Context(), db.ServerAppSeatSetParams{ID: "films", Seat: enginetest.DiskID("far")})
					return err
				}()); err != nil {
					t.Fatal(err)
				}
			}
			pl, err := r.firstPlace(t.Context(), ThingOfApp("films"), plan)
			if want := map[string]string{"far": far, places.Here: places.Here}[x.want]; pl.ID != want || !errors.Is(err, x.err) {
				t.Errorf("%q, want %q: %v", pl.ID, want, err)
			}
		})
	}
}

func TestTheFirstCopyOfABucketGoesToAnotherDiskThanItsStorage(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	far, ctx := r.disk("far"), t.Context()
	plan := BackupPlan{Preset: presetLight, Places: []string{places.Here, far}}
	for name, x := range map[string]struct{ disk, want string }{"main": {"", far}, "further": {enginetest.DiskID("far"), places.Here}} {
		if err := errors.Join(
			r.st.Q.StoragePlaceAdd(ctx, db.StoragePlaceAddParams{ID: "sto_" + name, Name: name, Kind: "own", State: "ready", Disk: x.disk}),
			r.st.Q.StorageBucketAdd(ctx, db.StorageBucketAddParams{Name: name, Storage: "sto_" + name, Bucket: name}),
		); err != nil {
			t.Fatal(err)
		}
		if pl, err := r.firstPlace(ctx, ThingOfApp(spec.BucketOf(name)), plan); err != nil || pl.ID != x.want {
			t.Errorf("%s: %q, want %q: %v", name, pl.ID, x.want, err)
		}
	}
}

func TestNoCopyCanBeMadeWhileItsDiskIsAway(t *testing.T) {
	t.Parallel()
	r := withApps(t)
	far := r.disk("far")
	r.keeps("films", far)
	says := func(want string) {
		t.Helper()
		if st, err := r.AppCopies(t.Context(), "films"); err != nil || st.Problem != want {
			t.Fatalf("%q, want %q: %v", st.Problem, want, err)
		}
	}
	says("")
	r.pull("far")
	says("place")
	r.keeps("films", places.Here, far)
	says("")
	r.keeps("films", far)
	r.plugAgain("far")
	says("")
}

func TestACopyThatDoesNotFitHereStaysOnItsDisk(t *testing.T) {
	t.Parallel()
	r := withApps(t)
	far := r.disk("far")
	r.keeps("films", places.Here, far)
	free := int64(hereSpare)
	r.svc.SetFree(func() (int64, error) { return free, nil })
	r.space = 1 << 40
	if got := r.RoomFor(t.Context(), "films"); got != r.space {
		t.Error("the room of the wrong disk is measured:", got)
	}
	c := r.save("films", "x", AppOrder{})
	r.pumped()
	if r.state(c.ID, far) != spotDone || r.state(c.ID, places.Here) != "" {
		t.Fatalf("%+v", r.of("films"))
	}
	free += 1 << 20
	r.c.t = r.c.t.Add(24 * time.Hour)
	c = r.save("films", "xy", AppOrder{})
	r.pumped()
	if r.state(c.ID, places.Here) != spotDone {
		t.Fatalf("%+v", r.of("films"))
	}
}

func TestADiskWithLittleRoomTakesNoBackup(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	far := r.disk("far")
	r.space = diskSpare - 1
	it := r.made()
	r.pumped()
	if r.state(it.ID, far) != spotWaiting || r.state(it.ID, places.Here) != spotDone {
		t.Fatalf("%+v", r.items())
	}
	if n := r.told.take(); len(n) != 1 || n[0].Place != far || n[0].Why != TroubleNoSpace {
		t.Fatalf("%+v", n)
	}
}

func TestADiskPulledDuringWorkIsAwayAndNotDamaged(t *testing.T) {
	t.Parallel()
	r := withApps(t)
	far := r.disk("far")
	r.keeps("notes", far)
	r.save("notes", "x", AppOrder{})
	r.told.take()
	for _, why := range []error{engine.ErrDamaged, engine.ErrCannotRun} {
		by := r.by()
		by.Save = func(context.Context, engine.Visit, func(engine.Progress)) (engine.Snapshot, error) {
			r.pull("far")
			return engine.Snapshot{}, why
		}
		if _, err := r.SaveApp(t.Context(), AppOrder{ID: NewAppCopy(), App: "notes", Plan: "h", Trigger: triggerManual}, by, nil); !errors.Is(err, engine.ErrPlaceGone) {
			t.Error(why, "became", err)
		}
		r.plugAgain("far")
	}
	if row, _, err := r.areaOf(t.Context(), ThingOfApp("notes"), far); err != nil || row.Error == string(TroubleDamaged) {
		t.Errorf("%+v %v", row, err)
	}
	if n := r.told.take(); len(n) != 0 {
		t.Errorf("%+v", n)
	}
	if st, err := r.Status(t.Context()); err != nil || st.Blocked != "" {
		t.Error(st.Blocked, err)
	}
}

func TestACopyWaitsForTheDiskItLiesOn(t *testing.T) {
	t.Parallel()
	r := withApps(t)
	one, two := r.disk("one"), r.disk("two")
	r.keeps("notes", one, two)
	c := r.save("notes", "x", AppOrder{})
	r.pull("one")
	r.pumped()
	if r.state(c.ID, two) != spotWaiting {
		t.Fatalf("it is forgotten while its disk is away: %+v", r.of("notes"))
	}
	r.plugAgain("one")
	r.pumped()
	if r.state(c.ID, two) != spotDone {
		t.Fatalf("%+v", r.of("notes"))
	}
	for name, off := range map[string]string{"three": "one", "four": "two"} {
		next := r.disk(name)
		r.keeps("notes", one, two, next)
		r.pull(off)
		r.pumped()
		if r.state(c.ID, next) != spotDone {
			t.Errorf("%s waits for disk %s although the copy lies on another one too: %+v", name, off, r.of("notes"))
		}
		r.plugAgain(off)
	}
}

// visitor is a disk that comes and goes.
func (r *rig) visitor(name string) (place string, out *[]string) {
	r.t.Helper()
	out = &[]string{}
	r.comes = map[string]bool{enginetest.DiskID(name): true}
	r.unplug = func(disk string) (bool, error) {
		*out = append(*out, disk)
		r.pull(name)
		return true, nil
	}
	return r.disk(name), out
}

func TestADiskThatComesAndGoes(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	place, out := r.visitor("copies")
	if _, err := r.SetPlan(t.Context(), BackupPlanChange{Preset: presetLight, Schedule: defaultCron, Places: []string{place}}); err != nil {
		t.Fatal(err)
	}
	r.pull("copies")
	for range 3 {
		r.c.t = r.c.t.Add(24 * time.Hour)
		r.tick(t.Context())
	}
	if all, n := r.items(), r.told.take(); len(all) != 0 || len(n) != 0 {
		t.Fatalf("a disk in a drawer makes noise: %+v %+v", all, n)
	}
	if x, err := r.Places(t.Context()); err != nil || x.Items[1].Error != "" {
		t.Fatalf("%+v %v", x.Items, err)
	}
	for round := 1; round <= 2; round++ {
		r.plugAgain("copies")
		r.tick(t.Context())
		r.tick(t.Context())
		if all := r.items(); len(all) != round {
			t.Fatalf("round %d: %+v", round, all)
		}
		if n := r.told.take(); len(*out) != round || len(n) != 1 || !n[0].Unplug || n[0].Name != "copies" {
			t.Fatalf("round %d: %v %+v", round, *out, n)
		}
		r.c.t = r.c.t.Add(23 * time.Hour)
		r.tick(t.Context())
	}
}

func TestADiskThatComesAndGoesGetsWhatWaitedForIt(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	place, out := r.visitor("copies")
	first := r.made()
	r.pumped()
	r.pull("copies")
	r.tick(t.Context())
	it := r.made()
	r.tick(t.Context())
	if r.state(it.ID, place) != spotWaiting || len(*out) != 0 {
		t.Fatalf("%+v %v", r.items(), *out)
	}
	r.plugAgain("copies")
	r.fake.Fail("", enginetest.Copy, engine.ErrFailed)
	r.tick(t.Context())
	if len(*out) != 0 {
		t.Fatal("it is taken out although a backup did not come there")
	}
	r.fake.Fail("", enginetest.Copy, nil)
	r.c.t = r.c.t.Add(restFirst)
	r.tick(t.Context())
	r.tick(t.Context())
	if r.fake.Start(); len(*out) != 1 {
		t.Fatalf("%v %+v", *out, r.items())
	}
	r.plugAgain("copies")
	if r.state(it.ID, place) != spotDone || r.state(first.ID, place) != spotDone {
		t.Fatalf("%+v", r.items())
	}
}

func TestADiskWithMoreThanBackupsStays(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	_, out := r.visitor("copies")
	r.unplug = func(disk string) (bool, error) {
		*out = append(*out, disk)
		return false, nil
	}
	r.made()
	for range 4 {
		r.tick(t.Context())
	}
	if n := r.told.take(); len(*out) != 1 || slices.ContainsFunc(n, func(n Notice) bool { return n.Unplug }) {
		t.Fatalf("%v %+v", *out, n)
	}
}

func TestADiskThatIsNotPluggedInForLongIsToldOnce(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	place, _ := r.visitor("copies")
	r.made()
	r.pumped()
	unseen := func(want int) {
		t.Helper()
		if err := r.watchLate(t.Context()); err != nil {
			t.Fatal(err)
		}
		n := slices.DeleteFunc(r.told.take(), func(n Notice) bool { return !n.Unseen })
		if len(n) != want || want > 0 && n[0].Place != place {
			t.Fatalf("%+v, want %d", n, want)
		}
	}
	r.c.t = r.c.t.Add(unseenMost)
	unseen(0)
	r.pull("copies")
	r.c.t = r.c.t.Add(-time.Hour)
	unseen(0)
	r.c.t = r.c.t.Add(time.Hour)
	unseen(1)
	unseen(0)
	r.wire()
	unseen(0)
}

func TestANewServerOpensTheDiskOfTheOldOne(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.disk("usb")
	r.made()
	r.pumped()
	r.pull("usb")
	n := rigged(t)
	n.fake, n.disks = r.fake, r.disks
	n.wire()
	if _, err := n.UsePlace(t.Context(), onDisk("usb")); err != nil {
		t.Fatal(err)
	}
	if x := n.wants("none"); x.Error != TroubleAway {
		t.Fatalf("%+v", x)
	}
	asked := ""
	n.open = func(disk string) error {
		asked = disk
		r.plugAgain("usb")
		return nil
	}
	if _, err := n.UsePlace(t.Context(), onDisk("usb")); err != nil {
		t.Fatal(err)
	}
	if n.wants("locked"); asked != enginetest.DiskID("usb") {
		t.Fatalf("opened %q", asked)
	}
	n.opened(r.keyText())
}
