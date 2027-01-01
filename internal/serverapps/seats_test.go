package serverapps_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

const big = "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"

// disk gives the server a further disk, as the list of disks and its machine know it.
func (r *rig) disk() {
	r.t.Helper()
	r.box.Disk(big, 1<<40, 1<<41)
	r.seats = []rooms.DiskRoom{{Free: 1 << 30, Size: 1 << 40}, {Disk: big, Name: "Big", Free: 1 << 40, Size: 1 << 41}}
	r.diskIs("here")
}

func (r *rig) diskIs(state string) {
	r.t.Helper()
	if err := r.st.Q.DiskPut(r.t.Context(), db.DiskPutParams{ID: big, Name: "Big", Drives: "[]", State: state}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) pulled() {
	r.t.Helper()
	r.box.Unplug(big)
	r.seats[1].Why = rooms.WhyAway
	r.diskIs("away")
}

func (r *rig) back() {
	r.t.Helper()
	r.diskIs("here")
	r.seats[1].Why = ""
	r.box.Plug(big)
}

// forget is the owner's word that a disk that is away does not come back.
func (r *rig) forget() {
	r.t.Helper()
	did[int64](r.t)(r.st.Q.DiskDelete(r.t.Context(), big))
	r.seats = nil
}

func (r *rig) looked() db.ServerApp {
	r.t.Helper()
	r.advance(time.Minute)
	r.m.Look(r.t.Context())
	return r.row()
}

// onDisk installs onto a disk, as the owner who was asked where.
func (r *rig) onDisk(compose, seat string) {
	r.t.Helper()
	c := r.draft(compose)
	got := did[serverapps.ServerAppApplied](r.t)(r.m.Apply(r.t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Seat: seat}, owner))
	if got.Job == nil {
		r.t.Fatalf("%+v", got)
	}
	if j := r.ended(got.Job.ID); j.Status != serverapps.JobDone {
		r.t.Fatalf("%+v", j)
	}
}

func seatedApp(t *testing.T) *rig {
	t.Helper()
	r := started(t)
	r.disk()
	r.onDisk(keeping("1"), big)
	r.box.Write(app, "one")
	return r
}

func TestANewAppGoesToTheDiskTheOwnerChose(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.disk()
	c := r.draft(keeping("1"))
	if len(c.Seats) != 2 || !c.Seats[0].Suggested || c.Seats[1].Disk != big {
		t.Fatalf("%+v", c.Seats)
	}
	if d := r.get(); len(d.Seats) != 2 || d.Seat != "" {
		t.Fatalf("%+v", d)
	}
	apply := func(seat string, by serverapps.By) error {
		_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: by.Owner, Seat: seat}, by)
		return err
	}
	want(t, apply("sdb", owner), serverapps.ErrInvalid)
	want(t, apply(strings.Replace(big, "0", "1", 1), owner), serverapps.ErrFit)
	for why, err := range map[string]error{rooms.WhyAway: run.ErrAway, rooms.WhyFull: serverapps.ErrFit, rooms.WhyReadOnly: serverapps.ErrFit} {
		r.seats[1].Why = why
		want(t, apply(big, owner), err)
	}
	r.seats[1].Why = ""
	if got := r.row(); got.State != string(serverapps.Draft) || got.Seat != "" {
		t.Fatalf("a refusal left something: %+v", got)
	}
	r.onDisk(keeping("1"), big)
	if got := r.onMachine(); got == nil || got.Seat != big || got.State != run.Healthy {
		t.Fatalf("%+v", got)
	}
	d := r.get()
	if d.Seat != big || d.SeatName != "Big" || d.Seats != nil || d.State != serverapps.Running {
		t.Fatalf("%+v", d)
	}
	if all := did[[]serverapps.ServerApp](t)(r.m.List(t.Context())); all[0].SeatName != "Big" {
		t.Fatalf("%+v", all)
	}
	c = r.draft(keeping("2"))
	if c.Seats != nil {
		t.Fatalf("an app that is there is asked about its disk: %+v", c.Seats)
	}
	want(t, apply(big, owner), serverapps.ErrState)
	r.seats = r.seats[:1]
	if all := did[serverapps.ServerAppCheck](t)(r.m.Check(t.Context(), "", serverapps.ServerAppFiles{Compose: strings.ReplaceAll(version("1"), "name: notes", "name: other")}, owner)); all.Seats != nil {
		t.Fatalf("somebody with one disk is asked: %+v", all.Seats)
	}
}

