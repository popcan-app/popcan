package move

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
)

const oneBucket = "sto_only"

// only adds a storage whose key opens one bucket.
func (r *rig) only(s *objectstest.Store, bucket string) {
	r.t.Helper()
	r.place(oneBucket, objects.Outside, allYes, bucket)
	r.set(func() { r.clients[oneBucket], r.stores[oneBucket] = s, s })
	r.again(false)
}

func (r *rig) foreign(s *objectstest.Store, bucket, name string) {
	r.t.Helper()
	_, err := s.Put(r.t.Context(), bucket, name, strings.NewReader("theirs"), 6, objects.Object{}, objects.Condition{})
	r.must(err)
}

func (r *rig) cleaned(id string) {
	r.t.Helper()
	r.wait("the end of the cleaning", func(objects.BucketMove) bool {
		row, err := r.st.Q.StorageMoveGet(r.t.Context(), id)
		r.must(err)
		return row.Old == ""
	})
}

// TestAPlanDeletesNoFilesOfOthers: only what a look wrote goes with a move that never began.
func TestAPlanDeletesNoFilesOfOthers(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(r *rig){
		"stopped": func(r *rig) { _, err := r.mover.Stop(r.t.Context(), files); r.must(err) },
		"expired": func(r *rig) { r.later(25 * time.Hour); r.again(false) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			r.fill(5)
			s := objectstest.NewStore("mine")
			r.only(s, "mine")
			m := r.planned(oneBucket)
			r.foreign(s, "mine", "holiday.jpg")
			r.foreign(s, "mine", objects.TryFolder+"left")
			_, err := r.mover.Start(t.Context(), files, m.ID)
			r.is(err, objects.ErrInUse)
			r.foreign(s, "mine", objects.TryFolder+"left")
			end(r)
			r.until(objects.MoveEnded)
			r.cleaned(m.ID)
			if got := s.Files("mine"); len(got) != 1 || got["holiday.jpg"] != "theirs" {
				t.Fatal(got)
			}
		})
	}
}

// TestALateCopyOfAStoppedMove arrives before the same bucket is given to another move.
func TestALateCopyOfAStoppedMove(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.times.settle = time.Second
	s := objectstest.NewStore("mine")
	r.only(s, "mine")
	r.put("a", "old text")
	m := r.planned(oneBucket)
	s.Fault(func(f *objectstest.Faults) { f.Late = true })
	_, err := r.mover.Start(t.Context(), files, m.ID)
	r.must(err)
	r.wait("it stands", func(m objects.BucketMove) bool { return m.Code == "away" })
	_, err = r.mover.Stop(t.Context(), files)
	r.must(err)
	stopped := time.Now()
	s.Fault(func(f *objectstest.Faults) { f.Late = false })
	r.put("a", "new text")
	time.Sleep(200 * time.Millisecond)
	_, err = r.mover.Look(t.Context(), files, oneBucket)
	r.is(err, objects.ErrInUse)
	s.Settle()
	r.cleaned(m.ID)
	if time.Since(stopped) < r.times.settle {
		t.Fatal("it did not wait")
	}
	if got := s.Files("mine"); len(got) != 0 {
		t.Fatal(got)
	}
	r.start(oneBucket)
	r.until(objects.MoveOpen)
	r.holds(map[string]string{"a": "new text"})
}

func (r *rig) closes(why string) {
	r.t.Helper()
	_, err := r.st.DB.ExecContext(r.t.Context(), "UPDATE storage_buckets SET closed = ? WHERE name = ?", why, files)
	r.must(err)
	r.again(false)
}

// TestOldFilesStayWhileTheBucketIsClosed: after a restore they may be the ones that count.
func TestOldFilesStayWhileTheBucketIsClosed(t *testing.T) {
	t.Parallel()
	for _, why := range []string{objects.ClosedUnseen, objects.ClosedMoved} {
		t.Run(why, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			r.fill(5)
			r.start(cloud)
			m := r.until(objects.MoveOpen)
			_, err := r.mover.Clean(t.Context(), files, m.ID, false)
			r.must(err)
			was := len(r.stores[home].Files(files))
			r.closes(why)
			_, err = r.mover.Clean(t.Context(), files, m.ID, true)
			r.is(err, objects.ErrClosed)
			_, err = r.st.DB.ExecContext(t.Context(), "UPDATE storage_moves SET old = 'removing' WHERE id = ?", m.ID)
			r.must(err)
			r.again(false)
			time.Sleep(200 * time.Millisecond)
			if got := len(r.stores[home].Files(files)); got != was {
				t.Fatalf("%d of %d files are left", got, was)
			}
			r.closes("")
			r.until(objects.MoveEnded)
		})
	}
}

func (r *rig) address(id, at string) {
	r.t.Helper()
	_, err := r.st.DB.ExecContext(r.t.Context(), "UPDATE storage_places SET address = ? WHERE id = ?", at, id)
	r.must(err)
}

