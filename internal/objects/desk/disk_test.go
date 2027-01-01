package desk

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (r *rig) onBig(name string) string {
	r.t.Helper()
	r.engine.Disk(big, 900<<30, 1000<<30)
	c, err := r.Add(r.t.Context(), objects.StorageAdd{Name: name, Disk: big})
	r.must(err)
	r.once()
	if c, err = r.Card(r.t.Context(), c.ID); err != nil || c.State != objects.Works {
		r.t.Fatalf("%+v %+v %v\n%s", c, c.Making, err, r.log)
	}
	return c.ID
}

func TestAStorageLiesOnAnotherDisk(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id := r.onBig("Pictures")
	c, err := r.Card(t.Context(), id)
	r.must(err)
	if c.Disk != big || c.DiskName != "Big" || c.Free != 900<<30 || c.Total != 1000<<30 {
		t.Fatalf("%+v", c)
	}
	if a := r.hidden(id); a == nil || a.Seat != big || a.State != run.Healthy {
		t.Fatalf("%+v", a)
	}
	r.again()
	r.once()
	if a := r.hidden(id); a == nil || a.Seat != big {
		t.Fatalf("%+v", a)
	}
	r.must(r.RemoveStorage(t.Context(), id))
	if r.hidden(id) != nil {
		t.Fatal("it stayed")
	}
}

func TestADiskThatTakesNoStorage(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	refused := func(disk string, want error) {
		t.Helper()
		_, err := r.Add(t.Context(), objects.StorageAdd{Name: "Pictures", Disk: disk})
		r.is(err, want)
	}
	refused("../x", objects.ErrInvalid)
	refused(big, objects.ErrNotFound)
	r.engine.Disk(big, 9<<30, 1000<<30)
	refused(big, objects.ErrFull)
	r.engine.Disk(big, 900<<30, 1000<<30)
	for why, want := range map[string]error{rooms.WhyFull: objects.ErrFull, rooms.WhyReadOnly: objects.ErrState, rooms.WhyTrouble: objects.ErrState} {
		r.why = why
		refused(big, want)
	}
	r.why = ""
	r.engine.Unplug(big)
	refused(big, objects.ErrDiskAway)
	r.change = func(o *Options) { o.Disks = nil }
	r.again()
	refused(big, objects.ErrNotFound)
	if r.stash.Len() != 0 {
		t.Fatal("something was made")
	}
}

func TestTheDiskOfAStorageIsPulledAndComesBack(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id := r.onBig("Pictures")
	home := r.home("Home")
	_, err := r.ForApps().Give(t.Context(), "notes", want("files"), id)
	r.must(err)
	r.engine.Unplug(big)
	r.once()
	c, err := r.Card(t.Context(), id)
	r.must(err)
	if c.State != objects.DiskAway || c.Free != 0 || len(c.Affected) != 1 {
		t.Fatalf("%+v", c)
	}
	if b, err := r.Detail(t.Context(), "notes-files"); err != nil || b.State != objects.BucketAway {
		t.Fatal(b, err)
	}
	all, err := r.Offers(t.Context(), "photos", spec.Copies{}, 1)
	r.must(err)
	for _, o := range all {
		if (o.Why == "away") != (o.ID == id) {
			t.Fatalf("%+v", all)
		}
	}
	if c, _ := r.Card(t.Context(), home); c.State != objects.Works {
		t.Fatal(c)
	}
	r.is(r.Up(t.Context(), id), objects.ErrAway)
	r.engine.Plug(big)
	r.once()
	if c, _ := r.Card(t.Context(), id); c.State != objects.Works || c.Free != 900<<30 {
		t.Fatalf("%+v\n%s", c, r.log)
	}
}

func TestTheDiskGoesInTheMaking(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.engine.Disk(big, 900<<30, 1000<<30)
	c, err := r.Add(t.Context(), objects.StorageAdd{Name: "Pictures", Disk: big})
	r.must(err)
	r.engine.Unplug(big)
	r.once()
	if c, err = r.Card(t.Context(), c.ID); err != nil || c.Making == nil || c.Making.Status != failed || c.Making.Code != string(objects.DiskAway) {
		t.Fatalf("%+v %+v %v", c, c.Making, err)
	}
}

