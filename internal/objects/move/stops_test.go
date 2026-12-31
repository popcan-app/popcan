package move

import (
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

// cut ends the work of the mover at the nth step it reaches and says where.
type cut struct {
	mu sync.Mutex
	n  int
	// name cuts at the first step of this name instead.
	name string
	at   chan string
}

func (c *cut) step(name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch c.name {
	case "":
		c.n--
	case name:
		c.n, c.name = 0, ""
	}
	if c.n == 0 {
		c.at <- name
	}
	if c.n <= 0 {
		return errors.New("cut")
	}
	return nil
}

// reach waits for the stop or for the end of what runs, and starts the server again.
func (r *rig) reach(c *cut, torn bool, over func(m objects.BucketMove) bool) string {
	r.t.Helper()
	end := time.Now().Add(60 * time.Second)
	for {
		select {
		case name := <-c.at:
			r.set(func() { r.step = nil })
			r.again(torn)
			return name
		default:
		}
		if over(r.get()) {
			time.Sleep(100 * time.Millisecond)
			c.mu.Lock()
			c.n, c.name = 1<<30, ""
			c.mu.Unlock()
			select {
			case name := <-c.at:
				r.set(func() { r.step = nil })
				r.again(torn)
				return name
			default:
			}
			return ""
		}
		if time.Now().After(end) {
			r.t.Fatalf("neither a stop nor an end: %+v\n%s", r.get(), r.log)
		}
		time.Sleep(3 * time.Millisecond)
	}
}

func (r *rig) cutAt(n int) *cut {
	c := &cut{n: n, at: make(chan string, 1)}
	r.set(func() { r.step = c.step })
	r.again(false)
	return c
}

// TestAStopAtEveryStep cuts the server at each step of the way there and back, by its own end and as if it was killed.
func TestAStopAtEveryStep(t *testing.T) {
	t.Parallel()
	steps := []string{"copy", "listed", "compare", "lists", "compared", "wait", "held", "last", "marked", "switched", "open"}
	for _, back := range []bool{false, true} {
		for _, torn := range []bool{false, true} {
			for _, step := range steps {
				if back && step == "open" {
					continue
				}
				t.Run(fmt.Sprintf("%s back %v torn %v", step, back, torn), func(t *testing.T) {
					t.Parallel()
					r := newRig(t)
					a := r.app()
					defer a.end()
					time.Sleep(100 * time.Millisecond)
					end := objects.MoveOpen
					if back {
						r.start(cloud)
						r.until(objects.MoveOpen)
						time.Sleep(50 * time.Millisecond)
						end = objects.MoveOver
					}
					over := func(m objects.BucketMove) bool { return m.Step == end }
					m := objects.BucketMove{}
					if !back {
						m = r.planned(cloud)
					}
					c := &cut{n: 1 << 30, name: step, at: make(chan string, 1)}
					r.set(func() { r.step = c.step })
					r.again(false)
					var err error
					if back {
						_, err = r.mover.Back(t.Context(), files, false)
					} else {
						_, err = r.mover.Start(t.Context(), files, m.ID)
					}
					r.must(err)
					if at := r.reach(c, torn, over); at != step && step != "open" {
						t.Errorf("it was not stopped at %q but at %q", step, at)
					}
					r.wait("the end", over)
					time.Sleep(50 * time.Millisecond)
					a.check()
				})
			}
		}
	}
}

// TestALookIsCut leaves nothing behind, whatever step it reached.
func TestALookIsCut(t *testing.T) {
	t.Parallel()
	for n := 1; n <= 7; n++ {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			want := r.fill(30)
			c := r.cutAt(n)
			_, err := r.mover.Look(t.Context(), files, cloud)
			r.must(err)
			name := r.reach(c, true, func(m objects.BucketMove) bool { return m.Step == objects.MovePlanned })
			t.Log("cut at", name)
			m := r.until(objects.MovePlanned)
			if m.Plan.No != "" || m.Plan.Files != 30 {
				t.Fatalf("%+v\n%s", m.Plan, r.log)
			}
			_, err = r.mover.Stop(t.Context(), files)
			r.must(err)
			r.wait("nothing at the other side", func(objects.BucketMove) bool {
				left, err := r.stores[cloud].Buckets(t.Context())
				return err == nil && len(left) == 0
			})
			r.cleaned(m.ID)
			r.holds(want)
			r.noLists()
		})
	}
}

// TestAMoveIsStopped ends a move before its switch: the app is where it was and the copy is deleted.
func TestAMoveIsStopped(t *testing.T) {
	t.Parallel()
	for _, at := range []objects.MoveStep{objects.MovePlanned, objects.MoveCopy, objects.MoveCompare, objects.MoveWait} {
		t.Run(string(at), func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			r.times.settle = time.Hour
			r.again(false)
			a := r.app()
			defer a.end()
			time.Sleep(200 * time.Millisecond)
			if at == objects.MovePlanned {
				r.planned(cloud)
			} else {
				r.start(cloud)
				r.wait("the step", func(m objects.BucketMove) bool { return m.Step == at || m.Step == objects.MoveWait })
			}
			m, err := r.mover.Stop(t.Context(), files)
			r.must(err)
			if m.Step != objects.MoveEnded {
				t.Fatalf("%+v", m)
			}
			r.wait("nothing at the other side", func(objects.BucketMove) bool {
				left, err := r.stores[cloud].Buckets(t.Context())
				return err == nil && len(left) == 0
			})
			r.cleaned(m.ID)
			a.check()
			r.noLists()
			if r.side().Storage != home || r.stores[home].Files(files)[objects.Mark+m.ID] != "" {
				t.Fatal("it is not as it was")
			}
			_, err = r.mover.Stop(t.Context(), files)
			r.is(err, objects.ErrState)
		})
	}
}

func TestTheAppGoesInTheMiddleOfAMove(t *testing.T) {
	t.Parallel()
	for _, at := range []objects.MoveStep{objects.MovePlanned, objects.MoveCopy, objects.MoveWait, objects.MoveOpen} {
		for _, outside := range []bool{false, true} {
			t.Run(fmt.Sprint(at, " ", outside), func(t *testing.T) {
				t.Parallel()
				r := newRig(t)
				if at != objects.MoveOpen {
					r.times.settle = time.Hour
				}
				r.again(false)
				want := r.fill(30)
				if at == objects.MovePlanned {
					r.planned(cloud)
				} else {
					r.start(cloud)
					r.wait("the step", func(m objects.BucketMove) bool {
						return m.Step == at || at == objects.MoveCopy && m.Step == objects.MoveWait
					})
				}
				r.must(r.desk.ForApps().End(t.Context(), "notes", outside))
				if at == objects.MoveOpen {
					m := r.get()
					if got := r.stores[home].Files(files); m.Step != objects.MoveOver || len(got) < len(want) {
						t.Fatalf("the old files are the owner's to delete: %+v, %d files", m, len(got))
					}
					_, err := r.mover.Clean(t.Context(), files, m.ID, true)
					r.must(err)
				}
				gone := []string{home}
				if at != objects.MoveOpen || outside {
					gone = append(gone, cloud)
				} else if r.side().Storage != cloud {
					t.Fatal("the files at the provider stay")
				}
				for _, id := range gone {
					deadline := time.Now().Add(20 * time.Second)
					for {
						left, err := r.stores[id].Buckets(t.Context())
						r.must(err)
						if len(left) == 0 {
							break
						}
						if time.Now().After(deadline) {
							t.Fatalf("files stay at %s: %v\n%s", id, left, r.log)
						}
						time.Sleep(10 * time.Millisecond)
					}
				}
			})
		}
	}
}