func TestTheDiskAnAgentNamedIsSuggestedToTheOwner(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.disk()
	plan := func(c serverapps.ServerAppCheck) string { return c.Plan.Hash }
	c := r.draft(outside("1"))
	got := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: plan(c), Seat: big}, agent))
	if !got.Asks || got.Job != nil {
		t.Fatalf("%+v", got)
	}
	d := r.get()
	if len(d.Seats) != 2 || d.Seats[0].Suggested || !d.Seats[1].Suggested || d.Seat != "" {
		t.Fatalf("%+v", d)
	}
	// The owner leaves it on the main disk, and that counts.
	job := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: plan(c), Yes: true}, owner)).Job
	if j := r.ended(job.ID); j.Status != serverapps.JobDone || r.row().Seat != "" || r.onMachine().Seat != "" {
		t.Fatalf("%+v %+v", j, r.row())
	}
}

func TestAnAgentInstallsOntoTheDiskTheOwnerAskedFor(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.disk()
	c := r.draft(version("1"))
	job := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Seat: big}, agent)).Job
	if job == nil || r.ended(job.ID).Status != serverapps.JobDone || r.onMachine().Seat != big {
		t.Fatalf("%+v %+v", job, r.onMachine())
	}
	c = r.draft(slower())
	_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Seat: big}, agent)
	want(t, err, serverapps.ErrState)
}

func TestAnAppWaitsForItsDiskAndStartsWithIt(t *testing.T) {
	t.Parallel()
	r := seatedApp(t)
	r.pulled()
	if got := r.looked(); got.State != string(serverapps.Failing) || got.Code != serverapps.CodeDiskAway || got.Wanted != 1 {
		t.Fatalf("%+v", got)
	}
	if n := r.notices(); len(n) != 0 {
		t.Fatalf("the owner hears of it twice, the disks tell it: %+v", n)
	}
	calls := len(r.copier.Saves())
	for name, f := range map[string]func() error{
		"start":        func() error { _, err := r.m.Start(t.Context(), app, owner); return err },
		"restart":      func() error { _, err := r.m.Restart(t.Context(), app, owner); return err },
		"copy":         func() error { _, err := r.m.Copy(t.Context(), app, owner); return err },
		"planned copy": func() error { _, err := r.m.CopyByPlan(t.Context(), app); return err },
		"start empty":  func() error { _, err := r.m.StartEmpty(t.Context(), app, owner); return err },
		"remove":       func() error { _, err := r.m.Remove(t.Context(), app, true, owner); return err },
		"put away": func() error {
			_, err := r.m.PutAway(t.Context(), app, serverapps.ServerAppPutAway{}, owner)
			return err
		},
	} {
		if err := f(); !errors.Is(err, run.ErrAway) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := r.row(); got.Wanted != 1 || len(r.copier.Saves()) != calls {
		t.Fatalf("%+v", got)
	}
	r.back()
	if got := r.looked(); got.State != string(serverapps.Running) || got.Code != "" {
		t.Fatalf("%+v", got)
	}
	if r.box.Text(app) != "one" || len(r.notices()) != 0 {
		t.Fatalf("%q %+v", r.box.Text(app), r.notices())
	}
}

func TestAnAppThatIsOffStaysOffWhenItsDiskIsBack(t *testing.T) {
	t.Parallel()
	r := seatedApp(t)
	r.pulled()
	r.looked()
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.Stop(t.Context(), app, owner)).ID); j.Status != serverapps.JobDone {
		t.Fatalf("an app without its disk cannot be stopped: %+v", j)
	}
	if got := r.looked(); got.State != string(serverapps.Stopped) || got.Code != serverapps.CodeDiskAway {
		t.Fatalf("%+v", got)
	}
	r.back()
	if got := r.looked(); got.State != string(serverapps.Stopped) || got.Code != "" || r.onMachine().State != run.Stopped {
		t.Fatalf("%+v %+v", got, r.onMachine())
	}
}