func TestEachDiskHasItsFloor(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id, home := r.onBig("Pictures"), r.home("Home")
	r.engine.Disk(big, 7<<30, 1000<<30)
	r.mu.Lock()
	r.free = 7 << 30
	r.mu.Unlock()
	r.once()
	if c, _ := r.Card(t.Context(), id); c.State != objects.NoWrites {
		t.Fatal("the other disk fills up", c.State)
	}
	if c, _ := r.Card(t.Context(), home); c.State != objects.NearlyFull {
		t.Fatal(c.State)
	}
}

// wordless loses what a file says about itself, as a disk without extended attributes does.
type wordless struct{ objects.Client }

func (w wordless) Put(ctx context.Context, bucket, key string, body io.Reader, size int64, _ objects.Object, c objects.Condition) (string, error) {
	return w.Client.Put(ctx, bucket, key, body, size, objects.Object{}, c)
}

func TestADiskThatLosesWhatAFileSaysGetsNoStorage(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.engine.Disk(big, 900<<30, 1000<<30)
	c, err := r.Add(t.Context(), objects.StorageAdd{Name: "Pictures", Disk: big})
	r.must(err)
	s := objectstest.NewStore()
	r.put(c.ID, wordless{s})
	r.once()
	if c, err = r.Card(t.Context(), c.ID); err != nil || c.State != objects.Making || c.Making == nil || c.Making.Status != failed {
		t.Fatalf("%+v %+v %v", c, c.Making, err)
	}
	if left := s.Files(probeName); len(left) != 0 {
		t.Fatal(left)
	}
}

func TestOneDiskIsNoQuestion(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.home("Home")
	p, err := r.Page(t.Context())
	if err != nil || p.Disks != nil || p.Storages[0].Disk != "" || p.Storages[0].DiskName != "" {
		t.Fatalf("%+v %v", p, err)
	}
	r.engine.Disk(big, 900<<30, 1000<<30)
	p, err = r.Page(t.Context())
	r.must(err)
	if len(p.Disks) != 2 || p.Disks[1].Disk != big || !p.Disks[1].Suggested {
		t.Fatalf("%+v", p.Disks)
	}
}

func TestABackupOnTheSameDiskIsWarnedOfPerDisk(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.change = func(o *Options) {
		same := func(disk string) objects.Warning {
			if disk == big {
				return objects.SameDisk
			}
			return ""
		}
		o.New = func(_ context.Context, _ string, _ spec.Copies, disk string) objects.Warning { return same(disk) }
		o.Backed = func(_ context.Context, _, disk string) (objects.BucketBackup, objects.Warning) {
			return objects.BucketBackup{Last: 1}, same(disk)
		}
	}
	r.again()
	id, home := r.onBig("Pictures"), r.home("Home")
	all, err := r.Offers(t.Context(), "notes", spec.Copies{}, 1)
	r.must(err)
	for _, o := range all {
		if (o.Warning == objects.SameDisk) != (o.ID == id) {
			t.Fatalf("%+v", all)
		}
	}
	for app, at := range map[string]string{"notes": id, "photos": home} {
		_, err := r.ForApps().Give(t.Context(), app, want("files"), at)
		r.must(err)
		b, _ := r.Bucket(app + "-files")
		row := db.StorageBucket{Name: b.Name, Storage: at, Backup: 1}
		if _, w := r.backed(t.Context(), row); (w == objects.SameDisk) != (at == id) {
			t.Fatal(app, w)
		}
	}
}

