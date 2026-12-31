package move

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
)

// TestSidesThatFail lets each side fall silent, answer late, show old lists or give other fingerprints for some time.
func TestSidesThatFail(t *testing.T) {
	t.Parallel()
	for name, fault := range map[string]func(f *objectstest.Faults, on bool){
		"silent":            func(f *objectstest.Faults, on bool) { f.Silent = on },
		"late":              func(f *objectstest.Faults, on bool) { f.Late = on },
		"old lists":         func(f *objectstest.Faults, on bool) { f.OldList = on },
		"full":              func(f *objectstest.Faults, on bool) { f.Full = on },
		"late and old":      func(f *objectstest.Faults, on bool) { f.Late, f.OldList = on, on },
		"odd fingerprints":  func(f *objectstest.Faults, _ bool) { f.Foreign = true },
		"silent then stops": func(f *objectstest.Faults, on bool) { f.Silent = on },
	} {
		for _, side := range []string{home, cloud} {
			t.Run(name+" "+side, func(t *testing.T) {
				t.Parallel()
				r := newRig(t)
				r.times.settle = 600 * time.Millisecond
				r.again(false)
				r.kind(home, objects.Outside)
				a := r.app()
				defer a.end()
				if side == home && strings.HasPrefix(name, "late") {
					a.mu.Lock()
					a.late = map[string][]string{}
					a.mu.Unlock()
				}
				time.Sleep(150 * time.Millisecond)
				m := r.planned(cloud)
				s := r.stores[side]
				s.Fault(func(f *objectstest.Faults) { fault(f, true) })
				over := make(chan struct{})
				go func() {
					defer close(over)
					for i := range 8 {
						time.Sleep(60 * time.Millisecond)
						// What was late arrives, sometimes long after the writes that followed it.
						if i%2 == 1 {
							s.Settle()
						}
						s.Fault(func(f *objectstest.Faults) { fault(f, i%3 == 0) })
					}
					s.Fault(func(f *objectstest.Faults) { fault(f, false) })
					time.Sleep(100 * time.Millisecond)
					s.Settle()
				}()
				r.start2(m)
				if strings.HasSuffix(name, "stops") {
					time.Sleep(100 * time.Millisecond)
					r.again(true)
				}
				r.until(objects.MoveOpen)
				<-over
				time.Sleep(50 * time.Millisecond)
				a.check()
				if r.side().Storage != cloud {
					t.Fatal(r.side())
				}
			})
		}
	}
}

// start2 begins a move while a side may not answer at that moment.
func (r *rig) start2(m objects.BucketMove) {
	r.t.Helper()
	for range 200 {
		_, err := r.mover.Start(r.t.Context(), files, m.ID)
		if err == nil {
			return
		}
		if !errors.Is(err, objects.ErrAway) && !errors.Is(err, objects.ErrUnclear) {
			r.must(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.t.Fatal("the move did not begin")
}

// TestALateCopyIsWrittenOver holds a copy back until after the app deleted and overwrote the file.
func TestALateCopyIsWrittenOver(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.times.settle = 2 * time.Second
	r.again(false)
	want := r.fill(20)
	m := r.planned(cloud)
	r.stores[cloud].Fault(func(f *objectstest.Faults) { f.Late = true })
	_, err := r.mover.Start(t.Context(), files, m.ID)
	r.must(err)
	r.wait("it stands", func(m objects.BucketMove) bool { return m.Code == "away" && m.Side == "to" })
	for name := range want {
		if strings.HasSuffix(name, "1+ü") {
			r.drop(name)
			delete(want, name)
		} else if strings.HasSuffix(name, "2+ü") {
			want[name] = strings.Repeat("n", len(want[name]))
			r.put(name, want[name])
		}
	}
	r.stores[cloud].Fault(func(f *objectstest.Faults) { f.Late = false })
	time.Sleep(120 * time.Millisecond)
	if r.get().Step == objects.MoveOpen {
		t.Fatal("it switched while a copy could still arrive")
	}
	r.stores[cloud].Settle()
	r.until(objects.MoveOpen)
	r.holds(want)
}

// slowly wraps a storage: gets and puts of a name wait where a test says.
type slowly struct {
	objects.Client
	mu   sync.Mutex
	gets map[string]func()
	puts map[string]func()
}

func (s *slowly) take(of map[string]func(), key string) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	do := of[key]
	delete(of, key)
	return do
}

func (s *slowly) Get(ctx context.Context, bucket, key string, r objects.Range) (io.ReadCloser, objects.Object, error) {
	body, o, err := s.Client.Get(ctx, bucket, key, r)
	if do := s.take(s.gets, key); do != nil && err == nil {
		raw, _ := io.ReadAll(body)
		do()
		return io.NopCloser(bytes.NewReader(raw)), o, nil
	}
	return body, o, err
}

func (s *slowly) Put(ctx context.Context, bucket, key string, body io.Reader, size int64, o objects.Object, c objects.Condition) (string, error) {
	if do := s.take(s.puts, key); do != nil {
		do()
	}
	return s.Client.Put(ctx, bucket, key, body, size, o, c)
}

func (r *rig) slow(id string) *slowly {
	s := &slowly{Client: r.stores[id], gets: map[string]func(){}, puts: map[string]func(){}}
	r.set(func() { r.clients[id] = s })
	r.again(false)
	return s
}

func TestAFileChangedWhileItsCopyIsSlow(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	want := r.fill(10)
	s := r.slow(home)
	m := r.planned(cloud)
	for name, text := range map[string]string{"d1/file 1+ü": "same", "d2/file 2+ü": "gone"} {
		s.mu.Lock()
		s.gets[name] = func() {
			if text == "gone" {
				r.drop(name)
				return
			}
			r.put(name, strings.Repeat("z", len(want[name])))
		}
		s.mu.Unlock()
	}
	_, err := r.mover.Start(t.Context(), files, m.ID)
	r.must(err)
	r.until(objects.MoveOpen)
	want["d1/file 1+ü"] = strings.Repeat("z", len(want["d1/file 1+ü"]))
	delete(want, "d2/file 2+ü")
	r.holds(want)
}

// TestAWriteLongerThanTheHold is never lost: the switch is called off and comes when it ended.
func TestAWriteLongerThanTheHold(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	want := r.fill(5)
	r.times.hold, r.times.quiet = 100*time.Millisecond, time.Hour
	s := r.slow(home)
	free := make(chan struct{})
	s.puts["slow"] = func() { <-free }
	r.start(cloud)
	told := make(chan struct{})
	go func() { defer close(told); r.put("slow", "slow and there") }()
	time.Sleep(700 * time.Millisecond)
	if m := r.get(); m.Step == objects.MoveOpen || r.side().Storage != home {
		t.Fatalf("switched while a write ran: %+v", m)
	}
	if m := r.wait("busy", func(m objects.BucketMove) bool { return m.Busy != nil }); m.Busy.Writes != 1 {
		t.Fatalf("%+v", m.Busy)
	}
	close(free)
	<-told
	r.until(objects.MoveOpen)
	want["slow"] = "slow and there"
	r.holds(want)
}

// commits stands before the desk at a switch.
type commits struct {
	objects.Desk
	do func(real func() error) error
}

func (c *commits) Switch(ctx context.Context, bucket string, from, to objects.Side, also func(tx *sql.Tx) error) error {
	return c.do(func() error { return c.Desk.Switch(ctx, bucket, from, to, also) })
}

func TestACommitThatFails(t *testing.T) {
	t.Parallel()
	for name, does := range map[string]bool{"nothing was written": false, "it was written all the same": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			var mu sync.Mutex
			fails := 2
			r.wraps = func(d objects.Desk) objects.Desk {
				return &commits{d, func(real func() error) error {
					mu.Lock()
					defer mu.Unlock()
					if fails--; fails < 0 {
						return real()
					}
					if does {
						fails = 0
						_ = real()
					}
					return errors.New("the disk says no")
				}}
			}
			r.again(false)
			a := r.app()
			defer a.end()
			time.Sleep(100 * time.Millisecond)
			r.start(cloud)
			r.until(objects.MoveOpen)
			a.check()
			if r.side().Storage != cloud {
				t.Fatal(r.side())
			}
		})
	}
}