func TestAJobThatLostTheDiskGoesBackWhenItIsThereAgain(t *testing.T) {
	t.Parallel()
	r := seatedApp(t)
	r.m.Hook(func(s serverapps.Step, when string) {
		if s == serverapps.StepStart && when == "before" {
			r.pulled()
		}
	})
	c := r.draft(strings.Replace(keeping("1"), "    environment:", "    stop_grace_period: 20s\n    environment:", 1))
	job := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job
	r.until("the job to wait", func() bool {
		return did[serverapps.ServerJob](t)(r.m.Job(t.Context(), job.ID)).Code == serverapps.CodeDiskAway && r.clock().After(time.Unix(1_800_000_000, 0).Add(time.Hour))
	})
	r.m.Hook(func(serverapps.Step, string) {})
	r.back()
	if j := r.ended(job.ID); j.Status != serverapps.JobBack || j.Code != serverapps.CodeDiskAway {
		t.Fatalf("%+v", j)
	}
	if got := r.looked(); got.State != string(serverapps.Running) || r.box.Text(app) != "one" {
		t.Fatalf("%+v", got)
	}
}

func TestAStartThatLostTheDiskIsMadeUpFor(t *testing.T) {
	t.Parallel()
	r := seatedApp(t)
	r.ended(did[serverapps.ServerJob](t)(r.m.Stop(t.Context(), app, owner)).ID)
	r.m.Hook(func(s serverapps.Step, when string) {
		if s == serverapps.StepStart && when == "before" {
			r.pulled()
		}
	})
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.Start(t.Context(), app, owner)).ID); j.Status != serverapps.JobFailed || j.Code != serverapps.CodeDiskAway {
		t.Fatalf("%+v", j)
	}
	r.m.Hook(func(serverapps.Step, string) {})
	r.back()
	// Its machine had it off and does not start it.
	r.looked()
	if j := r.ended(r.job().ID); j.Kind != serverapps.Start || j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	if got := r.looked(); got.State != string(serverapps.Running) {
		t.Fatalf("%+v", got)
	}
}