func TestWhatCannotTakeThePlaceOfAStorage(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	home, cloud := r.home("Home"), r.provider("Cloud")
	r.engine.Disk(big, 15<<30, 1000<<30)
	refused := func(id string, to objects.StorageTo, want error) {
		t.Helper()
		_, err := r.MoveStorage(t.Context(), id, to)
		r.is(err, want)
	}
	refused("sto_none", objects.StorageTo{Disk: big}, objects.ErrNotFound)
	refused(cloud, objects.StorageTo{Disk: big}, objects.ErrUnsupported)
	refused(home, objects.StorageTo{Disk: big, Machine: "m_attic"}, objects.ErrUnsupported)
	refused(home, objects.StorageTo{}, objects.ErrInvalid)
	_, err := r.ForApps().Give(t.Context(), "notes", want("files"), home)
	r.must(err)
	r.Desk.mu.Lock()
	r.buckets["notes-files"].Bytes = 6 << 30
	r.Desk.mu.Unlock()
	refused(home, objects.StorageTo{Disk: big}, objects.ErrFull)
	r.engine.Unplug(big)
	refused(home, objects.StorageTo{Disk: big}, objects.ErrDiskAway)
	r.engine.Disk(big, 900<<30, 1000<<30)
	c, err := r.MoveStorage(t.Context(), home, objects.StorageTo{Disk: big})
	r.must(err)
	name := "Attic"
	if _, err := r.Change(t.Context(), home, objects.StorageChange{Name: &name}); err != nil {
		t.Fatal(err)
	}
	// One that is not wanted after all goes, and nothing happened to the other.
	if _, err := r.StopTry(t.Context(), c.Making.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Card(t.Context(), c.ID); !errors.Is(err, objects.ErrNotFound) {
		t.Fatal(err)
	}
	if c, err := r.Card(t.Context(), home); err != nil || c.State != objects.Works || !c.Usual {
		t.Fatal(c, err)
	}
}

func TestWhichBucketGoesOver(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	now := time.Now()
	ago := func(d time.Duration) int64 { return now.Add(-d).Unix() }
	for name, c := range map[string]struct {
		last db.StorageMove
		goes bool
	}{
		"it never moved":                {db.StorageMove{}, true},
		"it is on its way elsewhere":    {db.StorageMove{ID: "m", Step: "copy", ToStorage: "other"}, false},
		"it can go back to another":     {db.StorageMove{ID: "m", Step: "open", FromStorage: "other", ToStorage: "old"}, false},
		"that time is over":             {db.StorageMove{ID: "m", Step: "over", FromStorage: "other", ToStorage: "old"}, true},
		"the owner plans another place": {db.StorageMove{ID: "m", Step: "planned", ToStorage: "other"}, false},
		"it was refused now":            {db.StorageMove{ID: "m", Step: "planned", ToStorage: "new", StepAt: ago(time.Minute)}, false},
		"it was refused long ago":       {db.StorageMove{ID: "m", Step: "planned", ToStorage: "new", StepAt: ago(2 * time.Hour)}, true},
		"the owner stopped it now":      {db.StorageMove{ID: "m", Step: "ended", ToStorage: "new", EndedAt: ago(time.Minute)}, false},
		"it was stopped long ago":       {db.StorageMove{ID: "m", Step: "ended", ToStorage: "new", EndedAt: ago(2 * time.Hour)}, true},
		"the owner took it back":        {db.StorageMove{ID: "m", Step: "over", Back: 1, FromStorage: "new", ToStorage: "old"}, false},
		"and the old files are gone":    {db.StorageMove{ID: "m", Step: "ended", Back: 1, FromStorage: "new", ToStorage: "old", EndedAt: 1}, false},
	} {
		if got := r.goes(c.last, "new"); got != c.goes {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestAStorageOnAForgottenDiskCanBeRemoved(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id := r.onBig("Pictures")
	r.must(r.st.Q.DiskPut(t.Context(), db.DiskPutParams{ID: big, Name: "Big", Drives: "[]", State: "away"}))
	r.engine.Unplug(big)
	r.once()
	r.is(r.RemoveStorage(t.Context(), id), objects.ErrDiskAway)
	_, err := r.st.Q.DiskDelete(t.Context(), big)
	r.must(err)
	r.must(r.RemoveStorage(t.Context(), id))
	if _, err := r.Card(t.Context(), id); !errors.Is(err, objects.ErrNotFound) {
		t.Fatal(err)
	}
}
