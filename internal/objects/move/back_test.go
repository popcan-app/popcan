package move

import (
	"bytes"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
	"github.com/popcan-app/popcan/internal/objects/own"
)

// changed moves the bucket and changes some of its files on the new side.
func (r *rig) changed() (want map[string]string, before map[string]string) {
	r.t.Helper()
	want = r.fill(30)
	r.start(cloud)
	r.until(objects.MoveOpen)
	before = r.here()
	r.put("after/new", "new")
	r.put("d1/file 1+ü", "changed")
	r.drop("d2/file 2+ü")
	r.put("never", "and gone")
	r.drop("never")
	want["after/new"], want["d1/file 1+ü"] = "new", "changed"
	delete(want, "d2/file 2+ü")
	return want, before
}

func (r *rig) lost() []string {
	r.t.Helper()
	var b bytes.Buffer
	r.must(r.mover.Lost(r.t.Context(), files, &b))
	return strings.Split(strings.TrimSpace(b.String()), "\n")
}

func TestGoingBackSaysWhatItMeans(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	want, _ := r.changed()
	for range 2 {
		b, err := r.mover.LookBack(t.Context(), files)
		r.must(err)
		if b.New != 1 || b.Changed != 1 || b.Deleted != 1 || b.Bytes != 10 || !b.Room || b.Dead || b.Free != r.free-own.Floor {
			t.Fatalf("%+v", b)
		}
		if got := r.lost(); !slices.Equal(got, []string{"new after/new", "changed d1/file 1+ü", "deleted d2/file 2+ü"}) {
			t.Fatal(got)
		}
		r.again(true)
		r.until(objects.MoveOpen)
		r.wait("the list", func(objects.BucketMove) bool { _, err := r.mover.LookBack(t.Context(), files); return err == nil })
	}
	r.set(func() { r.free = own.Floor + 5 })
	b, err := r.mover.LookBack(t.Context(), files)
	r.must(err)
	if b.Room {
		t.Fatalf("%+v", b)
	}
	_, err = r.mover.Back(t.Context(), files, false)
	r.is(err, objects.ErrFull)
	r.set(func() { r.free = 400 << 30 })
	_, err = r.mover.Back(t.Context(), files, false)
	r.must(err)
	r.until(objects.MoveOver)
	r.holds(want)
}

// TestTheWayBackIsLeft stays on the new side, and goes back later with what changed since.
func TestTheWayBackIsLeft(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	want, _ := r.changed()
	r.times.quiet, r.times.settle = 0, time.Hour
	r.again(false)
	was := r.get()
	_, err := r.mover.Back(t.Context(), files, false)
	r.must(err)
	m := r.until(objects.MoveWait)
	if !m.Back || m.From.Storage != cloud || m.Uses != "from" || m.OldFiles {
		t.Fatalf("%+v", m)
	}
	m, err = r.mover.Stop(t.Context(), files)
	r.must(err)
	if m.Step != objects.MoveOpen || m.Back || m.To.Storage != cloud || !m.OldFiles || m.Until != was.Until || m.Files != was.Files || m.Bytes != was.Bytes {
		t.Fatalf("%+v, was %+v", m, was)
	}
	r.put("later", "later")
	r.drop("after/new")
	want["later"] = "later"
	delete(want, "after/new")
	r.times.settle = 100 * time.Millisecond
	r.again(false)
	_, err = r.mover.Back(t.Context(), files, false)
	r.must(err)
	r.until(objects.MoveOver)
	r.holds(want)
}

func TestTheNewSideIsDead(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	want, before := r.changed()
	_, err := r.mover.LookBack(t.Context(), files)
	r.must(err)
	s := r.stores[cloud]
	s.Fault(func(f *objectstest.Faults) { f.Silent = true })
	r.wait("dead", func(m objects.BucketMove) bool { return m.To.Dead })
	_, err = r.mover.Back(t.Context(), files, false)
	r.is(err, objects.ErrState)
	b, err := r.mover.LookBack(t.Context(), files)
	r.must(err)
	if !b.Dead || b.New != 2 || b.Changed != 2 {
		t.Fatalf("%+v %v", b, r.lost())
	}
	_, err = r.mover.Back(t.Context(), files, true)
	r.must(err)
	m := r.until(objects.MoveOver)
	page, err := r.desk.Page(t.Context())
	r.must(err)
	if !m.Lossy || len(page.Old) != 1 || !page.Old[0].Lossy {
		t.Fatalf("nothing says what lies only there: %+v %+v", m, page.Old)
	}
	r.holds(before)
	r.put("goes on", "here")
	s.Fault(func(f *objectstest.Faults) { f.Silent = false })
	at := r.moved(m)
	r.wait("the mark at the side that was dead", func(objects.BucketMove) bool { return s.Files(at)[objects.Mark+m.ID] != "" })
	if got := shown(s.Files(at)); len(got) != len(want) || got["after/new"] != "new" {
		t.Fatal("what is only there was touched", got)
	}
	r.wait("no mark here", func(objects.BucketMove) bool { return r.stores[home].Files(files)[objects.Mark+m.ID] == "" })
}