func TestADiskTheOwnerForgotTakesItsDataAlong(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(t *testing.T, r *rig){
		"a copy": func(t *testing.T, r *rig) {
			id := r.copies()[0].ID
			if j := r.ended(did[serverapps.ServerJob](t)(r.m.Restore(t.Context(), app, serverapps.ServerAppRestore{Copy: id}, owner)).ID); j.Status != serverapps.JobDone {
				t.Fatalf("%+v", j)
			}
			if got := r.looked(); got.State != string(serverapps.Running) || got.Seat != "" || r.onMachine().Seat != "" || r.box.Text(app) != "one" {
				t.Fatalf("%+v %+v", got, r.onMachine())
			}
		},
		"empty": func(t *testing.T, r *rig) {
			if j := r.ended(did[serverapps.ServerJob](t)(r.m.StartEmpty(t.Context(), app, owner)).ID); j.Status != serverapps.JobDone {
				t.Fatalf("%+v", j)
			}
			if got := r.looked(); got.State != string(serverapps.Running) || got.Seat != "" || r.onMachine().Seat != "" {
				t.Fatalf("%+v %+v", got, r.onMachine())
			}
		},
		"removal": func(t *testing.T, r *rig) {
			if j := r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, true, owner)).ID); j.Status != serverapps.JobDone || r.onMachine() != nil {
				t.Fatalf("%+v %+v", j, r.onMachine())
			}
		},
		"removal without the data": func(t *testing.T, r *rig) {
			r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
			if d := r.get(); d.State != serverapps.Removed || d.Code != serverapps.CodeNoData {
				t.Fatalf("%+v", d)
			}
			if j := r.ended(did[serverapps.ServerJob](t)(r.m.StartEmpty(t.Context(), app, owner)).ID); j.Status != serverapps.JobDone || r.row().Seat != "" || r.onMachine().Seat != "" {
				t.Fatalf("%+v %+v", j, r.row())
			}
		},
		"put away": func(t *testing.T, r *rig) {
			if j := r.ended(did[serverapps.ServerJob](t)(r.m.PutAway(t.Context(), app, serverapps.ServerAppPutAway{}, owner)).ID); j.Status != serverapps.JobDone || r.onMachine() != nil {
				t.Fatalf("%+v %+v", j, r.onMachine())
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := seatedApp(t)
			if j := r.ended(did[serverapps.ServerJob](t)(r.m.Copy(t.Context(), app, owner)).ID); j.Status != serverapps.JobDone {
				t.Fatalf("%+v", j)
			}
			r.pulled()
			r.looked()
			_, err := r.m.Restore(t.Context(), app, serverapps.ServerAppRestore{Copy: r.copies()[0].ID}, owner)
			want(t, err, run.ErrAway)
			r.forget()
			if got := r.looked(); got.State != string(serverapps.Failing) || got.Code != serverapps.CodeNoData {
				t.Fatalf("%+v", got)
			}
			end(t, r)
		})
	}
}

func TestARemovedAppComesBackOnItsDisk(t *testing.T) {
	t.Parallel()
	r := seatedApp(t)
	r.ended(did[serverapps.ServerJob](t)(r.m.Copy(t.Context(), app, owner)).ID)
	r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
	r.pulled()
	if d := r.get(); d.State != serverapps.Removed || d.Code != serverapps.CodeDiskAway || d.Seat != big {
		t.Fatalf("%+v", d)
	}
	again := serverapps.ServerAppApply{Plan: r.row().Plan, Again: true, Yes: true}
	_, err := r.m.Apply(t.Context(), app, again, owner)
	want(t, err, run.ErrAway)
	_, err = r.m.Remove(t.Context(), app, true, owner)
	want(t, err, run.ErrAway)
	r.back()
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.Restore(t.Context(), app, serverapps.ServerAppRestore{Copy: r.copies()[0].ID}, owner)).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	if got := r.onMachine(); got == nil || got.Seat != big || r.row().Seat != big {
		t.Fatalf("%+v %+v", got, r.row())
	}
	r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
	if j := r.ended(did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, again, owner)).Job.ID); j.Status != serverapps.JobDone || r.onMachine().Seat != big {
		t.Fatalf("%+v %+v", j, r.onMachine())
	}
}

func TestAnAppThatWasPutAwayComesBackOnItsDiskOrTheMainOne(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		change func(r *rig)
		seat   string
	}{
		"there":     {func(*rig) {}, big},
		"away":      {(*rig).pulled, ""},
		"forgotten": {(*rig).forget, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := seatedApp(t)
			if j := r.ended(did[serverapps.ServerJob](t)(r.m.PutAway(t.Context(), app, serverapps.ServerAppPutAway{}, owner)).ID); j.Status != serverapps.JobDone {
				t.Fatalf("%+v", j)
			}
			x.change(r)
			all := did[[]db.ServerAppsAway](t)(r.st.Q.ServerAppsAway(t.Context()))
			if j := r.ended(did[serverapps.ServerJob](t)(r.m.BringAway(t.Context(), all[0].ID, serverapps.ServerAppBringAway{}, owner)).ID); j.Status != serverapps.JobDone {
				t.Fatalf("%+v", j)
			}
			if got := r.onMachine(); got == nil || got.Seat != x.seat || r.row().Seat != x.seat || r.box.Text(app) != "one" {
				t.Fatalf("%+v %+v", got, r.row())
			}
		})
	}
}

