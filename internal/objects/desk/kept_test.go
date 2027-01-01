package desk

import (
	"context"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestABucketThatIsGoneIsOpenedOnceItsFilesAreBack(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	home := r.home("Home")
	v, err := r.ForApps().Give(t.Context(), "notes", want("files"), home)
	r.must(err)
	name := v.Buckets["files"]
	is, _ := r.Bucket(name)
	all, err := r.Kept(t.Context())
	r.must(err)
	if len(all) != 1 || !all[0].Own || !all[0].Backup || all[0].App != "notes" || all[0].At.Name != spec.BucketOf(name) || all[0].At.App != own.App(home) || all[0].At.Folder != own.Folder(is.At.Bucket) {
		t.Fatalf("%+v", all)
	}
	r.must(r.real(home).RemoveBucket(t.Context(), is.At.Bucket))
	r.must(r.Up(t.Context(), home))
	if b, _ := r.Bucket(name); b.Closed != objects.ClosedGone {
		t.Fatalf("%+v", b)
	}
	r.must(r.real(home).MakeBucket(t.Context(), is.At.Bucket))
	r.must(r.Reopen(t.Context(), name))
	if b, _ := r.Bucket(name); b.Closed != "" {
		t.Fatalf("%+v", b)
	}
	for range 2 {
		r.must(r.CloseGone(t.Context(), name))
		r.must(r.Up(t.Context(), home))
		if b, _ := r.Bucket(name); b.Closed != objects.ClosedGone {
			t.Fatalf("an empty bucket hides the loss: %+v", b)
		}
	}
	r.is(r.CloseGone(t.Context(), "nobody"), objects.ErrNotFound)
	r.is(r.Reopen(t.Context(), "nobody"), objects.ErrNotFound)
	r.is(r.Up(t.Context(), "nobody"), objects.ErrNotFound)
	r.engine.Away(true)
	r.is(r.Up(t.Context(), home), objects.ErrAway)
}

func TestAnAppThatIsPutAwayTakesItsBucketAlong(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id := r.home("Home")
	hand := func(from, to string) {
		t.Helper()
		if n, err := r.st.Q.StorageBucketsHand(t.Context(), db.StorageBucketsHandParams{After: to, Before: from}); err != nil || n != 1 {
			t.Fatal(n, err)
		}
		if n, err := r.st.Q.StorageKeysHand(t.Context(), db.StorageKeysHandParams{After: to, Before: from}); err != nil || n != 1 {
			t.Fatal(n, err)
		}
	}
	old, err := r.ForApps().Give(t.Context(), "notes", want("files"), "")
	r.must(err)
	write(t, r.real(id), "notes-files", "a", "mine")
	away := spec.AwayOf(ids.New(spec.AwayID))
	hand("notes", away)
	d, err := r.Detail(t.Context(), "notes-files")
	r.must(err)
	if !d.PutAway || d.Removeable || d.Gone != 0 {
		t.Fatalf("%+v", d)
	}
	r.is(r.RemoveBucket(t.Context(), "notes-files"), objects.ErrInUse)
	other, err := r.ForApps().Give(t.Context(), "notes", want("files"), "")
	r.must(err)
	if other.Buckets["files"] == old.Buckets["files"] || other.Key == old.Key {
		t.Fatalf("another app got the files of the one put away: %+v", other)
	}
	if k, ok := r.Key(old.Key); !ok || k.App != away {
		t.Fatalf("%+v %v", k, ok)
	}
	r.must(r.ForApps().End(t.Context(), "notes", true))
	if got := r.real(id).Files("notes-files"); len(got) != 1 {
		t.Fatal(got)
	}
	hand(away, "notes")
	back, err := r.ForApps().Give(t.Context(), "notes", want("files"), "")
	r.must(err)
	if back.Buckets["files"] != "notes-files" || back.Key != old.Key || back.Secret.Open() != old.Secret.Open() {
		t.Fatalf("%+v", back)
	}
	hand("notes", away)
	r.must(r.ForApps().End(t.Context(), away, false))
	if all, _ := r.real(id).Buckets(t.Context()); slices.Contains(all, "notes-files") {
		t.Fatal(all)
	}
}

func TestWhatTheOwnerWasToldOutlivesARestart(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	for _, x := range []string{"old:mov_a", "away:sto_a", "old:mov_a"} {
		r.must(r.SetTold(t.Context(), x, true))
	}
	r.must(r.SetTold(t.Context(), "away:sto_a", false))
	r.again()
	if all, err := r.Told(t.Context()); err != nil || !slices.Equal(all, []string{"old:mov_a"}) {
		t.Fatal(all, err)
	}
}

func TestTheCardSaysWhenItsLastBackupWas(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	last := map[string]int64{"notes-files": 200, "photos-files": 100, "plain-files": 50}
	r.change = func(o *Options) {
		o.Backed = func(_ context.Context, bucket, _ string) (objects.BucketBackup, objects.Warning) {
			return objects.BucketBackup{Last: last[bucket]}, ""
		}
	}
	r.again()
	home := r.home("Home")
	says := func(want int64) {
		t.Helper()
		if c, err := r.Card(t.Context(), home); err != nil || c.Backup != want {
			t.Fatal(c.Backup, want, err)
		}
	}
	says(0)
	for _, app := range []string{"notes", "photos", "plain", "new"} {
		_, err := r.ForApps().Give(t.Context(), app, want("files"), home)
		r.must(err)
	}
	off := false
	_, err := r.ChangeBucket(t.Context(), "plain-files", objects.BucketChange{Backup: &off})
	r.must(err)
	says(100)
}
