package serverapps_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/store/db"
)

// keeping is a version with a folder of its own.
func keeping(v string) string {
	return strings.Replace(version(v), "    environment:", "    volumes: [\"data:/data\"]\n    environment:", 1) + "volumes:\n  data:\n"
}

// restores has a copy of "then" with version 1, while version 2 runs with "now".
func restores(r *rig) {
	r.installed(keeping("1"))
	r.box.Write(app, "then")
	r.ended(order((*serverapps.Manager).Copy)(r).ID)
	r.box.Write(app, "now")
	r.ended(r.apply(keeping("2")).ID)
}

func (r *rig) copies() []serverapps.ServerAppCopy {
	r.t.Helper()
	return did[serverapps.ServerAppCopies](r.t)(r.m.Copies(r.t.Context(), app)).Copies
}

func (r *rig) restore(keep bool) serverapps.ServerJob {
	r.t.Helper()
	all := r.copies()
	return did[serverapps.ServerJob](r.t)(r.m.Restore(r.t.Context(), app, serverapps.ServerAppRestore{Copy: byHand(all).ID, Keep: keep}, owner))
}

func byHand(all []serverapps.ServerAppCopy) serverapps.ServerAppCopy {
	return all[slices.IndexFunc(all, func(c serverapps.ServerAppCopy) bool { return c.Trigger == serverapps.CopyByHand })]
}

// A kind that is built leaves the list and gets a scene.
var (
	copyScenes = []scene{
		{serverapps.Copy, func(r *rig) { r.installed(keeping("1")) }, order((*serverapps.Manager).Copy)},
		{serverapps.Copy, func(r *rig) {
			r.installed(keeping("1"))
			r.box.fail("dump", errors.ErrUnsupported)
		}, order((*serverapps.Manager).Copy)},
		{serverapps.Restore, restores, func(r *rig) serverapps.ServerJob { return r.restore(true) }},
		{serverapps.Restore, func(r *rig) {
			restores(r)
			r.ended(did[serverapps.ServerJob](r.t)(r.m.Remove(r.t.Context(), app, false, owner)).ID)
		}, func(r *rig) serverapps.ServerJob { return r.restore(true) }},
	}
	copiesNotBuilt = map[serverapps.JobKind]func(r *rig) (serverapps.ServerJob, error){}
)

func TestARestoreBringsTheDataAndItsVersionBack(t *testing.T) {
	t.Parallel()
	r := started(t)
	restores(r)
	then := byHand(r.copies()).Plan
	if j := r.ended(r.restore(true).ID); j.Status != serverapps.JobDone || j.Code != "" || j.Bytes != 4 || j.Total != 4 {
		t.Fatalf("%+v", j)
	}
	r.sound()
	all := r.copies()
	if r.box.Text(app) != "then" || r.row().Plan != then || len(r.box.Beside()) != 0 || len(all) != 3 || all[0].Trigger != serverapps.CopyBeforeRestore || all[0].Until == 0 {
		t.Fatalf("%q %+v %v %+v", r.box.Text(app), r.row(), r.box.Beside(), all)
	}
	if _, err := r.m.Restore(t.Context(), app, serverapps.ServerAppRestore{Copy: "bk_none"}, owner); !errors.Is(err, serverapps.ErrNotFound) {
		t.Error(err)
	}
	if _, err := r.m.Restore(t.Context(), app, serverapps.ServerAppRestore{Copy: all[0].ID}, agent); !errors.Is(err, serverapps.ErrYes) {
		t.Error(err)
	}
}

func TestARestoreThatFailsLeavesTheAppAsItWas(t *testing.T) {
	t.Parallel()
	ends := run.ServiceState{State: run.Failing, Exit: 1}
	for _, when := range append([]string{""}, moments...) {
		t.Run("cut "+when, func(t *testing.T) {
			t.Parallel()
			r := started(t)
			restores(r)
			was := r.row()
			r.box.ill(byHand(r.copies()).Plan, ends)
			begin := func(r *rig) serverapps.ServerJob { return r.restore(false) }
			var j serverapps.ServerJob
			if when == "" {
				j = r.ended(begin(r).ID)
			} else {
				j = r.cut("back", when, begin)
			}
			r.sound()
			if j.Status != serverapps.JobBack || j.Code != serverapps.CodeEnded || r.box.Text(app) != "now" || r.row().Plan != was.Plan || r.row().State != string(serverapps.Running) || len(r.box.Beside()) != 0 {
				t.Fatalf("%+v %+v %q %v", j, r.row(), r.box.Text(app), r.box.Beside())
			}
		})
	}
}

