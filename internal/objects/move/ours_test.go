package move

import (
	"bytes"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
)

func (r *rig) onlyHolds(s *objectstest.Store, want map[string]string) {
	r.t.Helper()
	if got := s.Files("mine"); !maps.Equal(got, want) {
		r.t.Fatalf("%d files are there: %v\n%s", len(got), got, r.log)
	}
}

// copied starts a move to the storage with one bucket and waits until everything is there. It cannot switch.
func (r *rig) copied(s *objectstest.Store) objects.BucketMove {
	r.t.Helper()
	r.times.settle = time.Hour
	r.only(s, "mine")
	m := r.start(oneBucket)
	r.until(objects.MoveWait)
	return m
}

func (r *rig) stops() {
	r.t.Helper()
	_, err := r.mover.Stop(r.t.Context(), files)
	r.must(err)
}

// passes lets the time go by in which a write may still arrive.
func (r *rig) passes() {
	r.t.Helper()
	r.later(2 * time.Hour)
	r.again(false)
}

func (r *rig) empties(s *objectstest.Store) {
	r.t.Helper()
	r.wait("an empty bucket", func(objects.BucketMove) bool { return len(s.Files("mine")) == 0 })
}

var theirs = map[string]string{"holiday.jpg": "theirs"}

func TestAFilePutInAfterTheStopStays(t *testing.T) {
	t.Parallel()
	for name, again := range map[string]func(r *rig){"restart": func(r *rig) { r.again(false) }, "killed": func(r *rig) { r.again(true) }} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			r.fill(20)
			s := objectstest.NewStore("mine")
			m := r.copied(s)
			r.stops()
			r.empties(s)
			r.foreign(s, "mine", "holiday.jpg")
			again(r)
			r.passes()
			r.cleaned(m.ID)
			r.onlyHolds(s, theirs)
			r.noLists()
			if m := r.get(); m.Code != "" {
				t.Fatalf("%+v", m)
			}
		})
	}
}

func TestAFilePutInDuringTheCopyStays(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.fill(20)
	r.put("ours", "of the app")
	s := objectstest.NewStore("mine")
	m := r.copied(s)
	r.foreign(s, "mine", "holiday.jpg")
	r.foreign(s, "mine", "ours")
	_, err := s.Upload(t.Context(), "mine", "film", objects.Object{})
	r.must(err)
	r.again(false)
	r.stops()
	r.passes()
	r.cleaned(m.ID)
	r.onlyHolds(s, map[string]string{"holiday.jpg": "theirs", "ours": "theirs"})
	if left, err := s.Uploads(t.Context(), "mine"); err != nil || len(left) != 1 {
		t.Fatal(left, err)
	}
}

// TestACompareDeletesNoFileOfOthers: the comparison of both sides sees a file the app never had.
func TestACompareDeletesNoFileOfOthers(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	want := r.fill(20)
	s := objectstest.NewStore("mine")
	r.only(s, "mine")
	c := &cut{n: 1 << 30, name: "compare", at: make(chan string, 1)}
	m := r.planned(oneBucket)
	r.set(func() { r.step = c.step })
	r.again(false)
	_, err := r.mover.Start(t.Context(), files, m.ID)
	r.must(err)
	<-c.at
	r.foreign(s, "mine", "holiday.jpg")
	r.set(func() { r.step = nil })
	r.again(true)
	r.until(objects.MoveOpen)
	want["holiday.jpg"] = "theirs"
	r.holds(want)
}

func TestABucketWithFilesOfOthersStays(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.times.settle = time.Hour
	r.again(false)
	r.fill(20)
	m := r.start(cloud)
	r.until(objects.MoveWait)
	row, err := r.st.Q.StorageMoveGet(t.Context(), m.ID)
	r.must(err)
	r.foreign(r.stores[cloud], row.ToBucket, "holiday.jpg")
	r.stops()
	r.passes()
	r.cleaned(m.ID)
	if got := r.stores[cloud].Files(row.ToBucket); !maps.Equal(got, theirs) {
		t.Fatal(got)
	}
}

// TestAnUnansweredWriteIsOurs also when the server was killed before the storage could answer.
func TestAnUnansweredWriteIsOurs(t *testing.T) {
	t.Parallel()
	for _, killed := range []bool{false, true} {
		t.Run(map[bool]string{false: "stopped", true: "killed after the stop"}[killed], func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			r.times.settle = time.Hour
			s := objectstest.NewStore("mine")
			r.only(s, "mine")
			r.put("a", "text")
			r.put("large", strings.Repeat("x", 1500))
			m := r.planned(oneBucket)
			s.Fault(func(f *objectstest.Faults) { f.Late = true })
			_, err := r.mover.Start(t.Context(), files, m.ID)
			r.must(err)
			r.wait("it stands", func(m objects.BucketMove) bool { return m.Code == "away" })
			s.Fault(func(f *objectstest.Faults) { f.Late = false })
			r.stops()
			r.foreign(s, "mine", "holiday.jpg")
			if killed {
				r.again(true)
			}
			s.Settle()
			if s.Files("mine")["a"] != "text" {
				t.Fatal("nothing came late")
			}
			r.passes()
			r.cleaned(m.ID)
			r.onlyHolds(s, theirs)
			if left, err := s.Uploads(t.Context(), "mine"); err != nil || len(left) != 0 {
				t.Fatal(left, err)
			}
		})
	}
}