// TestTwoStoragesAtOneAddress are one place, so a bucket taken through one is taken through the other.
func TestTwoStoragesAtOneAddress(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.start(cloud)
	m := r.until(objects.MoveOpen)
	real := r.side().Bucket
	r.place(oneBucket, objects.Outside, allYes, real)
	r.address(oneBucket, "https://"+cloud+".example")
	r.set(func() { r.clients[oneBucket], r.stores[oneBucket] = r.stores[cloud], r.stores[cloud] })
	r.again(false)
	_, err := r.mover.Clean(t.Context(), files, m.ID, true)
	r.must(err)
	r.until(objects.MoveEnded)
	_, err = r.mover.Look(t.Context(), files, oneBucket)
	r.is(err, objects.ErrInUse)

	r.put("a", "kept")
	_, err = r.st.DB.ExecContext(t.Context(), "UPDATE storage_moves SET step = 'over', old = 'there', from_storage = ?, from_bucket = ? WHERE id = ?", oneBucket, real, m.ID)
	r.must(err)
	r.again(false)
	_, err = r.mover.Clean(t.Context(), files, m.ID, true)
	r.must(err)
	r.until(objects.MoveEnded)
	r.holds(map[string]string{"a": "kept"})
}

// TestTheSideARestoredBucketLeavesCanBeDeleted: the database is from before the move, so only the mark tells of it.
func TestTheSideARestoredBucketLeavesCanBeDeleted(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.fill(5)
	was := r.side()
	r.must(r.stores[cloud].MakeBucket(t.Context(), "there"))
	r.foreign(r.stores[cloud], "there", "new.jpg")
	_, err := r.stores[home].Put(t.Context(), was.Bucket, objects.Mark+"mov_1", strings.NewReader(`{"storage":"sto_cloud","bucket":"there"}`), 40, objects.Object{}, objects.Condition{})
	r.must(err)
	_, err = r.st.DB.ExecContext(t.Context(), "UPDATE storage_buckets SET closed = 'moved', bytes = 700, files = 5")
	r.must(err)
	r.again(false)
	_, err = r.desk.ChangeBucket(t.Context(), files, objects.BucketChange{Side: "new"})
	r.must(err)
	changed, err := r.st.Q.StorageMovesChanged(t.Context())
	r.must(err)
	p, err := r.desk.Page(t.Context())
	r.must(err)
	if len(p.Old) != 1 || p.Old[0].Storage != home || p.Old[0].Bytes != 700 || p.Old[0].Files != 5 || p.Old[0].Since == 0 || changed < p.Old[0].Since {
		t.Fatalf("%+v %d", p.Old, changed)
	}
	r.again(false)
	_, err = r.mover.Clean(t.Context(), files, p.Old[0].Move, true)
	r.must(err)
	r.until(objects.MoveEnded)
	all, err := r.stores[home].Buckets(t.Context())
	r.must(err)
	if p, err = r.desk.Page(t.Context()); err != nil || len(p.Old) != 0 || len(all) != 0 || r.side().Bucket != "there" || r.stores[cloud].Files("there")["new.jpg"] != "theirs" {
		t.Fatal(p.Old, all, r.side(), err)
	}
}

// TestTheSideARestoredBucketDoesNotTakeCanBeDeleted: only the mark, which goes with the choice, tells of the newer files.
func TestTheSideARestoredBucketDoesNotTakeCanBeDeleted(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	want := r.fill(5)
	was := r.side()
	mark := func(id, bucket string) {
		t.Helper()
		raw := `{"storage":"sto_cloud","bucket":"` + bucket + `"}`
		_, err := r.stores[home].Put(t.Context(), was.Bucket, objects.Mark+id, strings.NewReader(raw), int64(len(raw)), objects.Object{}, objects.Condition{})
		r.must(err)
	}
	r.must(r.stores[cloud].MakeBucket(t.Context(), "there"))
	r.foreign(r.stores[cloud], "there", "new.jpg")
	r.must(r.stores[cloud].MakeBucket(t.Context(), "taken"))
	_, err := r.desk.Make(t.Context(), objects.Bucket{Name: "other", At: objects.Side{Storage: cloud, Bucket: "taken"}})
	r.must(err)
	mark("mov_1", "taken")
	mark("mov_2", "never-there")
	time.Sleep(2 * time.Millisecond)
	mark("mov_3", "there")
	_, err = r.st.DB.ExecContext(t.Context(), "UPDATE storage_buckets SET closed = 'moved', bytes = 700, files = 5 WHERE name = ?", files)
	r.must(err)
	r.again(false)
	_, err = r.desk.ChangeBucket(t.Context(), files, objects.BucketChange{Side: "old"})
	r.must(err)
	p, err := r.desk.Page(t.Context())
	r.must(err)
	if len(p.Old) != 1 || p.Old[0].Storage != cloud || p.Old[0].Bytes != 700 || !p.Old[0].Lossy || p.Old[0].Since == 0 {
		t.Fatalf("%+v", p.Old)
	}
	if n := len(r.stores[home].Files(was.Bucket)); n != len(want) {
		t.Fatal("a mark is left", n)
	}
	r.again(false)
	_, err = r.mover.Clean(t.Context(), files, p.Old[0].Move, true)
	r.must(err)
	r.until(objects.MoveEnded)
	all, err := r.stores[cloud].Buckets(t.Context())
	r.must(err)
	if len(all) != 1 || all[0] != "taken" || r.side().Storage != home {
		t.Fatal(all, r.side())
	}
	r.holds(want)
}