func TestSevenDaysLater(t *testing.T) {
	t.Parallel()
	for _, remove := range []bool{true, false} {
		t.Run(strconv.FormatBool(remove), func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			want, _ := r.changed()
			m := r.get()
			r.later(6 * 24 * time.Hour)
			time.Sleep(50 * time.Millisecond)
			if m := r.get(); m.Step != objects.MoveOpen {
				t.Fatalf("%+v", m)
			}
			// A clock a year ahead ends the way back and deletes nothing.
			r.later(365 * 24 * time.Hour)
			m = r.until(objects.MoveOver)
			if !m.OldFiles || m.OldRemoves || len(r.stores[home].Files(files)) != 31 {
				t.Fatalf("%+v", m)
			}
			r.wait("no list", func(objects.BucketMove) bool { r.put("x", "y"); return true })
			want["x"] = "y"
			_, err := r.mover.Back(t.Context(), files, false)
			r.is(err, objects.ErrState)
			_, err = r.mover.LookBack(t.Context(), files)
			r.is(err, objects.ErrState)
			_, err = r.mover.Clean(t.Context(), files, "mov_other", remove)
			r.is(err, objects.ErrNotFound)
			_, err = r.mover.Clean(t.Context(), files, m.ID, remove)
			r.must(err)
			if remove {
				r.until(objects.MoveEnded)
				if _, err := r.stores[home].List(t.Context(), files, "", "", "", 1); !errors.Is(err, objects.ErrNotFound) {
					t.Fatal("the old files are there", err)
				}
			} else if m := r.get(); m.Step != objects.MoveOver || !m.OldFiles || len(r.stores[home].Files(files)) != 31 {
				t.Fatalf("%+v", m)
			}
			r.holds(want)
			r.noLists()
			// The bucket may move again.
			r.start(home)
			r.until(objects.MoveOpen)
			r.holds(want)
		})
	}
}

// TestOldFilesStayWhileTheOthersCannotBeRead: they may be the only ones left.
func TestOldFilesStayWhileTheOthersCannotBeRead(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.changed()
	m := r.get()
	r.stores[cloud].Fault(func(f *objectstest.Faults) { f.Silent = true })
	_, err := r.mover.Clean(t.Context(), files, m.ID, true)
	r.is(err, objects.ErrAway)
	if m := r.get(); m.Step != objects.MoveOpen || len(r.stores[home].Files(files)) != 31 {
		t.Fatalf("%+v", m)
	}
	m, err = r.mover.Clean(t.Context(), files, m.ID, false)
	r.must(err)
	if m.Step != objects.MoveOver || !m.OldFiles {
		t.Fatalf("%+v", m)
	}
}

func TestPlans(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		no   string
		does func(r *rig)
		to   string
		more func(p *objects.BucketMovePlan) bool
	}{
		"fine": {"", func(r *rig) { r.fill(9) }, cloud, func(p *objects.BucketMovePlan) bool {
			return p.Files == 9 && p.EndsBackup && p.Reads == p.Bytes && p.Seconds > 0 && p.Needs > p.Bytes && p.Free == 0 && p.Requests >= 11
		}},
		"empty":  {"", func(*rig) {}, cloud, func(p *objects.BucketMovePlan) bool { return p.Files == 0 }},
		"locked": {"locked", func(r *rig) { r.stores[home].SetKeeps(objects.Keeps{Locked: true}) }, cloud, nil},
		"older": {"", func(r *rig) { r.stores[home].SetKeeps(objects.Keeps{Versions: true, Older: 7}) }, cloud, func(p *objects.BucketMovePlan) bool {
			return p.Older == 7
		}},
		"conditions": {"conditions", func(r *rig) {
			_, err := r.gate.Inside().Put(r.t.Context(), files, "a", strings.NewReader("a"), 1, objects.Object{}, objects.Condition{IfNone: true})
			r.must(err)
			r.stores[cloud].Fault(func(f *objectstest.Faults) { f.NoConditions = true })
		}, cloud, nil},
		"the test": {"test", func(r *rig) { r.stores[cloud].Fault(func(f *objectstest.Faults) { f.NoConditions = true }) }, cloud, nil},
		"another disk keeps more free": {"room", func(r *rig) {
			r.fill(9)
			_, err := r.st.DB.ExecContext(r.t.Context(), "UPDATE storage_places SET kind = 'own', disk = ? WHERE id = ?", big, cloud)
			r.must(err)
			r.set(func() { r.free = 8 << 30 })
			r.again(false)
		}, cloud, func(p *objects.BucketMovePlan) bool { return p.Needs > 10<<30 }},
		"not empty": {"not-empty", func(r *rig) {
			can := allYes
			r.place("sto_only", objects.Outside, can, "mine")
			s := objectstest.NewStore("mine")
			r.set(func() { r.clients["sto_only"], r.stores["sto_only"] = s, s })
			_, err := s.Put(r.t.Context(), "mine", "photo", strings.NewReader("a"), 1, objects.Object{}, objects.Condition{})
			r.must(err)
			r.again(false)
		}, "sto_only", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			x.does(r)
			m := r.planned(x.to)
			if m.Plan.No != x.no || x.more != nil && !x.more(m.Plan) {
				t.Fatalf("%+v\n%s", m.Plan, r.log)
			}
			if x.no != "" {
				_, err := r.mover.Start(t.Context(), files, m.ID)
				r.is(err, objects.ErrState)
			}
			_, err := r.mover.Stop(t.Context(), files)
			r.must(err)
			time.Sleep(50 * time.Millisecond)
			if x.to == "sto_only" && r.stores["sto_only"].Files("mine")["photo"] != "a" {
				t.Fatal("a file of somebody else was deleted")
			}
			if _, err := r.mover.Start(t.Context(), files, m.ID); !errors.Is(err, objects.ErrState) {
				t.Fatal(err)
			}
		})
	}
}

