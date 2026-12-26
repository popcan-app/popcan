package handover

import (
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestPopcanMovesAndGoesBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.start()
	if got := w.moves("m_atticatticattica"); got != "done " {
		t.Fatal(got, w.says())
	}
	w.moved("m_homehomehomehome", "m_atticatticattica")
	if got := w.moves("m_homehomehomehome"); got != "done " {
		t.Fatal(got, w.says())
	}
	w.moved("m_atticatticattica", "m_homehomehomehome")
	t.Log(strings.Join(w.trace, "\n"))
}

// TestNoPointOfAMoveIsLost cuts the power of each server at each point of a move, with three kinds of disks.
func TestNoPointOfAMoveIsLost(t *testing.T) {
	t.Parallel()
	first := newWorld(t)
	first.start()
	if got := first.moves("m_atticatticattica"); got != "done " {
		t.Fatal(got)
	}
	first.moved("m_homehomehomehome", "m_atticatticattica")
	first.mu.Lock()
	points := slices.Clone(first.trace)
	first.mu.Unlock()
	if len(points) < 20 {
		t.Fatal(points)
	}
	for _, p := range points {
		box, point, _ := strings.Cut(p, " ")
		for _, how := range []loss{nothing, names, bytes} {
			t.Run(p+", "+string(how), func(t *testing.T) {
				t.Parallel()
				w := newWorld(t)
				w.dies(&cut{box: box, point: point, how: how})
				w.start()
				got := w.moves("m_atticatticattica")
				if w.mu.Lock(); w.plan != nil {
					t.Error("the power was never cut")
				}
				w.mu.Unlock()
				for range 3 {
					if got == "done " {
						break
					}
					if b, _ := w.boss(); b == nil || b.id != "m_homehomehomehome" {
						t.Fatal("a move that was undone left another main server:", got, w.says())
					}
					got = w.moves("m_atticatticattica")
				}
				if got != "done " {
					t.Fatal(got, w.says())
				}
				w.moved("m_homehomehomehome", "m_atticatticattica")
			})
		}
	}
}

func TestALostAnswerDoesNotEndAMove(t *testing.T) {
	t.Parallel()
	for _, k := range []wire.Kind{wire.MainGround, wire.MainFetch, wire.MainBegin} {
		t.Run(string(k), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.deaf = k
			w.start()
			if got := w.moves("m_atticatticattica"); got != "done " {
				t.Fatal(got, w.says())
			}
			w.moved("m_homehomehomehome", "m_atticatticattica")
		})
	}
}
