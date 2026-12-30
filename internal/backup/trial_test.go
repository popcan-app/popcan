package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (r *rig) row(place string) db.BackupArea {
	r.t.Helper()
	row, ok, err := r.areaOf(r.t.Context(), ThingPopcan, place)
	if err != nil || !ok {
		r.t.Fatal(ok, err)
	}
	return row
}

func (r *rig) errorOf(place string) BackupTrouble {
	r.t.Helper()
	x, err := r.placeNow(r.t.Context(), place)
	if err != nil {
		r.t.Fatal(err)
	}
	return x.Error
}

func TestAPlaceIsFullUntilACopyWentThere(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	r.made()
	r.pumped()
	r.fake.Fail("", enginetest.Copy, engine.ErrNoSpace)
	it := r.made()
	r.pumped()
	if got := r.errorOf(disk); got != TroubleNoSpace {
		t.Fatal(got)
	}
	r.mark(r.looked, r.row(disk).ID, false)
	r.pump(t.Context())
	if got := r.errorOf(disk); got != TroubleNoSpace {
		t.Fatalf("a look at a full place calls it %q", got)
	}
	r.fake.Fail("", enginetest.Copy, nil)
	first := slices.MinFunc(mapped(r.items()), func(a, b OwnBackup) int { return int(a.Created - b.Created) })
	if _, err := r.Delete(t.Context(), first.ID); err != nil {
		t.Fatal(err)
	}
	r.rested("copy "+r.row(disk).ID, engine.ErrNoSpace)
	r.pump(t.Context())
	if got := r.errorOf(disk); got != "" || r.state(it.ID, disk) != spotDone {
		t.Fatalf("%q %q", got, r.state(it.ID, disk))
	}
}

func mapped(m map[string]OwnBackup) []OwnBackup {
	var out []OwnBackup
	for _, x := range m {
		out = append(out, x)
	}
	return out
}

func TestTheRoomForABackupLeavesPicturesOut(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	put(t, filepath.Join(r.data, dirPictures, strings.Repeat("ab", 32)), strings.Repeat("p", 4<<20))
	r.made()
	last, err := r.List(t.Context(), "", 1)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(r.data, nameDB))
	if err != nil {
		t.Fatal(err)
	}
	size := linkedSize(filepath.Join(r.data, dirPictures), validPicture)
	if _, need := r.room(t.Context()); size > 0 && need > st.Size()+last.Items[0].Added+spare+2<<20 {
		t.Fatal(size, need)
	}
	if size == 0 {
		t.Fatal("the picture has no valid name")
	}
}