func TestTheRowFollowsTheDiskItsMachineNames(t *testing.T) {
	t.Parallel()
	r := seatedApp(t)
	did[int64](t)(r.st.Q.ServerAppSeatSet(t.Context(), db.ServerAppSeatSetParams{ID: app}))
	if got := r.looked(); got.Seat != big || got.State != string(serverapps.Running) {
		t.Fatalf("%+v", got)
	}
	did[int64](t)(r.st.Q.ServerAppSeatSet(t.Context(), db.ServerAppSeatSetParams{ID: app}))
	if err := r.m.Adopt(t.Context(), serverapps.Adopted{App: app, Placement: r.row().Placement, Runs: true}); err != nil || r.row().Seat != big {
		t.Fatalf("%v %+v", err, r.row())
	}
}

func TestAMoveLeavesTheDiskAndTheWayBackKnowsIt(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.attic()
	r.disk()
	r.onDisk(kept("1"), big)
	r.box.Write(app, "one")
	moved := func() {
		t.Helper()
		if j := r.ended(moveTo(attic)(r).ID); j.Status != serverapps.JobDone || r.row().Seat != "" {
			t.Fatalf("%+v %+v", j, r.row())
		}
		if w := r.ways(); len(w) != 1 || w[0].Seat != big {
			t.Fatalf("%+v", w)
		}
	}
	moved()
	r.pulled()
	_, err := r.m.GoBack(t.Context(), app, owner)
	want(t, err, run.ErrAway)
	r.back()
	if j := r.ended(goBack(r).ID); j.Status != serverapps.JobDone || r.row().Seat != big {
		t.Fatalf("%+v %+v", j, r.row())
	}
	if got := r.onMachine(); got == nil || got.Seat != big || got.State != run.Healthy {
		t.Fatalf("%+v", got)
	}
}

func TestAnOldSideOnADiskIsLeftUntilTheDiskIsBackOrForgotten(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]func(r *rig){"back": (*rig).back, "forgotten": (*rig).forget} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := started(t)
			r.attic()
			r.disk()
			r.onDisk(kept("1"), big)
			r.ended(moveTo(attic)(r).ID)
			r.pulled()
			r.advance(8 * 24 * time.Hour)
			r.m.CleanUp(t.Context())
			if w := r.ways(); len(w) != 1 {
				t.Fatalf("%+v", w)
			}
			x(r)
			r.advance(time.Hour)
			r.m.CleanUp(t.Context())
			if w := r.ways(); len(w) != 0 || slices.ContainsFunc(did[[]run.AppState](t)(r.box.State(t.Context())), func(s run.AppState) bool { return s.App == app }) {
				t.Fatalf("%+v", w)
			}
		})
	}
}

func TestAnInstallationOntoADiskOutlivesTheServer(t *testing.T) {
	t.Parallel()
	for _, step := range serverapps.Steps[serverapps.Install] {
		if step == serverapps.StepCheck {
			continue
		}
		for _, when := range moments {
			t.Run(when+" "+string(step), func(t *testing.T) {
				t.Parallel()
				r := started(t)
				r.disk()
				j := r.cut(step, when, func(r *rig) serverapps.ServerJob {
					c := r.draft(keeping("1"))
					return *did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Seat: big}, owner)).Job
				})
				r.sound()
				if st := r.onMachine(); j.Status != serverapps.JobDone || r.row().Seat != big || st.Seat != big {
					t.Fatalf("%+v %+v %+v", j, r.row(), st)
				}
			})
		}
	}
}

