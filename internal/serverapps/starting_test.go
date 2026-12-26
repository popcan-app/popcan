package serverapps_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func (r *rig) listed() serverapps.State {
	r.t.Helper()
	return did[[]serverapps.ServerApp](r.t)(r.m.List(r.t.Context()))[0].State
}

func named(name string) string {
	return strings.Replace(version("1"), "name: notes", "name: "+name, 1)
}

func TestAnAppRunsWhenItsPagesAnswer(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.advance(time.Minute)
	r.server()
	if s := r.listed(); s != serverapps.Starting {
		t.Fatal("before anybody looked:", s)
	}
	r.advance(time.Minute)
	r.box.ill(r.row().Plan, run.ServiceState{State: run.Starting})
	if soon := r.m.Look(t.Context()); !soon || r.listed() != serverapps.Starting || r.row().State != string(serverapps.Starting) {
		t.Fatal("a service begins:", soon, r.listed())
	}
	r.box.well(r.row().Plan)
	if soon := r.m.Look(t.Context()); soon || r.listed() != serverapps.Running || len(r.notices()) != 0 {
		t.Fatal(soon, r.listed(), r.notices())
	}
	r.box.Away(true)
	if soon := r.m.Look(t.Context()); !soon || r.listed() != serverapps.Starting {
		t.Fatal("the engine begins:", soon, r.listed())
	}
	r.box.Away(false)
	r.box.ill(r.row().Plan, run.ServiceState{State: run.Starting})
	r.m.Look(t.Context())
	r.serve()
	r.box.fail("start", errors.New("no"))
	r.ended(order((*serverapps.Manager).Restart)(r).ID)
	r.box.fail("start", nil)
	r.box.well(r.row().Plan)
	r.ended(order((*serverapps.Manager).Start)(r).ID)
	r.sound()
}

func TestAnAppThatIsStillStartingCanBeStopped(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.advance(time.Minute)
	r.box.ill(r.row().Plan, run.ServiceState{State: run.Starting})
	r.m.Look(t.Context())
	r.ended(order((*serverapps.Manager).Stop)(r).ID)
	r.sound()
}

func TestAJobThatWaitsForHealthHoldsUpNobody(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.server()
	plans, jobs := []string{}, []string{}
	for _, name := range []string{"a", "b", "c"} {
		c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), name, serverapps.ServerAppFiles{Compose: named(name)}, owner))
		plans = append(plans, c.Plan.Hash)
	}
	r.box.ill(plans[0], run.ServiceState{State: run.Starting})
	r.box.ill(plans[1], run.ServiceState{State: run.Starting})
	hold := make(chan struct{})
	r.m.Wait(func(ctx context.Context, _ time.Duration) error {
		select {
		case <-hold:
		case <-ctx.Done():
		}
		return ctx.Err()
	})
	r.serve()
	apply := func(i int) {
		a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), string(rune('a'+i)), serverapps.ServerAppApply{Plan: plans[i]}, owner))
		jobs = append(jobs, a.Job.ID)
	}
	apply(0)
	apply(1)
	r.until("two jobs that wait", func() bool {
		return !slices.ContainsFunc(jobs, func(id string) bool {
			return did[serverapps.ServerJob](t)(r.m.Job(t.Context(), id)).Step != serverapps.StepStart
		})
	})
	apply(2)
	if j := r.ended(jobs[2]); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.box.well(plans[0])
	r.box.well(plans[1])
	close(hold)
	r.ended(jobs[0])
	r.ended(jobs[1])
}

func TestAPartThatEndsForWantOfMemoryEndsTheWaitingSoon(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.server()
	c := r.draft(version("1"))
	r.box.ill(c.Plan.Hash, run.ServiceState{State: run.Starting, Memory: true})
	r.serve()
	began := r.clock()
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner))
	if j := r.ended(a.Job.ID); j.Status != serverapps.JobFailed || j.Code != serverapps.CodeLimit || r.clock().Sub(began) > 2*time.Minute {
		t.Fatalf("%+v after %s", j, r.clock().Sub(began))
	}
}

func TestADraftIsRefusedAndTheRunningFileComesBack(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.draft(version("1"))
	_, err := r.m.RefuseDraft(t.Context(), app, owner)
	want(t, err, serverapps.ErrState)
	r.installed(version("1"))
	runs := r.row().Plan
	c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: outside("2")}, agent))
	if a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash}, agent)); !a.Asks || !r.get().Asks {
		t.Fatalf("%+v", a)
	}
	_, err = r.m.RefuseDraft(t.Context(), app, agent)
	want(t, err, serverapps.ErrYes)
	d := did[serverapps.ServerAppDetail](t)(r.m.RefuseDraft(t.Context(), app, owner))
	if d.Asks || d.Draft != nil || d.Plan != runs || d.Files.Compose != version("1") {
		t.Fatalf("%+v", d)
	}
	_, err = r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)
	want(t, err, serverapps.ErrChanged)
	did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: "name: notes\nservices: {web: {}}\n"}, owner))
	if d := did[serverapps.ServerAppDetail](t)(r.m.RefuseDraft(t.Context(), app, owner)); d.Files.Compose != version("1") {
		t.Fatalf("a file without a plan stayed: %+v", d.Files)
	}
	r.installed(version("3"))
	r.sound()
}

func TestNobodyButTheOwnerAsksRegistriesWithoutEnd(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.server()
	check := func(by serverapps.By) error {
		_, err := r.m.Check(t.Context(), "", serverapps.ServerAppFiles{Compose: version("1")}, by)
		return err
	}
	r.digests.Away(true)
	for range serverapps.MaxChecksAnHour {
		want(t, check(agent), serverapps.ErrUnavailable)
	}
	r.digests.Away(false)
	want(t, check(agent), serverapps.ErrOften)
	want(t, check(owner), nil)
	r.advance(time.Hour)
	want(t, check(agent), nil)
}

func TestFilesWithoutAPlanGetOneAtTheNextStart(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.server()
	r.draft(version("1"))
	did[string](t)(r.files.Put(t.Context(), app, serverapps.ServerAppFiles{Compose: version("2")}, agent))
	did[string](t)(r.files.Put(t.Context(), "alone", serverapps.ServerAppFiles{Compose: named("alone")}, agent))
	r.server()
	r.serve()
	r.until("both plans", func() bool {
		for name, tree := range map[string]string{app: "3", "alone": "2"} {
			p, err := r.st.Q.ServerAppPlanNewest(t.Context(), name)
			if err != nil || p.Tree != tree {
				return false
			}
		}
		return true
	})
}

func TestAConnectionStaysOnItsMachine(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	file := named("reader") + "  connect: [{from: web, app: notes, service: web}]\n"
	codes := func() (n int) {
		c := did[serverapps.ServerAppCheck](t)(r.m.Check(t.Context(), "", serverapps.ServerAppFiles{Compose: file}, owner))
		for _, l := range c.Lines {
			if l.Code == spec.NotThere {
				n++
			}
		}
		return n
	}
	if codes() != 0 {
		t.Fatal("the app beside it is not there")
	}
	if _, err := r.st.DB.ExecContext(t.Context(), "UPDATE server_apps SET machine = 'other' WHERE id = 'notes'"); err != nil {
		t.Fatal(err)
	}
	if codes() != 1 {
		t.Fatal("an app of another machine is said to be there")
	}
}