func TestTheOwnerStopsARestoreOrACopy(t *testing.T) {
	t.Parallel()
	for _, s := range copyScenes {
		for _, step := range serverapps.Steps[s.kind] {
			if step == serverapps.StepSweep {
				continue
			}
			t.Run(string(s.kind)+" "+string(step), func(t *testing.T) {
				t.Parallel()
				r := started(t)
				s.set(r)
				text, plan, state := r.box.Text(app), r.row().Plan, r.row().State
				r.server()
				var j serverapps.ServerJob
				var err error
				r.m.Hook(func(now serverapps.Step, when string) {
					if now == step && when == "before" {
						_, err = r.m.StopJob(context.Background(), j.ID)
					}
				})
				j = s.begin(r)
				r.serve()
				j = r.ended(j.ID)
				r.sound()
				if err != nil || j.Status == serverapps.JobDone || j.Code != serverapps.CodeStopped || r.row().State != state || r.row().Plan != plan || r.box.Text(app) != text {
					t.Fatalf("%v %+v %+v %q", err, j, r.row(), r.box.Text(app))
				}
			})
		}
	}
}

func TestAnAppOnlyStandsStillWhenItHasTo(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		dump  error
		modes []serverapps.CopyMode
	}{
		"a known database": {nil, []serverapps.CopyMode{serverapps.CopyLive}},
		"nothing known":    {errors.ErrUnsupported, []serverapps.CopyMode{serverapps.CopyWarm, serverapps.CopyCold}},
		"a broken one":     {run.ErrDatabase, []serverapps.CopyMode{serverapps.CopyWarm, serverapps.CopyCold}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := started(t)
			r.installed(keeping("1"))
			r.box.fail("dump", x.dump)
			j := r.ended(order((*serverapps.Manager).Copy)(r).ID)
			r.sound()
			var modes []serverapps.CopyMode
			for _, o := range r.copier.Saves() {
				modes = append(modes, o.Mode)
			}
			if j.Status != serverapps.JobDone || !slices.Equal(modes, x.modes) || r.row().State != string(serverapps.Running) || len(r.copies()) != 1 {
				t.Fatalf("%+v %v %+v", j, modes, r.row())
			}
		})
	}
}

func TestAnAppStaysOpenUntilItsCopyHasItsTurn(t *testing.T) {
	t.Parallel()
	for kind, x := range map[serverapps.JobKind]struct {
		before func(r *rig)
		begin  func(r *rig) serverapps.ServerJob
		still  serverapps.State
	}{
		serverapps.Update:  {func(r *rig) { r.offered() }, (*rig).update, serverapps.Updating},
		serverapps.Restore: {restores, func(r *rig) serverapps.ServerJob { return r.restore(true) }, serverapps.Updating},
		serverapps.Copy: {func(r *rig) {
			r.installed(keeping("1"))
			r.box.fail("dump", errors.ErrUnsupported)
		}, order((*serverapps.Manager).Copy), serverapps.Running},
	} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			r := started(t)
			copier := &serverappstest.Copier{}
			r.saver = copier
			r.server()
			r.serve()
			x.before(r)
			waits, free := make(chan struct{}), make(chan struct{})
			copier.Turn = func(ctx context.Context) error {
				close(waits)
				select {
				case <-free:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			var closed serverapps.ServerApp
			r.server()
			r.m.Hook(func(step serverapps.Step, when string) {
				if step == serverapps.StepStart && when == "before" {
					closed = did[serverapps.ServerAppDetail](t)(r.m.Get(context.Background(), app)).ServerApp
				}
			})
			r.serve()
			j := x.begin(r)
			<-waits
			if d := r.get(); d.State != serverapps.Running || d.Job.Code != serverapps.CodeTurn || serverapps.Still(did[db.ServerJob](t)(r.st.Q.ServerJobGet(t.Context(), j.ID))) || r.onMachine().State != run.Healthy {
				t.Errorf("%+v %+v %s", d.ServerApp, d.Job, r.onMachine().State)
			}
			close(free)
			r.good(j.ID)
			r.sound()
			if kind != serverapps.Copy && (closed.State != x.still || closed.Job.Code != "") || r.get().State != serverapps.Running {
				t.Errorf("%+v", closed)
			}
		})
	}
}