func TestAnAppOfALostServerComesBackToTheDiskOfItsOldSide(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.attic()
	r.disk()
	r.onDisk(kept("1"), big)
	r.box.Write(app, "one")
	r.ended(order((*serverapps.Manager).Copy)(r).ID)
	r.ended(moveTo(attic)(r).ID)
	r.pulled()
	r.lose()
	from := serverapps.ServerAppRestore{Copy: r.copies()[0].ID}
	_, err := r.m.Restore(t.Context(), app, from, owner)
	want(t, err, run.ErrAway)
	r.back()
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.Restore(t.Context(), app, from, owner)).ID); j.Status != serverapps.JobDone || r.row().Seat != big || r.onMachine().Seat != big || r.box.Text(app) != "one" {
		t.Fatalf("%+v %+v", j, r.row())
	}
}

func TestAnAppWhoseDiskCameBackWithoutItsFilesComesFromACopy(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		seat, text string
		again      func(r *rig) serverapps.ServerJob
	}{
		"a copy": {big, "one", func(r *rig) serverapps.ServerJob {
			return did[serverapps.ServerJob](r.t)(r.m.Restore(r.t.Context(), app, serverapps.ServerAppRestore{Copy: r.copies()[0].ID}, owner))
		}},
		"by itself": {big, "one", func(r *rig) serverapps.ServerJob {
			return did[serverapps.ServerJob](r.t)(r.m.BringBack(r.t.Context(), app, r.copies()[0].ID))
		}},
		"empty": {"", "", func(r *rig) serverapps.ServerJob {
			return did[serverapps.ServerJob](r.t)(r.m.StartEmpty(r.t.Context(), app, owner))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := seatedApp(t)
			r.ended(did[serverapps.ServerJob](t)(r.m.Copy(t.Context(), app, owner)).ID)
			r.pulled()
			r.looked()
			r.box.Emptied(app)
			r.back()
			if got := r.looked(); got.State != string(serverapps.Failing) || got.Code != serverapps.CodeNoData || got.Seat != big {
				t.Fatalf("%+v", got)
			}
			calls := len(r.copier.Saves())
			for what, f := range map[string]func() error{
				"start": func() error { _, err := r.m.Start(t.Context(), app, owner); return err },
				"copy":  func() error { _, err := r.m.CopyByPlan(t.Context(), app); return err },
			} {
				if err := f(); !errors.Is(err, serverapps.ErrNoData) {
					t.Errorf("%s: %v", what, err)
				}
			}
			if len(r.copier.Saves()) != calls {
				t.Error("nothing was saved over the good copies")
			}
			if j := r.ended(x.again(r).ID); j.Status != serverapps.JobDone {
				t.Fatalf("%+v", j)
			}
			if got := r.looked(); got.State != string(serverapps.Running) || got.Seat != x.seat || r.onMachine().Seat != x.seat || r.box.Text(app) != x.text {
				t.Fatalf("%+v %+v %q", got, r.onMachine(), r.box.Text(app))
			}
		})
	}
}

func TestADiskThatIsThereAndCannotBeUsedIsNotCalledUnplugged(t *testing.T) {
	t.Parallel()
	r := seatedApp(t)
	r.pulled()
	r.looked()
	for state, code := range map[string]string{"away": serverapps.CodeDiskAway, "held": serverapps.CodeDiskAway, "read-only": serverapps.CodeDiskTrouble, "broken": serverapps.CodeDiskTrouble, "older": serverapps.CodeDiskTrouble, "closed": serverapps.CodeDiskTrouble} {
		r.diskIs(state)
		if d := r.get(); d.Code != code || d.SeatName != "Big" {
			t.Errorf("%s: %+v", state, d)
		}
	}
	r.back()
	if got := r.looked(); got.State != string(serverapps.Running) || r.get().Code != "" {
		t.Fatalf("%+v", got)
	}
}
