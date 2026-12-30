package serverapps_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

func fileOf(name string) string {
	return strings.Replace(version("1"), "name: notes", "name: "+name, 1)
}

func (r *rig) install(name string) string {
	r.t.Helper()
	c := did[serverapps.ServerAppCheck](r.t)(r.m.PutDraft(r.t.Context(), name, serverapps.ServerAppFiles{Compose: fileOf(name)}, owner))
	if c.Plan == nil {
		r.t.Fatalf("no plan: %+v", c)
	}
	a := did[serverapps.ServerAppApplied](r.t)(r.m.Apply(r.t.Context(), name, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner))
	r.done(*a.Job, nil)
	return c.Plan.Hash
}

func (r *rig) done(j serverapps.ServerJob, err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
	if j = r.ended(j.ID); j.Status != serverapps.JobDone {
		r.t.Fatalf("%+v", j)
	}
}

func (r *rig) is(name string, state serverapps.State, code string) {
	r.t.Helper()
	var a serverapps.ServerApp
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		r.m.Look(r.t.Context())
		all := did[[]serverapps.ServerApp](r.t)(r.m.List(r.t.Context()))
		i := slices.IndexFunc(all, func(a serverapps.ServerApp) bool { return a.ID == name })
		if a = all[i]; a.State == state && a.Code == code {
			return
		}
	}
	r.t.Fatalf("%s is %s %q, want %s %q", name, a.State, a.Code, state, code)
}

func (r *rig) troubles() []serverapps.Notice {
	return slices.DeleteFunc(r.notices(), func(n serverapps.Notice) bool { return n.Kind != serverapps.NoticeTrouble })
}

func TestAPlanThatCannotBeReadCostsItsAppAlone(t *testing.T) {
	t.Parallel()
	r := started(t)
	for _, name := range []string{"notes", "wiki"} {
		r.install(name)
	}
	spoil := func() {
		t.Helper()
		if _, err := r.st.DB.ExecContext(t.Context(), `UPDATE server_app_plans SET plan = replace(plan, '"title"', '"later":1,"title"') WHERE app = 'notes'`); err != nil {
			t.Fatal(err)
		}
	}
	spoil()
	r.advance(time.Minute)
	r.is("notes", serverapps.Failing, serverapps.CodeUnreadable)
	r.is("wiki", serverapps.Running, "")
	if told := r.troubles(); len(told) != 1 || told[0].Code != serverapps.CodeUnreadable || told[0].App != "notes" {
		t.Errorf("%+v", told)
	}
	r.done(r.m.Restart(t.Context(), "wiki", owner))
	c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), "wiki", serverapps.ServerAppFiles{Compose: strings.Replace(fileOf("wiki"), "notes:1", "notes:2", 1)}, owner))
	r.done(*did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), "wiki", serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job, nil)
	_, err := r.m.Restart(t.Context(), "notes", owner)
	want(t, err, serverapps.ErrState)
	r.done(r.m.Stop(t.Context(), "notes", owner))
	r.is("notes", serverapps.Stopped, serverapps.CodeUnreadable)
	_, err = r.m.Start(t.Context(), "notes", owner)
	want(t, err, serverapps.ErrState)
	r.install("other")
	did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), "notes", serverapps.ServerAppFiles{Compose: fileOf("notes")}, owner))
	r.done(r.m.Start(t.Context(), "notes", owner))
	r.is("notes", serverapps.Running, "")
	spoil()
	c = did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), "notes", serverapps.ServerAppFiles{Compose: strings.Replace(fileOf("notes"), "notes:1", "notes:2", 1)}, owner))
	r.done(*did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), "notes", serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job, nil)
	r.is("notes", serverapps.Running, "")
	spoil()
	r.done(r.m.Remove(t.Context(), "notes", false, owner))
	r.is("notes", serverapps.Removed, serverapps.CodeUnreadable)
	if !r.box.HasData("notes") {
		t.Error("the data went")
	}
	r.done(r.m.Remove(t.Context(), "notes", true, owner))
	if r.box.HasData("notes") {
		t.Error("the data stayed")
	}
}