func TestAnUpdateThatIsCutWithTheAppOffGoesOn(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.offered()
	j := r.cut(serverapps.StepCopy, "stopped", (*rig).update)
	r.sound()
	if j.Status != serverapps.JobDone || r.get().State != serverapps.Running {
		t.Fatalf("%+v %+v", j, r.row())
	}
}

func TestACopyThatFailsStartsTheAppAgain(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(keeping("1"))
	r.box.fail("dump", errors.ErrUnsupported)
	r.server()
	r.m.Hook(func(step serverapps.Step, when string) {
		if step == serverapps.StepCopy && when == "during" {
			r.copier.FailCold(errors.New("no"))
		}
	})
	r.serve()
	j := r.ended(order((*serverapps.Manager).Copy)(r).ID)
	r.sound()
	if j.Status != serverapps.JobBack || j.Code != serverapps.CodeCopy || r.row().State != string(serverapps.Running) {
		t.Fatalf("%+v %+v", j, r.row())
	}
}

// gone removes the second machine without asking its apps, as an owner does whose server is lost.
func (r *rig) gone(id string) {
	r.t.Helper()
	if _, err := r.st.DB.ExecContext(r.t.Context(), "DELETE FROM machines WHERE id = ?", id); err != nil {
		r.t.Fatal(err)
	}
	r.server()
	delete(r.far, id)
	r.server()
	r.serve()
}

func TestAnAppOfALostMachineComesBackFromItsLastCopy(t *testing.T) {
	t.Parallel()
	for _, fails := range []bool{false, true} {
		r, far := withAttic(t)
		if _, err := r.put(app, keeping("1"), attic); err != nil {
			t.Fatal(err)
		}
		far.Write(app, "then")
		r.ended(order((*serverapps.Manager).Copy)(r).ID)
		id := r.copies()[0].ID
		if _, err := r.m.Restore(t.Context(), app, serverapps.ServerAppRestore{Copy: id, Machine: home}, owner); !errors.Is(err, serverapps.ErrState) {
			t.Error("a restore moved an app that runs elsewhere:", err)
		}
		r.box.ShareBackups(far.Fake)
		r.gone(attic)
		was := r.row()
		if fails {
			r.box.ill(was.Plan, run.ServiceState{State: run.Failing, Exit: 1})
		}
		j := r.ended(did[serverapps.ServerJob](t)(r.m.Restore(t.Context(), app, serverapps.ServerAppRestore{Copy: id, Machine: home, Keep: true}, owner)).ID)
		if fails {
			if j.Status != serverapps.JobBack || r.row().Machine != attic || r.row().Placement != was.Placement || r.box.HasData(app) {
				t.Errorf("%+v %+v", j, r.row())
			}
			continue
		}
		r.sound()
		if j.Status != serverapps.JobDone || r.row().Machine != "" || r.row().Placement != was.Placement+1 || r.box.Text(app) != "then" || len(r.box.Beside()) != 0 {
			t.Errorf("%+v %+v %q", j, r.row(), r.box.Text(app))
		}
	}
}

func TestARemovedAppComesBackFromACopy(t *testing.T) {
	t.Parallel()
	for _, fails := range []bool{false, true} {
		r := started(t)
		restores(r)
		id, now := r.copies()[0], r.row()
		r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
		if fails {
			r.box.ill(id.Plan, run.ServiceState{State: run.Failing, Exit: 1})
		}
		j := r.ended(r.restore(true).ID)
		r.sound()
		if fails {
			if j.Status != serverapps.JobBack || r.row().State != string(serverapps.Removed) || r.box.Text(app) != "now" {
				t.Errorf("%+v %+v %q", j, r.row(), r.box.Text(app))
			}
			continue
		}
		if all := r.copies(); all[0].Trigger != serverapps.CopyBeforeRestore {
			t.Errorf("no copy of what was still there: %+v", all)
		}
		if j.Status != serverapps.JobDone || r.row().Placement <= now.Placement || r.row().Plan != id.Plan || r.box.Text(app) != "then" {
			t.Errorf("%+v %+v %q", j, r.row(), r.box.Text(app))
		}
	}
}

