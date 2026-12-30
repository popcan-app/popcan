package move

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

// cut ends the work of the mover at the nth step it reaches and says where.
type cut struct {
	mu sync.Mutex
	n  int
	at chan string
}

func (c *cut) step(name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n--; c.n == 0 {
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
	for _, back := range []bool{false, true} {
		for _, torn := range []bool{false, true} {
			const most = 24
			var mu sync.Mutex
			seen := map[string]bool{}
			t.Run(fmt.Sprintf("back %v torn %v", back, torn), func(t *testing.T) {
				for n := 1; n <= most; n++ {
					t.Run(fmt.Sprint(n), func(t *testing.T) {
						t.Parallel()
						r := newRig(t)
						a := r.app()
						defer a.end()
						time.Sleep(100 * time.Millisecond)
						over := func(m objects.BucketMove) bool { return m.Step == objects.MoveOpen }
						if back {
							r.start(cloud)
							r.until(objects.MoveOpen)
							time.Sleep(50 * time.Millisecond)
							over = func(m objects.BucketMove) bool { return m.Step == objects.MoveOver }
						}
						var c *cut
						if back {
							c = r.cutAt(n + 1)
							_, err := r.mover.Back(t.Context(), files, false)
							if err != nil {
								// The stop came before the way back began.
								r.is(err, objects.ErrState)
							}
						} else {
							m := r.planned(cloud)
							c = r.cutAt(n)
							_, err := r.mover.Start(t.Context(), files, m.ID)
							r.must(err)
						}
						name := r.reach(c, torn, over)
						mu.Lock()
						seen[name] = true
						mu.Unlock()
						r.wait("the end", over)
						time.Sleep(50 * time.Millisecond)
						a.check()
					})
				}
			})
			for _, name := range []string{"copy", "listed", "lists", "compared", "wait", "held", "last", "marked", "switched"} {
				if !seen[name] {
					t.Errorf("back %v torn %v: no stop at %q, only at %v", back, torn, name, seen)
				}
			}
		}
	}
}

// TestALookIsCut leaves nothing behind, whatever step it reached.
func TestALookIsCut(t *testing.T) {
	t.Parallel()
	for n := 1; n <= 7; n++ {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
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
			time.Sleep(50 * time.Millisecond)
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
