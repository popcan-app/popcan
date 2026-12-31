package backup

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestABucketFollowsThePlanOfItsApp(t *testing.T) {
	r := withApps(t)
	ctx, name := t.Context(), spec.BucketOf("notes-files")
	r.disk("far")
	r.SetApps(func(_ context.Context, app string) AppWish {
		if app == name {
			return AppWish{With: "notes"}
		}
		return AppWish{}
	})
	if err := r.SetAppPlan(ctx, "notes", presetOff, nil); err != nil {
		t.Fatal(err)
	}
	st, err := r.AppCopies(ctx, name)
	if err != nil || st.Plan.Preset != presetOff {
		t.Fatalf("%+v %v", st.Plan, err)
	}
	r.save(name, "files", AppOrder{})
	if st, err = r.AppCopies(ctx, name); err != nil || len(st.Copies) != 1 {
		t.Fatalf("%+v %v", st, err)
	}
	if !isBucket(appThing+name) || isBucket(appThing+"notes") || isBucket(ThingPopcan) {
		t.Error("a bucket is taken for something else")
	}
	if !r.OnThisDisk([]string{places.Here}) || !r.OnThisDisk(nil) {
		t.Error("the place of this server is on another disk")
	}
}

func TestPopcanIsBackedUpUnlessThatWasDoneSince(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	count := func() int {
		t.Helper()
		all, err := r.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPopcan, Limit: 9})
		if err != nil {
			t.Fatal(err)
		}
		return len(slices.Clone(all))
	}
	at, was := r.c.t, count()
	r.c.t = r.c.t.Add(time.Hour)
	for range 2 {
		if err := r.After(ctx, at); err != nil {
			t.Fatal(err)
		}
	}
	if got := count(); got != was+1 {
		t.Fatalf("%d backups, want %d", got, was+1)
	}
}

func TestAnAppThatStandsStillWaitsForNoOtherCopy(t *testing.T) {
	r := withApps(t)
	kept, leave := r.KeepTurn(t.Context())
	other := make(chan error, 1)
	go func() {
		_, err := r.SaveApp(t.Context(), AppOrder{ID: NewAppCopy(), App: "photos", Plan: "h", Trigger: triggerSchedule}, r.by(), nil)
		other <- err
	}()
	time.Sleep(2 * turnEvery)
	for _, name := range []string{"notes", spec.BucketOf("notes-files")} {
		if _, err := r.SaveApp(kept, AppOrder{ID: NewAppCopy(), App: name, Plan: "h", Trigger: triggerRestore}, r.by(), nil); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * turnEvery)
	}
	if n := len(r.of("photos")); n != 0 {
		t.Fatal("another app was copied while one stood still")
	}
	leave()
	if err := <-other; err != nil || len(r.of("photos")) != 1 {
		t.Fatal(err)
	}
}