func TestAnAppItsMachineNoLongerHasComesBack(t *testing.T) {
	t.Parallel()
	for _, fails := range []bool{false, true} {
		r := started(t)
		restores(r)
		id := byHand(r.copies()).Plan
		if err := r.box.Erase(t.Context()); err != nil {
			t.Fatal(err)
		}
		r.until("the machine to say so", func() bool {
			r.advance(time.Minute)
			r.m.Look(t.Context())
			return r.row().Code == serverapps.CodeNoData
		})
		was := r.row()
		if fails {
			r.box.ill(id, run.ServiceState{State: run.Failing, Exit: 1})
		}
		j := r.ended(r.restore(true).ID)
		if fails {
			if j.Status != serverapps.JobBack || r.row() != was || r.onMachine() != nil && r.onMachine().State == run.Healthy {
				t.Errorf("%+v %+v", j, r.row())
			}
			continue
		}
		r.sound()
		if j.Status != serverapps.JobDone || r.box.Text(app) != "then" {
			t.Errorf("%+v %q", j, r.box.Text(app))
		}
	}
}

func TestAnAppFromAnotherServerStartsWithItsData(t *testing.T) {
	t.Parallel()
	r := started(t)
	restores(r)
	copies := r.copies()
	r.ended(did[serverapps.ServerJob](t)(r.m.Stop(t.Context(), app, owner)).ID)
	if _, err := r.m.BringBack(t.Context(), app, copies[0].ID); !errors.Is(err, serverapps.ErrThere) || r.box.Text(app) != "now" {
		t.Error("an app with data of its own was replaced:", err)
	}
	if err := r.box.Erase(t.Context()); err != nil {
		t.Fatal(err)
	}
	j := r.ended(did[serverapps.ServerJob](t)(r.m.BringBack(t.Context(), app, byHand(copies).ID)).ID)
	r.sound()
	if j.Status != serverapps.JobDone || r.row().State != string(serverapps.Running) || r.box.Text(app) != "then" {
		t.Errorf("%+v %+v %q", j, r.row(), r.box.Text(app))
	}
}

func TestAPlannedCopyTriesOneThatIsThere(t *testing.T) {
	t.Parallel()
	for _, when := range append([]string{""}, moments...) {
		r := started(t)
		r.installed(keeping("1"))
		r.box.Write(app, "now")
		r.copier.Due()
		begin := func(r *rig) serverapps.ServerJob {
			return did[serverapps.ServerJob](t)(r.m.CopyByPlan(t.Context(), app))
		}
		var j serverapps.ServerJob
		if when == "" {
			j = r.ended(begin(r).ID)
		} else {
			j = r.cut(serverapps.StepSweep, when, begin)
		}
		r.until("the trial ended", func() bool { return len(r.copier.Trials()) == 1 && len(r.box.Beside()) == 0 })
		r.sound()
		if j.Status != serverapps.JobDone || !slices.Equal(r.copier.Trials(), []error{nil}) || len(r.box.Beside()) != 0 || r.box.Text(app) != "now" || r.copies()[0].Trigger != serverapps.CopyPlanned {
			t.Errorf("%s: %+v %v %v", when, j, r.copier.Trials(), r.box.Beside())
		}
	}
}

func TestTheCopiesGoWithTheData(t *testing.T) {
	t.Parallel()
	r := started(t)
	restores(r)
	r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, true, owner)).ID)
	if all := did[serverapps.ServerAppCopies](t)(r.copier.List(t.Context(), app)); len(all.Copies) != 0 {
		t.Errorf("%+v", all)
	}
}

func TestADatabaseWithoutADumpStandsStillBesideAKnownOne(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(strings.Replace(keeping("1"), "image: ", "image: docker.io/clickhouse/clickhouse-server:1 # ", 1))
	j := r.ended(order((*serverapps.Manager).Copy)(r).ID)
	r.sound()
	if all := r.copier.Saves(); j.Status != serverapps.JobDone || len(all) != 2 || all[1].Mode != serverapps.CopyCold {
		t.Fatalf("%+v %+v", j, all)
	}
}

func TestATrialHoldsNoJobUpAndTheNextOneCutsIt(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(keeping("1"))
	r.box.Write(app, "now")
	begun := make(chan struct{})
	r.copier.Trying = func(ctx context.Context) error {
		close(begun)
		<-ctx.Done()
		return ctx.Err()
	}
	r.copier.Due()
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.CopyByPlan(t.Context(), app)).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	<-begun
	if len(r.box.Beside()) != 1 {
		t.Fatal("nothing was put back")
	}
	if j := r.ended(order((*serverapps.Manager).Restart)(r).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.sound()
	if len(r.box.Beside()) != 0 || len(r.copier.Trials()) != 0 || r.box.Text(app) != "now" {
		t.Fatalf("%v %v", r.box.Beside(), r.copier.Trials())
	}
}

