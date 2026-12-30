package stats_test

import (
	"testing"
	"time"

	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/ingest"

	"github.com/popcan-app/popcan/internal/stats"
)

// asked is a server that has sent something and whose owner asked to delete it while popcan.app cannot be reached.
func asked(t *testing.T) *rig {
	t.Helper()
	r := rigged(t)
	r.now = r.now.Add(day)
	r.Mark(stats.UsedSMS)
	r.SendSoon()
	r.turn()
	if len(r.batches()) != 1 {
		t.Fatal("nothing was sent")
	}
	r.wire.down = true
	if err := r.Erase(t.Context()); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) deletions() []string {
	r.t.Helper()
	var out []string
	for _, q := range r.wire.edge.Requests() {
		if q.Kind == contractstest.KindStatisticsDelete {
			out = append(out, q.ID)
		}
	}
	return out
}

func TestADeletionOutlivesTheIDItIsAbout(t *testing.T) {
	t.Parallel()
	for name, to := range map[string]int{"replaced": 2, "forgotten": 0} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := asked(t)
			old := r.wire.me.ID()
			var next *id.Identity
			if to > 0 {
				next = identity(t, to)
			}
			r.wire.change(next)
			r.pass(3 * time.Hour)
			r.restart()
			if st := r.status(); !st.Erasing || r.wire.signer(old) == nil {
				t.Fatalf("the deletion is lost: %+v", st)
			}
			r.wire.down = false
			r.Mark(stats.UsedCall)
			r.pass(8 * time.Hour)
			if got := r.deletions(); len(got) != 1 || got[0] != old {
				t.Fatalf("deletions %v, want one of %s", got, old)
			}
			for _, b := range r.wire.edge.Batches() {
				if b.ID == old {
					t.Fatal("something of the old ID is left")
				}
			}
			if st := r.status(); st.Erasing || st.ErasedAt == 0 || r.wire.signer(old) != nil {
				t.Fatalf("%+v, words kept: %v", st, r.wire.signer(old) != nil)
			}
			r.pass(3 * day)
			if len(r.deletions()) != 1 {
				t.Fatal("asked again")
			}
			if n := len(r.batches()); (n > 0) != (to > 0) {
				t.Fatalf("%d batches", n)
			}
			for _, b := range r.sent() {
				if b.Seq < 2 {
					t.Fatal("a deleted batch is still shown")
				}
			}
		})
	}
}

func TestDeletionsOfSeveralIDsGoOutEachWithItsOwn(t *testing.T) {
	t.Parallel()
	r := asked(t)
	r.wire.change(identity(t, 2))
	r.turn()
	if err := r.Erase(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.wire.change(identity(t, 3))
	r.turn()
	r.wire.down = false
	r.wire.edge.FailNext(ingest.KindUnavailable, 3*time.Hour, 1)
	r.Mark(stats.UsedCall)
	r.pass(2 * day)
	got := map[string]int{}
	for _, popID := range r.deletions() {
		got[popID]++
	}
	if len(got) != 2 || got[identity(t, 1).ID()] != 1 || got[identity(t, 2).ID()] != 1 || len(r.wire.former) != 0 {
		t.Fatalf("%v, %d IDs kept", got, len(r.wire.former))
	}
	if n := len(r.batches()); n == 0 {
		t.Fatal("the present ID sends nothing")
	}
}

func TestAnIDThatComesBackBringsItsDeletion(t *testing.T) {
	t.Parallel()
	r := asked(t)
	first := r.wire.me
	r.wire.change(identity(t, 2))
	r.pass(2 * time.Hour)
	r.wire.change(first)
	r.pass(2 * time.Hour)
	if !r.status().Erasing {
		t.Fatal("the deletion is lost")
	}
	r.wire.down = false
	r.Mark(stats.UsedCall)
	r.pass(2 * day)
	if got := r.deletions(); len(got) != 1 || got[0] != first.ID() {
		t.Fatalf("%v", got)
	}
	got := r.wire.edge.Batches()
	if len(got) == 0 {
		t.Fatal("nothing is sent after the deletion")
	}
	for _, b := range got {
		if b.SignedAt.Unix() <= r.status().ErasedAt {
			t.Fatalf("%+v", b)
		}
	}
}

func TestNothingIsOwedWithoutARequest(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.pass(2 * day)
	r.wire.change(identity(t, 2))
	if len(r.wire.former) != 0 {
		t.Fatal("the words of an ID stay for nothing")
	}
	r.pass(day)
	if len(r.deletions()) != 0 || r.status().Erasing {
		t.Fatal("a deletion nobody asked for")
	}
	var none *stats.Service
	if none.Owes(t.Context(), "x") {
		t.Fatal("a server without statistics owes something")
	}
}

func TestADeletionNobodyCanSignEnds(t *testing.T) {
	t.Parallel()
	r := asked(t)
	r.wire.change(identity(t, 2))
	clear(r.wire.former)
	r.wire.down = false
	r.pass(8 * time.Hour)
	if r.status().Erasing || len(r.deletions()) != 0 {
		t.Fatalf("%+v", r.status())
	}
}

func TestAResetForgetsWhatIsOwed(t *testing.T) {
	t.Parallel()
	r := asked(t)
	old := r.wire.me.ID()
	r.wire.change(identity(t, 2))
	r.turn()
	if err := r.Forget(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r.status().Erasing || r.Owes(t.Context(), old) {
		t.Fatal("something of the time before the reset is left")
	}
}
