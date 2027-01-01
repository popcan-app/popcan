package move

import (
	"context"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

const (
	second = "notes-second"
	day    = 24 * time.Hour
)

// follows lets the desk work until the returned func is called.
func (r *rig) follows() (stop func()) {
	ctx, end := context.WithCancel(context.Background())
	var all sync.WaitGroup
	d := r.desk
	all.Go(func() { d.Run(ctx) })
	all.Go(func() {
		for ctx.Err() == nil {
			d.Follow(ctx)
			time.Sleep(5 * time.Millisecond)
		}
	})
	stop = sync.OnceFunc(func() { end(); all.Wait() })
	r.t.Cleanup(stop)
	return stop
}

func (r *rig) card(id string) objects.StorageCard {
	r.t.Helper()
	c, err := r.desk.Card(r.t.Context(), id)
	r.must(err)
	return c
}

func (r *rig) comes(what string, is func() bool) {
	r.t.Helper()
	end := time.Now().Add(60 * time.Second)
	for !is() {
		if time.Now().After(end) {
			r.t.Fatalf("%s did not come\n%s", what, r.log)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// toBig moves the storage with two buckets to the other disk and gives the one that follows it.
func (r *rig) toBig() (string, map[string]string) {
	r.t.Helper()
	r.apps.Disk(big, 900<<30, 1000<<30)
	_, err := r.st.DB.ExecContext(r.t.Context(), "UPDATE storage_places SET usual = 1 WHERE id = ?", home)
	r.must(err)
	r.again(false)
	_, err = r.desk.Make(r.t.Context(), objects.Bucket{Name: second, App: "notes", Slot: "second", At: objects.Side{Storage: home}})
	r.must(err)
	want := r.fill(12)
	c, err := r.desk.MoveStorage(r.t.Context(), home, objects.StorageTo{Disk: big})
	r.must(err)
	if c.Name != home || c.Disk != big || c.ID == home || c.State != objects.Making || c.Follows == nil || c.Follows.Storage != home {
		r.t.Fatalf("%+v %+v", c, c.Follows)
	}
	return c.ID, want
}

func (r *rig) at(bucket string) string {
	b, _ := r.desk.Bucket(bucket)
	return b.At.Storage
}

func TestAStorageTakesThePlaceOfAnother(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id, want := r.toBig()
	again, err := r.desk.MoveStorage(t.Context(), home, objects.StorageTo{Disk: big})
	if err != nil || again.ID != id {
		t.Fatal(again, err)
	}
	_, err = r.desk.MoveStorage(t.Context(), home, objects.StorageTo{})
	r.is(err, objects.ErrState)
	_, err = r.desk.MoveStorage(t.Context(), id, objects.StorageTo{})
	r.is(err, objects.ErrState)
	stop := r.follows()
	r.comes("both buckets", func() bool { return r.at(files) == id && r.at(second) == id })
	r.comes("the end of the moves", func() bool { f := r.card(id).Follows; return f.Done == 2 })
	c := r.card(id)
	if f := c.Follows; f.All != 2 || f.Bucket != "" || f.Until < r.now().Add(6*day).Unix() || !c.Usual {
		t.Fatalf("%+v %+v", c, f)
	}
	r.holds(want)
	offers, err := r.desk.Detail(t.Context(), files)
	r.must(err)
	for _, o := range offers.CanMoveTo {
		if o.ID == home {
			t.Fatal("something new can go to a storage that is left")
		}
	}
	r.later(6 * day)
	time.Sleep(300 * time.Millisecond)
	if len(shown(r.stores[home].Files(files))) != len(want) || r.card(home).ID != home {
		t.Fatal("the old files went before their time")
	}
	r.later(2 * day)
	r.comes("the end of the old one", func() bool { _, ok := r.desk.Storage(home); return !ok })
	r.comes("the end of the order", func() bool { return r.card(id).Follows == nil })
	stop()
	r.holds(want)
	if left := r.stores[home].Files(files); len(left) != 0 {
		t.Fatal(left)
	}
	r.again(false)
	if c := r.card(id); c.Follows != nil || c.Name != home || c.Disk != big {
		t.Fatalf("%+v", c)
	}
}

func TestAStorageThatTakesAPlaceIsCutAgainAndAgain(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id, want := r.toBig()
	for i := range 20 {
		stop := r.follows()
		time.Sleep(time.Duration(20+15*i) * time.Millisecond)
		if i == 14 {
			r.later(8 * day)
		}
		stop()
		r.again(true)
	}
	r.follows()
	r.comes("both buckets", func() bool { return r.at(files) == id && r.at(second) == id })
	r.holds(want)
	r.comes("the end of the old one", func() bool { r.later(time.Hour); _, ok := r.desk.Storage(home); return !ok })
	r.comes("the end of the order", func() bool { return r.card(id).Follows == nil })
	r.holds(want)
}

func TestABucketTheOwnerTookBackStays(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id, want := r.toBig()
	r.follows()
	r.comes("both buckets", func() bool { return r.at(files) == id && r.at(second) == id })
	_, err := r.mover.Back(t.Context(), files, true)
	r.must(err)
	r.comes("the way back", func() bool { return r.at(files) == home })
	for range 10 {
		r.later(day)
		time.Sleep(50 * time.Millisecond)
	}
	if f := r.card(id).Follows; r.at(files) != home || f == nil || f.Done != 1 || f.All != 2 || f.Until != 0 {
		t.Fatalf("%s %+v", r.at(files), f)
	}
	r.holds(want)
}

func TestFilesTheOwnerKeepsHoldTheirStorage(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id, want := r.toBig()
	stop := r.follows()
	r.comes("both buckets", func() bool { return r.at(files) == id && r.at(second) == id })
	r.comes("the end of the moves", func() bool { return r.card(id).Follows.Done == 2 })
	stop()
	r.later(8 * day)
	m := r.until(objects.MoveOver)
	_, err := r.mover.Clean(t.Context(), files, m.ID, false)
	r.must(err)
	r.follows()
	r.comes("the end of the other bucket", func() bool {
		m, err := r.mover.Get(t.Context(), second)
		return err == nil && m.Step == objects.MoveEnded
	})
	time.Sleep(100 * time.Millisecond)
	if got := shown(r.stores[home].Files(files)); !maps.Equal(got, want) || r.card(id).Follows == nil {
		t.Fatal("what the owner keeps is gone", len(got))
	}
}
