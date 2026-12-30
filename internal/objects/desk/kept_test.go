package desk

import (
	"testing"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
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
	r.is(r.Reopen(t.Context(), "nobody"), objects.ErrNotFound)
	r.is(r.Up(t.Context(), "nobody"), objects.ErrNotFound)
	r.engine.Away(true)
	r.is(r.Up(t.Context(), home), objects.ErrAway)
}