func TestTheNewestSideIsListedLastWithItsSize(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	was := r.side()
	for _, m := range [][2]string{{"mov_9", "older"}, {"mov_1", "newest"}} {
		r.must(r.stores[cloud].MakeBucket(t.Context(), m[1]))
		raw := `{"storage":"sto_cloud","bucket":"` + m[1] + `"}`
		_, err := r.stores[home].Put(t.Context(), was.Bucket, objects.Mark+m[0], strings.NewReader(raw), int64(len(raw)), objects.Object{}, objects.Condition{})
		r.must(err)
		time.Sleep(2 * time.Millisecond)
	}
	_, err := r.st.DB.ExecContext(t.Context(), "UPDATE storage_buckets SET bytes = 700 WHERE name = ?", files)
	r.must(err)
	r.closes(objects.ClosedMoved)
	_, err = r.desk.ChangeBucket(t.Context(), files, objects.BucketChange{Side: "old"})
	r.must(err)
	p, err := r.desk.Page(t.Context())
	r.must(err)
	if len(p.Old) != 2 {
		t.Fatalf("%+v", p.Old)
	}
	for _, o := range p.Old {
		row, err := r.st.Q.StorageMoveGet(t.Context(), o.Move)
		r.must(err)
		if newest := row.FromBucket == "newest"; o.Lossy != newest || (o.Bytes == 700) != newest {
			t.Fatalf("%s: %+v", row.FromBucket, o)
		}
	}
}

// TestAChoiceThatIsCutListsTheOtherSideOnce: the marks stay until all of them could be deleted.
func TestAChoiceThatIsCutListsTheOtherSideOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	was := r.side()
	r.must(r.stores[cloud].MakeBucket(t.Context(), "there"))
	raw := `{"storage":"sto_cloud","bucket":"there"}`
	_, err := r.stores[home].Put(t.Context(), was.Bucket, objects.Mark+"mov_1", strings.NewReader(raw), int64(len(raw)), objects.Object{}, objects.Condition{})
	r.must(err)
	r.set(func() { r.clients[home] = &undeleting{Client: r.stores[home], fails: 1} })
	r.closes(objects.ClosedMoved)
	_, err = r.desk.ChangeBucket(t.Context(), files, objects.BucketChange{Side: "old"})
	r.is(err, objects.ErrUnclear)
	_, err = r.desk.ChangeBucket(t.Context(), files, objects.BucketChange{Side: "old"})
	r.must(err)
	if p, err := r.desk.Page(t.Context()); err != nil || len(p.Old) != 1 {
		t.Fatal(p.Old, err)
	}
}

type undeleting struct {
	objects.Client
	fails int
}

func (u *undeleting) Delete(ctx context.Context, bucket string, keys []string) ([]string, error) {
	if u.fails--; u.fails >= 0 {
		return nil, objects.ErrUnclear
	}
	return u.Client.Delete(ctx, bucket, keys)
}

func TestALookAndANewBucketNeverChooseOneBucket(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.only(objectstest.NewStore("mine"), "mine")
	made := make(chan error, 1)
	r.mover.o.InBackups = func(string, string) bool {
		go func() {
			_, err := r.desk.Make(context.WithoutCancel(t.Context()), objects.Bucket{Name: "other", At: objects.Side{Storage: oneBucket}})
			made <- err
		}()
		select {
		case err := <-made:
			made <- err
		case <-time.After(300 * time.Millisecond):
		}
		return false
	}
	_, err := r.mover.Look(t.Context(), files, oneBucket)
	r.must(err)
	r.is(<-made, objects.ErrInUse)
}

func TestAnOwedMarkWaitsWhileTheBucketIsClosed(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.changed()
	s := r.stores[cloud]
	s.Fault(func(f *objectstest.Faults) { f.Silent = true })
	r.wait("dead", func(m objects.BucketMove) bool { return m.To.Dead })
	_, err := r.mover.Back(t.Context(), files, true)
	r.must(err)
	m := r.until(objects.MoveOver)
	at := r.moved(m)
	r.closes(objects.ClosedUnseen)
	s.Fault(func(f *objectstest.Faults) { f.Silent = false })
	time.Sleep(300 * time.Millisecond)
	if s.Files(at)[objects.Mark+m.ID] != "" {
		t.Fatal("a mark was written while nobody knows which side holds")
	}
	r.closes("")
	r.wait("the mark", func(objects.BucketMove) bool { return s.Files(at)[objects.Mark+m.ID] != "" })
}
