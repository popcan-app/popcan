package backup

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/places"
)

// slowly keeps every call on the area of a place waiting.
func (r *rig) slowly(place string) func() {
	r.t.Helper()
	row, ok, err := r.areaOf(r.t.Context(), ThingPopcan, place)
	if err != nil || !ok {
		r.t.Fatal(ok, err)
	}
	a, err := r.door(r.t.Context(), &row, r.keyNow().Key, "")
	if err != nil {
		r.t.Fatal(err)
	}
	release := r.fake.Hold(a.Name)
	r.t.Cleanup(release)
	return release
}

func TestASlowPlaceHoldsUpNothingElse(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	ctx := t.Context()
	slow, quick := r.disk("slow"), r.disk("quick")
	first := r.made()
	r.pumped()
	release := r.slowly(slow)
	second := r.made()
	r.round(ctx)
	r.until(func() bool { w := r.laneWork(slow); return w != nil && w.Kind == "copy" })
	r.until(func() bool { return r.state(second.ID, quick) == spotDone && r.laneWork(quick) == nil })

	r.c.t = r.c.t.AddDate(0, 0, 1)
	if err := r.planned(ctx); err != nil {
		t.Fatal("a planned backup:", err)
	}
	third := r.disk("third")
	for _, place := range []string{places.Here, quick} {
		if err := r.Check(ctx, place, true); err != nil {
			t.Fatal("a check:", place, err)
		}
		r.until(func() bool { x, err := r.placeNow(ctx, place); return err == nil && x.Whole != 0 && x.Work == nil })
	}
	r.until(func() bool { return !r.svc.Running() })
	if _, err := r.ChangeKey(ctx); err != nil {
		t.Fatal("a change of the key ends the copy:", err)
	}
	r.round(ctx)
	r.until(func() bool { w := r.laneWork(slow); return w != nil })
	if _, err := r.Restore(ctx, first.ID, ""); err != nil {
		t.Fatal("a restore:", err)
	}
	r.until(func() bool { return !r.svc.Running() })
	if st, err := r.Status(ctx); err != nil || st.Pending != first.ID || st.Work != nil || r.MustEnd() {
		t.Fatalf("the restart waits for the slow place: %+v %v", st, err)
	}
	if x, err := r.placeNow(ctx, slow); err != nil || x.Work == nil {
		t.Fatalf("the place does not say what goes on there: %+v %v", x, err)
	}
	release()
	r.svc.Wait()
	for range 3 {
		r.pumped()
	}
	if r.state(second.ID, slow) != spotDone || r.state(second.ID, third) == spotWaiting || len(r.keyNow().Old) != 0 {
		t.Fatalf("%+v", r.items()[second.ID])
	}
}

func TestACheckGoesBeforeACopyAndOtherChecksWait(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	ctx := t.Context()
	slow := r.disk("slow")
	r.made()
	r.pumped()
	release := r.slowly(slow)
	r.made()
	r.round(ctx)
	r.until(func() bool { w := r.laneWork(slow); return w != nil && w.Kind == "copy" })
	if err := r.Check(ctx, slow, true); err != nil {
		t.Fatal(err)
	}
	r.until(func() bool { w := r.laneWork(slow); return w != nil && w.Kind == "check" })
	if err := r.Trial(ctx, slow); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	release()
	r.svc.Wait()
	r.pumped()
	if x, err := r.placeNow(ctx, slow); err != nil || x.Whole == 0 || x.Waiting != 0 || x.Error != "" {
		t.Fatalf("%+v %v", x, err)
	}
}

