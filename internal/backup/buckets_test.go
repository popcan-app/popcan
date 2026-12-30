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
