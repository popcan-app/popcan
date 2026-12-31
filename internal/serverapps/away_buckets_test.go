package serverapps_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (r *rig) bucketOf(name, key string) string {
	r.t.Helper()
	b := did[db.StorageBucket](r.t)(r.st.Q.StorageBucketGet(r.t.Context(), name))
	for _, k := range did[[]db.StorageKey](r.t)(r.st.Q.StorageKeys(r.t.Context())) {
		if k.ID == key && k.App != b.App {
			r.t.Fatalf("the bucket is of %q, its key of %q", b.App, k.App)
		}
	}
	return b.App
}

func TestBucketsGoWithAnAppThatIsPutAway(t *testing.T) {
	t.Parallel()
	r, d := withDesk(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	awayScenes[0].set(r)
	q := r.st.Q
	must(q.StoragePlaceAdd(t.Context(), db.StoragePlaceAddParams{ID: "sto_a", Name: "A", Kind: "own", State: "ready"}))
	must(q.StorageBucketAdd(t.Context(), db.StorageBucketAddParams{Name: "files", App: app, Slot: "files", Storage: "sto_a", Bucket: "files"}))
	must(q.StorageKeyAdd(t.Context(), db.StorageKeyAddParams{ID: "PC1", Kind: string(objects.KeyApp), App: app, Rights: "[]"}))
	if j := r.ended(putAway(r).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	id := r.aways()[0].ID
	if at := r.bucketOf("files", "PC1"); at != spec.AwayOf(id) {
		t.Fatal(at)
	}
	if j := r.ended(bringAway(r).ID); j.Status != serverapps.JobDone || r.bucketOf("files", "PC1") != app {
		t.Fatalf("%+v %s", j, r.bucketOf("files", "PC1"))
	}
	r.ended(putAway(r).ID)
	id = r.aways()[0].ID
	d.fail(objects.ErrAway)
	if err := r.m.DeleteAway(t.Context(), id, owner); err == nil || len(r.aways()) != 1 {
		t.Fatal("deleted for good while its storage is away", err)
	}
	d.fail(nil)
	// The clock goes on with a deletion that was cut, so it can be at it too.
	if err := r.m.DeleteAway(t.Context(), id, owner); !errors.Is(err, serverapps.ErrNotFound) {
		must(err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !slices.Equal(slices.Compact(d.ended), []string{spec.AwayOf(id) + " false"}) || len(r.aways()) != 0 {
		t.Fatal(d.ended, r.aways())
	}
}