func TestAnAppThatEndedSaysWhatItWroteLast(t *testing.T) {
	t.Parallel()
	r := started(t)
	c := r.draft(version("1"))
	r.box.lines = []run.Line{{Service: "web", Text: "no config"}, {Service: "web", Text: strings.Repeat("x", 500)}}
	r.box.why = run.WhyEnded
	r.box.ill(c.Plan.Hash, run.ServiceState{State: run.Failing})
	began := r.clock()
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner))
	if j := r.ended(a.Job.ID); j.Code != serverapps.CodeEnded || r.clock().Sub(began) > 10*time.Second {
		t.Fatalf("%+v after %s", j, r.clock().Sub(began))
	}
	told := r.notices()
	if n := told[len(told)-1]; n.Code != serverapps.CodeEnded || len(n.Log) != 2 || n.Log[0] != "no config" || len(n.Log[1]) > 210 {
		t.Errorf("%+v", n)
	}
	r.is(app, serverapps.Failing, serverapps.CodeEnded)
}

func TestAppsWithoutRoomAreToldOnceAndComeBack(t *testing.T) {
	t.Parallel()
	r := started(t)
	hashes := []string{}
	for i := range 3 {
		hashes = append(hashes, r.install(fmt.Sprintf("app%d", i)))
	}
	r.advance(time.Minute)
	r.box.why = run.WhyRoom
	r.box.mu.Lock()
	for _, h := range hashes {
		r.box.sick[h] = run.ServiceState{State: run.Failing}
	}
	r.box.mu.Unlock()
	r.is("app2", serverapps.Failing, serverapps.CodeMemory)
	told := r.troubles()
	n := 0
	for _, x := range told {
		n += max(1, len(x.Apps))
	}
	if n != 3 || len(told) == 3 {
		t.Fatalf("%+v", told)
	}
	r.room = serverapps.ServerAppRoom{Memory: 256 << 20, Disk: 1 << 40}
	c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), "fits", serverapps.ServerAppFiles{Compose: fileOf("fits")}, owner))
	if c.Room.Memory != 256<<20 {
		t.Errorf("apps that do not run take room: %+v", c.Room)
	}
	for _, h := range hashes {
		r.box.ill(h, run.ServiceState{State: run.Starting})
	}
	r.is("app0", serverapps.Starting, "")
	for _, h := range hashes {
		r.box.well(h)
	}
	r.is("app0", serverapps.Running, "")
}

func TestTheFirstReasonStays(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.done(r.m.Stop(t.Context(), app, owner))
	r.box.fail("start", run.ErrDisk)
	j := did[serverapps.ServerJob](t)(r.m.Start(t.Context(), app, owner))
	if j = r.ended(j.ID); j.Code != serverapps.CodeDisk {
		t.Fatalf("%+v", j)
	}
	r.advance(time.Minute)
	for range 3 {
		r.m.Look(t.Context())
	}
	r.is(app, serverapps.Failing, serverapps.CodeDisk)
}

func TestWhatTheOwnerDecidesIsHeard(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.draft(version("2"))
	did[serverapps.ServerAppDetail](t)(r.m.RefuseDraft(t.Context(), app, owner))
	r.done(r.m.Restart(t.Context(), app, agent))
	r.done(r.m.Remove(t.Context(), app, false, owner))
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Equal(r.decided, []string{app, app, app}) {
		t.Errorf("%q", r.decided)
	}
}

func TestAppsOfAServerThatCameBackStartAgain(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	row := r.row()
	turnedOff := func() {
		t.Helper()
		if err := r.box.Stop(t.Context(), app, row.Placement); err != nil {
			t.Fatal(err)
		}
		r.advance(time.Minute)
	}
	turnedOff()
	r.m.Returned(row.Machine)
	r.m.Look(t.Context())
	if j := r.good(r.job().ID); j.Kind != serverapps.Restart {
		t.Fatalf("%+v", j)
	}
	r.until("the app runs again", func() bool {
		s := r.onMachine()
		return s != nil && s.State == run.Healthy && r.listed() == serverapps.Running
	})
	if n := r.notices(); len(n) != 0 {
		t.Errorf("the owner was told: %+v", n)
	}
	r.done(r.m.Stop(t.Context(), app, owner))
	r.advance(time.Minute)
	r.m.Returned(row.Machine)
	r.m.Look(t.Context())
	if s := r.onMachine(); s.State != run.Stopped || r.job().Kind != serverapps.Stop {
		t.Errorf("an app its owner stopped: %+v %+v", s, r.job())
	}
}
