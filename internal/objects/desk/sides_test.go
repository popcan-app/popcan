package desk

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/gate"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (r *rig) second(bucket string) objects.StorageAsk {
	in := r.ask()
	in.Key, in.Secret, in.Bucket = "AKIDSECOND", "another-secret", bucket
	return in
}

func TestARealBucketServesOneAppThroughAnyStorage(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	all := r.provider("All")
	r.must(r.fake(away).MakeBucket(t.Context(), "later"))
	early := r.try(r.second("later"))
	if early.Status != passed {
		t.Fatalf("%+v", early)
	}
	_, err := r.ForApps().Give(t.Context(), "notes", want("files"), all)
	r.must(err)
	b, _ := r.Bucket("notes-files")
	if got := r.try(r.second(b.At.Bucket)); got.Code != "not-empty" {
		t.Fatalf("%+v", got)
	}
	_, err = r.Make(t.Context(), objects.Bucket{Name: "other", At: objects.Side{Storage: all, Bucket: "later"}})
	r.must(err)
	_, err = r.Add(t.Context(), objects.StorageAdd{Try: early.ID, Name: "Second"})
	r.is(err, objects.ErrInUse)

	r.must(r.Remove(t.Context(), "other", false))
	c, err := r.Add(t.Context(), objects.StorageAdd{Try: early.ID, Name: "Second"})
	r.must(err)
	_, err = r.Make(t.Context(), objects.Bucket{Name: "other", At: objects.Side{Storage: all, Bucket: "later"}})
	r.must(err)
	_, err = r.ForApps().Give(t.Context(), "photos", want("files"), c.ID)
	r.is(err, objects.ErrInUse)
	o, err := r.Offers(t.Context(), "", spec.Copies{}, 1)
	r.must(err)
	for _, x := range o {
		if x.ID == c.ID && x.Why != "one-bucket" {
			t.Fatal(o)
		}
	}
}

func TestOneBucketIsInTheListOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.put(away, objectstest.NewStore("mine"))
	in := r.ask()
	in.Bucket = "mine"
	first, second := r.try(in), r.try(r.second("mine"))
	_, err := r.Add(t.Context(), objects.StorageAdd{Try: first.ID, Name: "One"})
	r.must(err)
	_, err = r.Add(t.Context(), objects.StorageAdd{Try: second.ID, Name: "Two"})
	r.is(err, objects.ErrExists)
}

func TestABucketOfAnAppIsNotOffered(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	all := r.provider("All")
	_, err := r.ForApps().Give(t.Context(), "notes", want("files"), all)
	r.must(err)
	r.must(r.fake(away).MakeBucket(t.Context(), "free"))
	r.put(away, &denies{Store: r.fake(away), make: true})
	got := r.try(r.second(""))
	if len(got.Buckets) != 1 || got.Buckets[0] != "free" {
		t.Fatalf("%+v", got)
	}
}

func TestTheBackupsOfTwoBucketsNeverShareAName(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	home := r.home("Home")
	names := map[string]bool{}
	for _, x := range [][2]string{{"nextcloud-family-pictures", "original"}, {"nextcloud-family-pict", "d6e8c56525"}} {
		v, err := r.ForApps().Give(t.Context(), x[0], want(x[1]), home)
		r.must(err)
		names[spec.BucketOf(v.Buckets[x[1]])] = true
	}
	if len(names) != 2 {
		t.Fatal(names)
	}
}

func TestWhatIsInABucketThatWasNeverMadeStays(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	there := objectstest.NewStore("photos")
	r.put(away, there)
	in := r.ask()
	in.Bucket = "photos"
	got := r.try(in)
	c, err := r.Add(t.Context(), objects.StorageAdd{Try: got.ID, Name: "One"})
	r.must(err)
	write(t, there, "photos", "holiday", "x")
	there.Fault(func(f *objectstest.Faults) { f.Silent = true })
	_, err = r.ForApps().Give(t.Context(), "notes", want("files"), c.ID)
	r.is(err, objects.ErrAway)
	there.Fault(func(f *objectstest.Faults) { f.Silent = false })
	r.must(r.ForApps().End(t.Context(), "notes", true))
	if there.Files("photos")["holiday"] != "x" {
		t.Fatal("a file from before the app is gone")
	}
	if _, ok := r.Bucket("notes-files"); ok {
		t.Fatal("the bucket is still in the list")
	}
}

func TestABucketThatWasNeverMadeGoesWhenItIsEmpty(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id := r.provider("Cloud")
	r.must(r.st.Q.StorageBucketAdd(t.Context(), db.StorageBucketAddParams{Name: "a", Storage: id, Bucket: "a-empty", CreatedAt: 1}))
	r.must(r.st.Q.StorageBucketAdd(t.Context(), db.StorageBucketAddParams{Name: "b", Storage: id, Bucket: "b-full", CreatedAt: 1}))
	r.must(r.fake(away).MakeBucket(t.Context(), "a-empty"))
	r.must(r.fake(away).MakeBucket(t.Context(), "b-full"))
	write(t, r.fake(away), "b-full", "x", "x")
	r.again()
	r.must(r.Remove(t.Context(), "a", true))
	r.must(r.Remove(t.Context(), "b", true))
	all, err := r.fake(away).Buckets(t.Context())
	r.must(err)
	if len(all) != 1 || all[0] != "b-full" || r.fake(away).Files("b-full")["x"] != "x" {
		t.Fatal(all)
	}
}