func TestABackupByHandStaysUntilTheNextDayIsOver(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.c.t = time.Date(2026, 3, 2, 9, 0, 0, 0, time.Local)
	var ids []string
	for range 3 {
		it, err := r.CreateNow(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, it.ID)
		r.c.t = r.c.t.Add(time.Hour)
	}
	r.c.t = time.Date(2026, 3, 3, 23, 59, 0, 0, time.Local)
	if err := r.keep(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if it := r.items()[id]; it.Status != itemDone {
			t.Fatalf("%+v", it)
		}
	}
	r.c.t = time.Date(2026, 3, 4, 0, 1, 0, 0, time.Local)
	if err := r.keep(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	if left := r.items(); len(left) != 1 || left[ids[2]].Status != itemDone {
		t.Fatalf("%+v", left)
	}
}

func TestBackupsFromBeforeARestoreDoNotPileUp(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	it := r.made()
	var copies []string
	for range 4 {
		r.c.t = r.c.t.Add(time.Hour)
		res, err := r.back(t.Context(), it.ID)
		if err != nil || res.Copy == "" {
			t.Fatalf("%+v %v", res, err)
		}
		copies = append(copies, res.Copy)
	}
	r.pumped()
	left := r.items()
	if len(left) != 3 || left[copies[2]].ID == "" || left[copies[3]].ID == "" {
		t.Fatalf("%+v", left)
	}
	if err := r.CancelRestore(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	if left := r.items(); left[copies[3]].ID != "" || left[copies[2]].ID == "" {
		t.Fatalf("%+v", left)
	}
}

func TestStartingOverLeavesAPlaceItsBackupsUntilItHasNewOnes(t *testing.T) {
	t.Parallel()
	for _, stolen := range []bool{false, true} {
		r := rigged(t)
		disk := r.disk("usb")
		first := r.made()
		r.pumped()
		before := r.keyNow()
		r.c.t = r.c.t.Add(time.Hour)
		r.fake.Fail("", enginetest.Copy, engine.ErrNoSpace)
		if _, err := r.StartOver(t.Context(), stolen); err != nil {
			t.Fatal(err)
		}
		r.pumped()
		if k := r.keyNow(); k.Over {
			t.Fatal("starting over waits for a full place")
		}
		text, err := r.ShowKey(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if left := r.items()[first.ID]; (left.Status == itemDone) == stolen || slices.Equal(text.Old, []string{before.Key}) == stolen {
			t.Fatalf("stolen %v: %+v %v", stolen, left, text.Old)
		}
		if facts, err := r.Key(t.Context()); err != nil || !stolen && (facts.Change == nil || facts.Change.Places[1].Done) {
			t.Fatalf("%+v %v", facts.Change, err)
		}
		r.fake.Fail("", enginetest.Copy, nil)
		r.pumped()
		if left := r.items(); left[first.ID].ID != "" || len(r.keyNow().Old) != 0 || len(left) != 1 || r.errorOf(disk) != "" {
			t.Fatalf("stolen %v: %+v", stolen, left)
		}
	}
}

func TestAPlaceThatLetsNothingGoEndsStartingOver(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	pl, err := r.book.Save(t.Context(), places.Place{Kind: places.KindS3, Name: "store", Address: "https://203.0.113.7", Bucket: "backups", AccessKey: "a", Secret: engine.NewSecret("s")},
		func(context.Context, places.Place) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	keys := r.keyNow()
	row := db.BackupArea{ID: "ba_left", Thing: ThingPopcan, Place: pl.ID, Name: ThingPopcan, OpensWith: keys.id(), Old: areaLeft}
	a, err := r.door(t.Context(), &row, keys.Key, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(r.fake.Init(t.Context(), a, nil), r.put(t.Context(), &row)); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	put(t, filepath.Join(src, "x"), "x")
	if _, err := r.fake.Backup(t.Context(), a, engine.Source{Folder: src}, nil, nil); err != nil {
		t.Fatal(err)
	}
	r.fake.Fail("", enginetest.Forget, engine.ErrRefused)
	r.pumped()
	if _, err := r.q.BackupAreaGet(t.Context(), row.ID); err == nil {
		t.Fatal("the area is still in the list")
	}
	if n := r.told.take(); len(n) != 1 || !n[0].Kept || n[0].Place != pl.ID {
		t.Fatalf("%+v", n)
	}
}

func TestALostServerShowsNoBackups(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.made()
	for _, dir := range []string{AreasDir(r.data), filepath.Join(r.data, dirKeys)} {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}
	st, err := r.Status(t.Context())
	if err != nil || st.Blocked != TroubleKey || st.Count != 0 || st.Bytes != 0 || st.LastGood != 0 || st.PlacesGood != 0 || st.Last != nil {
		t.Fatalf("%+v %v", st, err)
	}
}

type unmendable struct {
	engine.Engine
	area string
}

func (u *unmendable) Check(ctx context.Context, a engine.Area, part, of int) (engine.Report, error) {
	if a.Name == u.area {
		return engine.Report{Index: true}, engine.ErrDamaged
	}
	return u.Engine.Check(ctx, a, part, of)
}

func TestANewAreaBeginsAtOnceAfterDamageThatStays(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	it := r.made()
	was := r.row(places.Here)
	r.eng = &unmendable{r.fake, r.area(places.Here).Name}
	if err := r.Check(t.Context(), places.Here, true); err != nil {
		t.Fatal(err)
	}
	r.svc.Wait()
	now := r.row(places.Here)
	rows, err := r.q.BackupSpotsIn(t.Context(), now.ID)
	if now.ID == was.ID || err != nil || len(rows) == 0 || rows[0].BackupID == it.ID {
		t.Fatalf("%+v %+v %v", now, rows, err)
	}
}

func TestACopyOrACheckDoesNotHoldARestart(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	if err := r.svc.turn(t.Context()); err != nil || !r.MustEnd() {
		t.Fatal(err)
	}
	for kind, must := range map[string]bool{"copy": false, "check": false, "trial": false, "backup": true, "repair": true, "restore": true, "key": true} {
		if r.doing(t.Context(), BackupWork{Kind: kind}); r.MustEnd() != must {
			t.Errorf("%s: %v", kind, !must)
		}
	}
	r.end()
	if r.MustEnd() {
		t.Fatal("nothing goes on")
	}
}

func TestStartingOverSaysThatADiskCannotBeWritten(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	r.made()
	r.pumped()
	row, ok, err := r.areaOf(t.Context(), ThingPopcan, disk)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	a, err := r.door(t.Context(), &row, r.keyNow().Key, "")
	if err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(a.Reach.Folder, "locked")
	put(t, filepath.Join(locked, "x"), "x")
	if err := os.Chmod(locked, 0o500); err != nil { //nolint:gosec // a folder has to be opened
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // a folder has to be opened
	r.told.take()
	if _, err := r.StartOver(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		r.pumped()
	}
	if n := r.told.take(); len(n) != 1 || !n[0].Kept || n[0].Place != disk {
		t.Fatalf("%+v", n)
	}
	if k := r.keyNow(); k.Over || len(k.Old) != 0 {
		t.Fatal("starting over goes on")
	}
}

func TestAPhoneWhoseBackupsAreDamagedForGoodIsBackedUpSoon(t *testing.T) {
	t.Parallel()
	r, _ := phoned(t)
	ctx := t.Context()
	first := r.phoneMade(r.CreateWeekly)
	r.pumped()
	if r.PhoneAnew(ctx) || r.PhoneStatus(ctx).PhoneAnew {
		t.Fatal("a whole area is replaced")
	}
	row, ok, err := r.areaOf(ctx, ThingPhone, places.Here)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	keys, err := r.keys.read()
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.door(ctx, &row, keys.Key, "")
	if err != nil {
		t.Fatal(err)
	}
	r.eng = &unmendable{r.fake, a.Name}
	if err := r.check(ctx, &row, 1, 1); err != nil {
		t.Fatal(err)
	}
	if due, err := r.WeeklyDue(ctx); err != nil || !due || !r.PhoneAnew(ctx) || !r.PhoneStatus(ctx).PhoneAnew {
		t.Fatal("the damaged area is not replaced before a week is over", due, err)
	}
	if _, err := r.SetPhonePlan(ctx, BackupPlanChange{Preset: presetOff, Places: []string{places.Here}}); err != nil {
		t.Fatal(err)
	}
	if r.PhoneAnew(ctx) || r.PhoneStatus(ctx).PhoneAnew {
		t.Fatal("the phone is stopped although its plan is off")
	}
	if _, err := r.SetPhonePlan(ctx, BackupPlanChange{Preset: presetLight, Places: []string{places.Here}}); err != nil {
		t.Fatal(err)
	}
	r.fake.Fail("", enginetest.Backup, errors.New("boom"))
	if it, err := r.CreateWeekly(ctx); err == nil && it.Status == itemDone {
		t.Fatal("the backup did not fail")
	}
	if r.PhoneAnew(ctx) || !r.PhoneStatus(ctx).PhoneAnew {
		t.Fatal("a failed try is made again at once")
	}
	r.fake.Fail("", enginetest.Backup, nil)
	r.c.t = r.c.t.Add(2 * time.Hour)
	if !r.PhoneAnew(ctx) {
		t.Fatal("a failed try is never made again")
	}
	second := r.phoneMade(r.CreateWeekly)
	if second.ID == first.ID || r.PhoneAnew(ctx) || r.PhoneStatus(ctx).PhoneAnew {
		t.Fatal("the new area is not known")
	}
}

func TestAnAreaWithABrokenSnapshotIsGivenUp(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		check error
		kept  bool
	}{"mended": {}, "for good": {engine.ErrDamaged, true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := rigged(t)
			pl, err := r.book.Save(t.Context(), places.Place{Kind: places.KindS3, Name: "store", Address: "https://203.0.113.7", Bucket: "backups", AccessKey: "a", Secret: engine.NewSecret("s")},
				func(context.Context, places.Place) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			keys := r.keyNow()
			row := db.BackupArea{ID: "ba_left", Thing: ThingPopcan, Place: pl.ID, Name: ThingPopcan, OpensWith: keys.id(), Old: areaLeft}
			a, err := r.door(t.Context(), &row, keys.Key, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(r.fake.Init(t.Context(), a, nil), r.put(t.Context(), &row)); err != nil {
				t.Fatal(err)
			}
			src := t.TempDir()
			put(t, filepath.Join(src, "x"), "x")
			for i := range 2 {
				s, err := r.fake.Backup(t.Context(), a, engine.Source{Folder: src}, nil, nil)
				if err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					r.fake.Spoil(a, s.ID)
				}
			}
			r.fake.Fail("", enginetest.Repair, c.check)
			r.pumped()
			if _, err := r.q.BackupAreaGet(t.Context(), row.ID); err == nil {
				t.Fatal("the area is stuck")
			}
			if left, err := r.fake.List(t.Context(), a); !c.kept && (err != nil || len(left) != 0) {
				t.Fatal(left, err)
			}
			if n := r.told.take(); (len(n) == 1 && n[0].Kept) != c.kept {
				t.Fatalf("%+v", n)
			}
		})
	}
}