func TestAListLostAfterTheStop(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"gone", "torn", "empty"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			r.fill(20)
			s := objectstest.NewStore("mine")
			m := r.copied(s)
			was := s.Files("mine")
			c := &cut{n: 1 << 30, name: "after", at: make(chan string, 1)}
			r.set(func() { r.step = c.step })
			r.again(false)
			r.stops()
			<-c.at
			r.turn.Lock()
			r.end()
			at := filepath.Join(r.dir, m.ID+".db")
			r.must(removeTable(at))
			switch how {
			case "torn":
				r.must(os.WriteFile(at, bytes.Repeat([]byte("no database "), 1000), 0o600))
			case "empty":
				r.must(os.WriteFile(at, nil, 0o600))
			}
			r.set(func() { r.step = nil })
			r.later(2 * time.Hour)
			r.begin()
			r.turn.Unlock()
			r.cleaned(m.ID)
			r.onlyHolds(s, was)
			if m := r.get(); m.Step != objects.MoveEnded || m.Code != "not-trusted" || m.Side != sideTo || m.Since == 0 {
				t.Fatalf("%+v", m)
			}
			if d, err := r.desk.Detail(t.Context(), files); err != nil || d.Move == nil || d.Move.Code != "not-trusted" || !d.Move.To.Given || d.Move.From.Given {
				t.Fatalf("%+v %v", d.Move, err)
			}
			r.noLists()
		})
	}
}

// TestAListLostDuringTheCopy: a file only the new side has may be one the app deleted, so nothing is deleted or switched.
func TestAListLostDuringTheCopy(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	want := r.fill(20)
	s := objectstest.NewStore("mine")
	settle := r.times.settle
	m := r.copied(s)
	r.turn.Lock()
	r.end()
	r.must(removeTable(filepath.Join(r.dir, m.ID+".db")))
	r.foreign(s, "mine", "holiday.jpg")
	r.times.settle = settle
	r.begin()
	r.turn.Unlock()
	r.wait("it stands", func(m objects.BucketMove) bool { return m.Code == "not-trusted" })
	time.Sleep(3 * r.times.settle)
	if r.side().Storage != home || s.Files("mine")["holiday.jpg"] != "theirs" {
		t.Fatal(r.side(), s.Files("mine"))
	}
	r.stops()
	r.cleaned(m.ID)
	r.onlyHolds(s, theirs)
	if m := r.get(); m.Code != "not-trusted" {
		t.Fatalf("%+v", m)
	}
	r.holds(want)
}

func TestAListThatIsAwayForAMomentIsNotLost(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.fill(20)
	s := objectstest.NewStore("mine")
	m := r.copied(s)
	c := &cut{n: 1 << 30, name: "after", at: make(chan string, 1)}
	r.set(func() { r.step = c.step })
	r.again(false)
	r.stops()
	<-c.at
	r.turn.Lock()
	r.end()
	at := filepath.Join(r.dir, m.ID+".db")
	r.must(os.Rename(at, at+".kept"))
	r.must(os.Mkdir(at, 0o700))
	r.set(func() { r.step = nil })
	r.later(2 * time.Hour)
	r.begin()
	r.turn.Unlock()
	time.Sleep(300 * time.Millisecond)
	row, err := r.st.Q.StorageMoveGet(t.Context(), m.ID)
	r.must(err)
	if len(s.Files("mine")) != 20 || row.Old != "removing" {
		t.Fatalf("%d files, %+v", len(s.Files("mine")), row)
	}
	r.must(os.Remove(at))
	r.must(os.Rename(at+".kept", at))
	r.cleaned(m.ID)
	r.onlyHolds(s, nil)
	r.noLists()
}

func TestAWholeCompareEndsTheTimeOfAnUnansweredWrite(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	l := openTable(t.Context(), filepath.Join(t.TempDir(), "list.db"), true, 10*time.Minute, func() time.Time { return now }, slog.New(slog.DiscardHandler))
	defer func() { _ = l.close(true) }()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	loose := func() bool {
		t.Helper()
		all, err := l.brought(t.Context(), "name = 'a'")
		must(err)
		if len(all) != 1 {
			t.Fatal(all)
		}
		return all[0].loose
	}
	must(l.begins("a"))
	must(l.unanswered("a"))
	must(l.done(false, row{name: "a", size: 1, srcTag: "x", dstTag: "y"}))
	must(l.trust(t.Context(), now, 0))
	if !loose() {
		t.Error("a write that may still arrive was forgotten")
	}
	now = now.Add(11 * time.Minute)
	must(l.trust(t.Context(), now, 0))
	if loose() {
		t.Error("a write that can no longer arrive still counts")
	}
}