func TestARestoredBucketGoesBackToTheSideThatHolds(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	home, cloud := r.home("Home"), r.provider("Cloud")
	_, err := r.ForApps().Give(t.Context(), "notes", want("files"), home)
	r.must(err)
	b, _ := r.Bucket("notes-files")
	to := objects.Side{Storage: cloud, Bucket: "there"}
	r.must(r.fake(away).MakeBucket(t.Context(), to.Bucket))
	r.must(r.Switch(t.Context(), b.Name, b.At, to, nil))
	r.must(r.st.Q.StorageMoveAdd(t.Context(), db.StorageMoveAddParams{
		ID: "mov_1", Bucket: b.Name, FromStorage: home, FromBucket: b.At.Bucket, ToStorage: cloud, ToBucket: to.Bucket, Step: "over", Data: "{}", Now: 1,
	}))
	old := func(is string) {
		_, err := r.st.Q.StorageMoveOld(t.Context(), db.StorageMoveOldParams{Old: is, ID: "mov_1"})
		r.must(err)
	}
	old("there")
	raw, err := json.Marshal(Moved{Storage: home, Bucket: b.At.Bucket})
	r.must(err)
	write(t, r.fake(away), to.Bucket, objects.Mark+"mov_1", string(raw))
	_, err = r.st.DB.ExecContext(t.Context(), "UPDATE storage_buckets SET closed = 'unseen'")
	r.must(err)
	r.again()
	r.once()
	p, err := r.Page(t.Context())
	r.must(err)
	if is, _ := r.Bucket(b.Name); is.Closed != objects.ClosedMoved || len(p.Old) != 0 {
		t.Fatal(is, p.Old)
	}
	old("removing")
	_, err = r.ChangeBucket(t.Context(), b.Name, objects.BucketChange{Side: "new"})
	r.is(err, objects.ErrInUse)
	old("there")
	_, err = r.ChangeBucket(t.Context(), b.Name, objects.BucketChange{Side: "new"})
	r.must(err)
	m, err := r.st.Q.StorageMoveGet(t.Context(), "mov_1")
	r.must(err)
	if is, _ := r.Bucket(b.Name); is.At.Storage != home || is.At.Bucket != b.At.Bucket || is.Closed != "" || m.Step != "ended" || m.Old != "" {
		t.Fatal(is, m)
	}
	p, err = r.Page(t.Context())
	r.must(err)
	mark := r.fake(away)
	marks, err := mark.List(t.Context(), to.Bucket, objects.Mark, "", "", 1)
	r.must(err)
	if len(p.Old) != 1 || p.Old[0].Storage != cloud || p.Old[0].Bucket != b.Name || p.Old[0].Since != marks.Objects[0].Changed.Unix() || p.Old[0].Kept || p.Old[0].Until != 0 {
		t.Fatalf("%+v", p.Old)
	}
}

func TestNoChangeGoesToASideNobodyIsSureOf(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root reads every file")
	}
	r := newRig(t)
	home, cloud := r.home("Home"), r.provider("Cloud")
	_, err := r.ForApps().Give(t.Context(), "notes", want("files"), home)
	r.must(err)
	b, _ := r.Bucket("notes-files")
	to := objects.Side{Storage: cloud, Bucket: "there"}
	r.must(r.fake(away).MakeBucket(t.Context(), to.Bucket))
	for _, s := range []*objectstest.Store{r.real(home), r.fake(away)} {
		name := b.At.Bucket
		if s == r.fake(away) {
			name = to.Bucket
		}
		write(t, s, name, "a", "x")
	}
	g := gate.New(gate.Options{Table: r, Storages: r, Clients: r})
	h, err := g.Hold(t.Context(), b.Name, 20*time.Second)
	r.must(err)
	gone := make(chan error, 1)
	go func() {
		_, err := g.Inside().Delete(t.Context(), b.Name, []string{"a"})
		gone <- err
	}()
	var path string
	r.must(r.st.DB.QueryRowContext(t.Context(), "SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&path))
	wal := filepath.Clean(path) + "-wal"
	r.must(os.Chmod(wal, 0))
	if err := h.Switch(t.Context(), func(ctx context.Context) error {
		return r.Switch(ctx, b.Name, b.At, to, func(*sql.Tx) error { return nil })
	}); err == nil {
		t.Fatal("a switch that is not on the disk was a yes")
	}
	if len(r.real(home).Files(b.At.Bucket)) != 1 {
		t.Fatal("a delete went to the side that was left")
	}
	r.is(r.Remove(t.Context(), b.Name, true), objects.ErrClosed)
	r.is(r.CloseGone(t.Context(), b.Name), objects.ErrClosed)
	r.must(os.Chmod(wal, 0o600))
	r.later(2 * settleWait)
	r.must(<-gone)
	if len(r.real(home).Files(b.At.Bucket)) != 1 || len(r.fake(away).Files(to.Bucket)) != 0 {
		t.Fatal(r.real(home).Files(b.At.Bucket), r.fake(away).Files(to.Bucket))
	}
}