func TestARestoreThatCannotGoBackKeepsTheDataOfNowBeside(t *testing.T) {
	t.Parallel()
	r := started(t)
	restores(r)
	bad := errors.New("the disk does not answer")
	r.box.ill(byHand(r.copies()).Plan, run.ServiceState{State: run.Failing, Exit: 1})
	swaps := 0
	r.box.mu.Lock()
	r.box.during = func(name string) {
		if name == "swap" {
			if swaps++; swaps == 2 {
				r.box.fails["swap"] = bad
			}
		}
	}
	r.box.mu.Unlock()
	if j := r.ended(r.restore(false).ID); j.Status != serverapps.JobFailed {
		t.Fatalf("%+v", j)
	}
	beside := func(when string) {
		t.Helper()
		r.advance(time.Hour)
		r.m.CleanUp(t.Context())
		if len(r.box.Beside()) != 1 {
			t.Fatalf("%s: the only data of now is gone, the app has %q", when, r.box.Text(app))
		}
	}
	beside("after the restore")
	if got := r.row(); got.Code != serverapps.CodeCopy {
		t.Fatalf("%+v", got)
	}
	r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
	beside("after the removal")
}

func TestAnAppWhoseImageKeepsItsDataStandsStillForItsCopy(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		kept  map[string][]string
		modes []serverapps.CopyMode
	}{
		"nothing is kept":      {nil, []serverapps.CopyMode{serverapps.CopyLive}},
		"the image says where": {map[string][]string{"web": {"/library"}}, []serverapps.CopyMode{serverapps.CopyWarm, serverapps.CopyCold}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := started(t)
			r.installed(version("1"))
			r.box.mu.Lock()
			r.box.says = func(s *run.AppState) { s.Kept = x.kept }
			r.box.mu.Unlock()
			r.box.fail("dump", errors.ErrUnsupported)
			if j := r.ended(order((*serverapps.Manager).Copy)(r).ID); j.Status != serverapps.JobDone {
				t.Fatalf("%+v", j)
			}
			var modes []serverapps.CopyMode
			for _, o := range r.copier.Saves() {
				modes = append(modes, o.Mode)
			}
			if !slices.Equal(modes, x.modes) {
				t.Errorf("%v, want %v", modes, x.modes)
			}
		})
	}
}

func TestARestoreMakesALostPlanAgainFromItsFiles(t *testing.T) {
	t.Parallel()
	r := started(t)
	restores(r)
	c := byHand(r.copies())
	if c.Tree == "" {
		t.Fatal("a copy does not know its files")
	}
	if _, err := r.st.DB.ExecContext(t.Context(), "DELETE FROM server_app_plans WHERE hash = ?", c.Plan); err != nil {
		t.Fatal(err)
	}
	if j := r.ended(r.restore(true).ID); j.Status != serverapps.JobDone || j.Code != "" {
		t.Fatalf("%+v", j)
	}
	if r.row().Plan != c.Plan || r.box.Text(app) != "then" {
		t.Fatalf("%+v %q", r.row(), r.box.Text(app))
	}
}

func TestKeysOfDevicesEndWithARemovedApp(t *testing.T) {
	t.Parallel()
	r := started(t)
	restores(r)
	id := sql.NullString{String: app, Valid: true}
	if err := r.st.Q.DeviceKeyCreate(t.Context(), db.DeviceKeyCreateParams{ID: "k", Purpose: "app", App: id, Name: "Lost phone", Hash: "h", Now: 1}); err != nil {
		t.Fatal(err)
	}
	r.ended(did[serverapps.ServerJob](t)(r.m.Stop(t.Context(), app, owner)).ID)
	if keys, err := r.st.Q.DeviceKeysOfApp(t.Context(), id); err != nil || len(keys) != 1 {
		t.Fatal("a stop ends keys", keys, err)
	}
	r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
	r.ended(r.restore(true).ID)
	if keys, err := r.st.Q.DeviceKeysOfApp(t.Context(), id); err != nil || len(keys) != 0 {
		t.Error("the app came back with its keys", keys, err)
	}
}