// TestNamesADiskCannotHold are found before a move to a server, and stop one that runs until they are gone.
func TestNamesADiskCannotHold(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	want := r.fill(3)
	r.start(cloud)
	r.until(objects.MoveOpen)
	_, err := r.mover.Clean(t.Context(), files, r.get().ID, true)
	r.must(err)
	r.until(objects.MoveEnded)
	long := strings.Repeat("l", 256)
	for _, name := range []string{"a", "a/b", "a/c/d", "a-", long + "/x", "folder/"} {
		if name == "folder/" {
			_, err := r.gate.Inside().Put(t.Context(), files, name, strings.NewReader(""), 0, objects.Object{}, objects.Condition{})
			r.must(err)
			want[name] = ""
			continue
		}
		r.put(name, name)
		want[name] = name
	}
	m := r.planned(home)
	bad := []string{}
	for _, b := range m.Plan.Bad {
		bad = append(bad, b.Why+" "+b.Name[:min(len(b.Name), 3)])
	}
	slices.Sort(bad)
	if m.Plan.No != "names" || m.Plan.BadCount != 2 || !slices.Equal(bad, []string{"folder a", "long lll"}) {
		t.Fatalf("%+v %v", m.Plan, bad)
	}
	r.drop("a")
	r.drop(long + "/x")
	delete(want, "a")
	delete(want, long+"/x")
	r.start(home)
	r.until(objects.MoveOpen)
	r.holds(want)
}

func TestTheRoomEnds(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.fill(3)
	r.start(cloud)
	r.until(objects.MoveOpen)
	_, err := r.mover.Clean(t.Context(), files, r.get().ID, true)
	r.must(err)
	r.until(objects.MoveEnded)
	r.set(func() { r.free = own.Floor + 1 })
	if m := r.planned(home); m.Plan.No != "room" || m.Plan.Free != own.Floor+1 {
		t.Fatalf("%+v", m.Plan)
	}
	r.set(func() { r.free = 400 << 30 })
	r.times.settle = time.Hour
	r.again(false)
	r.start(home)
	r.until(objects.MoveWait)
	_, err = r.mover.Pause(t.Context(), files, true)
	r.must(err)
	r.set(func() { r.free = own.Floor - 1 })
	_, err = r.mover.Pause(t.Context(), files, false)
	r.must(err)
	m := r.wait("room", func(m objects.BucketMove) bool { return m.Code != "" })
	if m.Code != "room" || m.Side != "to" || m.Since == 0 {
		t.Fatalf("%+v", m)
	}
	r.set(func() { r.free = 400 << 30 })
	r.wait("it goes on", func(m objects.BucketMove) bool { return m.Code == "" })
}

// TestWhatAFileBringsAlong are its type, its headers, its own words and its tags, in one piece and in parts.
func TestWhatAFileBringsAlong(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := objects.Object{Type: "image/png", Headers: map[string]string{"Cache-Control": "no-store"}, Meta: map[string]string{"by": "me"}, Tags: map[string]string{"kind": "photo"}}
	for name, size := range map[string]int{"small": 10, "large": 5000} {
		_, err := r.gate.Inside().Put(t.Context(), files, name, strings.NewReader(strings.Repeat("p", size)), int64(size), o, objects.Condition{})
		r.must(err)
	}
	r.start(cloud)
	r.until(objects.MoveOpen)
	for _, name := range []string{"small", "large"} {
		at := r.side().Bucket
		got, err := r.stores[cloud].Head(t.Context(), at, name)
		r.must(err)
		tags, err := r.stores[cloud].Tags(t.Context(), at, name)
		r.must(err)
		if got.Type != o.Type || got.Headers["Cache-Control"] != "no-store" || got.Meta["by"] != "me" || tags["kind"] != "photo" {
			t.Errorf("%s: %+v %v", name, got, tags)
		}
		if strings.Contains(got.ETag, "-") != (name == "large") {
			t.Error(name, got.ETag)
		}
	}
}