func TestAnUploadInPartsAcrossTheSwitch(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	want := r.fill(3)
	in := r.gate.Inside()
	u, err := in.Upload(t.Context(), files, "large", objects.Object{})
	r.must(err)
	p, err := in.PutPart(t.Context(), u, 1, strings.NewReader("half"), 4)
	r.must(err)
	r.start(cloud)
	m := r.wait("the owner may switch", func(m objects.BucketMove) bool { return m.CanNow && m.Busy != nil })
	if m.Step != objects.MoveWait || m.Busy == nil || m.Busy.Uploads != 1 || m.Busy.Bytes != 4 {
		t.Fatalf("%+v %+v", m, m.Busy)
	}
	_, err = r.mover.Now(t.Context(), files)
	r.must(err)
	r.until(objects.MoveOpen)
	if _, err := in.PutPart(t.Context(), u, 2, strings.NewReader("half"), 4); err == nil {
		t.Fatal("a part went to the old side")
	}
	if _, err := in.Complete(t.Context(), u, []objects.Part{p}, objects.Condition{}); err == nil {
		t.Fatal("an upload of the old side was completed")
	}
	r.holds(want)
	r.wait("the end of the upload at the old side", func(objects.BucketMove) bool {
		left, err := r.stores[home].Uploads(t.Context(), files)
		return err == nil && len(left) == 0
	})
}

// TestTheListCannotBeWritten: the app goes on, and the whole of both sides is compared before the switch.
func TestTheListCannotBeWritten(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	want := r.fill(20)
	r.times.quiet, r.times.settle = 0, 400*time.Millisecond
	r.again(false)
	r.start(cloud)
	r.wait("the wait", func(m objects.BucketMove) bool { return m.Step == objects.MoveWait || m.Step == objects.MoveOpen })
	if r.get().Step == objects.MoveOpen {
		t.Skip("too slow to be in time")
	}
	j := r.mover.find(r.get().ID)
	list := j.watched()
	list.mu.Lock()
	broken := list.db
	list.mu.Unlock()
	r.must(broken.Close())
	r.put("unseen", "written without a list")
	r.drop("d3/file 3+ü")
	want["unseen"] = "written without a list"
	delete(want, "d3/file 3+ü")
	r.until(objects.MoveOpen)
	r.holds(want)
}

func TestTheListIsLost(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"gone", "torn"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			a := r.app()
			defer a.end()
			time.Sleep(100 * time.Millisecond)
			r.start(cloud)
			m := r.until(objects.MoveOpen)
			time.Sleep(100 * time.Millisecond)
			r.turn.Lock()
			r.end()
			at := filepath.Join(r.dir, m.ID+".db")
			r.must(os.Remove(at))
			if how == "torn" {
				r.must(os.WriteFile(at, bytes.Repeat([]byte("no database "), 1000), 0o600))
			}
			r.begin()
			r.turn.Unlock()
			_, err := r.mover.Back(t.Context(), files, false)
			r.must(err)
			r.until(objects.MoveOver)
			a.check()
		})
	}
}