func TestNothingIsRemovedWhereASlowPlaceReads(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	ctx := t.Context()
	slow := r.disk("slow")
	first := r.made()
	r.pumped()
	release := r.slowly(slow)
	r.made()
	r.round(ctx)
	r.until(func() bool { w := r.laneWork(slow); return w != nil && w.Kind == "copy" })
	if _, err := r.Delete(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	r.Popcan.pump(ctx, "")
	if r.state(first.ID, places.Here) != spotDone {
		t.Fatal("it was deleted while a copy reads")
	}
	if _, err := r.reading(ctx, r.row(places.Here).ID); !errors.Is(err, errLater) {
		t.Fatal("the next copy goes before the deletion:", err)
	}
	release()
	r.svc.Wait()
	r.pumped()
	r.pumped()
	if it, ok := r.items()[first.ID]; ok {
		t.Fatalf("%+v", it)
	}
}

func TestWorkOnEveryPlaceEndsWhatOnlyBeginsAgain(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	ctx, end, err := r.lane(t.Context(), "far", rankPiece)
	if err != nil {
		t.Fatal(err)
	}
	go func() { <-ctx.Done(); end() }()
	if err := r.alone(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.lane(t.Context(), "far", rankFirm); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	r.end()
	_, end, err = r.lane(t.Context(), "far", rankFirm)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.alone(t.Context()); !errors.Is(err, ErrBusy) || r.svc.Running() {
		t.Fatal(err)
	}
	end()
}

func TestAPlaceElsewhereSaysHowMuchItHolds(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	ctx := t.Context()
	pl, err := r.book.Save(ctx, places.Place{Kind: places.KindS3, Name: "far", Address: "https://192.0.2.10", Bucket: "backups", AccessKey: "a", Secret: engine.NewSecret("b")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.usePlace(ctx, ThingPopcan, pl.ID); err != nil {
		t.Fatal(err)
	}
	r.made()
	r.pumped()
	r.pumped()
	x, err := r.placeNow(ctx, pl.ID)
	if err != nil || x.Count != 1 || x.Bytes == 0 {
		t.Fatalf("%+v %v", x, err)
	}
	r.fake.Fail("", "size", engine.ErrPlaceGone)
	r.made()
	r.pumped()
	if y, err := r.placeNow(ctx, pl.ID); err != nil || y.Count != 2 || y.Bytes != x.Bytes || y.Error != "" {
		t.Fatalf("%+v %v", y, err)
	}
}

func TestWithoutAPlanTheLastGoodBackupStays(t *testing.T) {
	t.Parallel()
	r, _ := phoned(t)
	ctx := t.Context()
	if _, err := r.SetPhonePlan(ctx, BackupPlanChange{Preset: presetOff, Places: []string{places.Here}}); err != nil {
		t.Fatal(err)
	}
	old := r.phoneMade(r.beforeUpdate)
	last := r.phoneMade(r.beforeUpdate)
	r.c.t = r.c.t.AddDate(0, 0, 60)
	if err := r.keepPhone(ctx); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	if all := r.phones(); len(all) != 1 || all[last.ID].Status != itemDone {
		t.Fatalf("%s %+v", old.ID, all)
	}
	r.phoneMade(r.beforeUpdate)
	r.pumped()
	if all := r.phones(); len(all) != 1 || all[last.ID].ID != "" {
		t.Fatalf("%+v", all)
	}

	if _, err := r.SetPlan(ctx, BackupPlanChange{Preset: presetOff, Schedule: defaultCron, Places: []string{places.Here}}); err != nil {
		t.Fatal(err)
	}
	good, err := r.createNow(ctx, triggerRestore)
	if err != nil {
		t.Fatal(err)
	}
	for range beforeKeep + 1 {
		r.c.t = r.c.t.Add(time.Hour)
		it, err := r.createNow(ctx, triggerRestore)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.st.DB.ExecContext(ctx, "UPDATE backup_spots SET state = 'damaged' WHERE backup_id = ?", it.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.st.DB.ExecContext(ctx, "UPDATE backup_items SET status = 'done' WHERE id = ?", good.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.keep(ctx); err != nil {
		t.Fatal(err)
	}
	if it := r.items()[good.ID]; it.Status != itemDone {
		t.Fatalf("%+v", it)
	}
}

func TestAPlaceThatHangsKeepsNoOtherFromItsCopies(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	ctx := t.Context()
	slow, quick := r.disk("slow"), r.disk("quick")
	first := r.made()
	r.pumped()
	release := r.slowly(slow)
	r.made()
	r.round(ctx)
	r.until(func() bool { w := r.laneWork(slow); return w != nil && w.Kind == "copy" })
	r.until(func() bool { return r.laneWork(quick) == nil })
	if _, err := r.Delete(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	third, err := r.CreateNow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		r.Popcan.pump(ctx, "")
		r.c.t = r.c.t.Add(wantFor / 2)
	}
	r.Popcan.pump(ctx, quick)
	if r.state(third.ID, quick) != spotDone {
		t.Fatalf("%+v", r.items()[third.ID])
	}
	release()
	r.svc.Wait()
	r.pumped()
	r.pumped()
	if _, ok := r.items()[first.ID]; ok {
		t.Fatal("it is never deleted")
	}
}

func TestWhatACutCopyLeftIsCleaned(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	r.made()
	r.pumped()
	r.fake.Fail("", enginetest.Copy, engine.ErrPlaceGone)
	it := r.made()
	r.pumped()
	name := r.area(disk).Name
	calls := slices.DeleteFunc(r.fake.Calls(), func(c enginetest.Call) bool {
		return c.Area != name || c.Op != enginetest.Copy && c.Op != enginetest.Prune
	})
	if len(calls) < 2 || calls[len(calls)-1].Op != enginetest.Prune || calls[len(calls)-2].Op != enginetest.Copy {
		t.Fatalf("%+v", calls)
	}
	r.fake.Fail("", enginetest.Copy, nil)
	r.pumped()
	if r.state(it.ID, disk) != spotDone {
		t.Fatal(r.state(it.ID, disk))
	}
}
