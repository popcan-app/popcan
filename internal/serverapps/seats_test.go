package serverapps_test

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

const big = "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"

func (r *rig) seated(seat string) {
	r.t.Helper()
	did[int64](r.t)(r.st.Q.ServerAppSeatSet(r.t.Context(), db.ServerAppSeatSetParams{Seat: seat, ID: app}))
}

func TestADiskThatCannotBeTakenYetIsRefused(t *testing.T) {
	t.Parallel()
	r := started(t)
	c := r.draft(version("1"))
	in := serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Seat: big}
	if _, err := r.m.Apply(t.Context(), app, in, owner); !errors.Is(err, serverapps.ErrNotBuilt) {
		t.Fatal(err)
	}
	if _, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Seat: big}, serverapps.By{Key: "token:t"}); !errors.Is(err, serverapps.ErrYes) {
		t.Fatal(err)
	}
	if got := r.row(); got.State != string(serverapps.Draft) || got.Seat != "" {
		t.Fatalf("%+v", got)
	}
}

func TestAJobKeepsTheDiskOfItsApp(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.box.Disk(big, 1<<40, 1<<41)
	r.installed(kept("1"))
	if got := r.onMachine(); got == nil || got.Seat != "" {
		t.Fatalf("%+v", got)
	}
	r.seated(big)
	// The machine has it on its main disk: a job that names the other one is refused and not mixed up.
	j := r.ended(did[serverapps.ServerJob](t)(r.m.Restart(t.Context(), app, owner)).ID)
	if got := r.onMachine(); j.Status == serverapps.JobDone || got == nil || got.Seat != "" {
		t.Fatalf("%+v %+v", j, got)
	}
}

func TestAMoveLeavesTheDiskAndTheWayBackKnowsIt(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.attic()
	r.box.Disk(big, 1<<40, 1<<41)
	r.onDisk(kept("1"), big)
	r.box.Write(app, "one")
	if j := r.ended(moveTo(attic)(r).ID); j.Status != serverapps.JobDone || r.row().Seat != "" {
		t.Fatalf("%+v %+v", j, r.row())
	}
	w := did[[]db.WaysBack](t)(r.st.Q.WaysBackOf(t.Context(), "app:"+app))
	if len(w) != 1 || w[0].Seat != big {
		t.Fatalf("%+v", w)
	}
	if j := r.ended(goBack(r).ID); j.Status != serverapps.JobDone || r.row().Seat != big {
		t.Fatalf("%+v %+v", j, r.row())
	}
	if got := r.onMachine(); got == nil || got.Seat != big || got.State != run.Healthy {
		t.Fatalf("%+v", got)
	}
}

// onDisk installs onto a disk, as an answered question does it.
func (r *rig) onDisk(compose, seat string) {
	r.t.Helper()
	c := r.draft(compose)
	r.seated(seat)
	got := did[serverapps.ServerAppApplied](r.t)(r.m.Apply(r.t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner))
	if got.Job == nil {
		r.t.Fatalf("%+v", got)
	}
	if j := r.ended(got.Job.ID); j.Status != serverapps.JobDone {
		r.t.Fatalf("%+v", j)
	}
}
