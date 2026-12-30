package serverapps_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	home  = "m_aaaaaaaaaaaaaaaa"
	attic = "m_bbbbbbbbbbbbbbbb"
)

// withAttic is a server with a second machine.
func withAttic(t *testing.T) (*rig, *machine) {
	t.Helper()
	r := newRig(t)
	far := &machine{Fake: runtest.NewFake(r.clock), sick: map[string]run.ServiceState{}, fails: map[string]error{}}
	r.far = serverappstest.Runtimes{attic: far}
	r.room = serverapps.ServerAppRoom{Memory: 4 << 30, Disk: 50 << 30}
	for i, id := range []string{home, attic} {
		if err := r.st.Q.MachineAdd(t.Context(), db.MachineAddParams{ID: id, Name: id, PublicKey: id, Address: "10.77.0." + string(rune('1'+i)), Now: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.st.Q.MachineSelfPut(t.Context(), db.MachineSelfPutParams{Machine: home, KeySecret: "key"}); err != nil {
		t.Fatal(err)
	}
	r.list = []machines.AppMachine{{ID: home, Name: "Home", Main: true, State: machines.Works}, {ID: attic, Name: "Attic", State: machines.Works}}
	r.server()
	r.serve()
	return r, far
}

func (r *rig) put(name, compose, on string) (serverapps.ServerAppCheck, error) {
	r.t.Helper()
	c, err := r.m.PutDraft(r.t.Context(), name, serverapps.ServerAppFiles{Compose: strings.Replace(compose, "name: notes", "name: "+name, 1)}, owner)
	if err != nil || c.Plan == nil {
		return c, errors.Join(err, errors.New("no plan"))
	}
	a, err := r.m.Apply(r.t.Context(), name, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Machine: on}, owner)
	if err == nil {
		if j := r.ended(a.Job.ID); j.Status != serverapps.JobDone {
			r.t.Fatalf("%+v", j)
		}
	}
	return c, err
}

func codes(p serverapps.ServerAppPlace) (out []machines.ProblemCode) {
	for _, x := range p.Problems {
		out = append(out, x.Code)
	}
	return out
}

func TestTheOwnerChoosesTheMachineOfANewApp(t *testing.T) {
	t.Parallel()
	r, far := withAttic(t)
	c, err := r.put(app, version("1"), attic)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Places) != 2 || !c.Places[0].Main || c.Places[1].Name != "Attic" || len(c.Places[1].Problems) != 0 {
		t.Fatalf("%+v", c.Places)
	}
	if !far.HasData(app) || r.box.HasData(app) || r.row().Machine != attic {
		t.Fatal("it is on the wrong machine")
	}
	got := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), app))
	if got.Machine != attic || got.Server != "Attic" || got.State != serverapps.Running {
		t.Fatalf("%+v", got.ServerApp)
	}
	if u := did[[]machines.Use](t)(r.m.Uses(t.Context(), attic)); !slices.Equal(u, []machines.Use{{Kind: machines.UseApp, ID: app, Title: app}}) {
		t.Fatalf("%+v", u)
	}
	if u := did[[]machines.Use](t)(r.m.Uses(t.Context(), home)); len(u) != 0 {
		t.Fatalf("%+v", u)
	}
	if n, err := r.st.Q.MachineLeave(t.Context(), attic); err != nil || n != 0 {
		t.Fatal("a machine leaves with an app on it", err)
	}
	c = r.draft(version("2"))
	if len(c.Places) != 0 {
		t.Fatalf("an app that has data can go elsewhere: %+v", c.Places)
	}
	if _, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Machine: home}, owner); !errors.Is(err, serverapps.ErrState) {
		t.Fatal(err)
	}
	if _, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Machine: attic}, agent); !errors.Is(err, serverapps.ErrYes) {
		t.Fatal(err)
	}
}

func TestWhatSpeaksAgainstAMachine(t *testing.T) {
	t.Parallel()
	r, _ := withAttic(t)
	c := r.draft(version("1"))
	try := func(id string) error {
		_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Machine: id}, owner)
		return err
	}
	for state, code := range map[machines.State]machines.ProblemCode{machines.Away: "away", machines.Outdated: "outdated", machines.Leaving: "leaving"} {
		r.list[1].State = state
		if got := codes(r.draft(version("1")).Places[1]); !slices.Equal(got, []machines.ProblemCode{code}) {
			t.Errorf("%s: %v", state, got)
		}
		if err := try(attic); !errors.Is(err, serverapps.ErrFit) {
			t.Errorf("%s: %v", state, err)
		}
	}
	r.list[1].State = machines.Works
	for _, x := range []struct {
		room serverapps.ServerAppRoom
		code machines.ProblemCode
	}{
		{serverapps.ServerAppRoom{}, "engine"}, {serverapps.ServerAppRoom{Memory: 1 << 20, Disk: 50 << 30}, "memory"}, {serverapps.ServerAppRoom{Memory: 4 << 30, Disk: 1 << 30}, "disk"},
	} {
		r.room = x.room
		if got := codes(r.draft(version("1")).Places[1]); !slices.Equal(got, []machines.ProblemCode{x.code}) {
			t.Errorf("%s: %v", x.code, got)
		}
		if err := try(attic); !errors.Is(err, serverapps.ErrFit) {
			t.Errorf("%s: %v", x.code, err)
		}
	}
	r.room = serverapps.ServerAppRoom{Memory: 4 << 30, Disk: 50 << 30}
	if err := try("m_cccccccccccccccc"); !errors.Is(err, serverapps.ErrFit) {
		t.Error(err)
	}
	if n, err := r.st.Q.MachineLeave(t.Context(), attic); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if err := try(attic); !errors.Is(err, serverapps.ErrFit) {
		t.Error("an app goes to a machine that leaves:", err)
	}
	if r.row().Machine != "" || r.row().State != string(serverapps.Draft) {
		t.Errorf("%+v", r.row())
	}
}

// sharing is an app that uses the shared folder Media.
func sharing() string {
	return strings.NewReplacer("    deploy:", "    volumes: ['media:/media']\n    deploy:", "x-popcan:\n  version", "volumes:\n  media: {x-popcan: {folder: Media}}\nx-popcan:\n  version").Replace(version("1"))
}

func TestAppsShareOnlyOnOneMachine(t *testing.T) {
	t.Parallel()
	r, _ := withAttic(t)
	shares := sharing()
	if c := did[serverapps.ServerAppCheck](t)(r.m.Check(t.Context(), "", serverapps.ServerAppFiles{Compose: shares}, owner)); c.Plan == nil || len(c.Plan.Wishes) == 0 {
		t.Fatalf("the file shares nothing: %+v", c.Lines)
	}
	if _, err := r.put(app, shares, attic); err != nil {
		t.Fatal(err)
	}
	c, err := r.put("photos", shares, home)
	if !errors.Is(err, serverapps.ErrFit) || !slices.Equal(codes(c.Places[0]), []machines.ProblemCode{"shared"}) || c.Places[0].Problems[0].Subject != "Media" || len(c.Places[1].Problems) != 0 {
		t.Fatalf("%v %+v", err, c.Places)
	}
	reads := version("1") + "  connect: [{from: web, app: notes, service: web}]\n"
	c, err = r.put("reader", reads, "")
	if !errors.Is(err, serverapps.ErrFit) || !slices.Equal(codes(c.Places[0]), []machines.ProblemCode{"connected"}) || c.Places[0].Problems[0].Subject != app {
		t.Fatalf("%v %+v", err, c.Places)
	}
	if _, err := r.put("reader", version("1"), home); err != nil {
		t.Fatal(err)
	}
	c = did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), "reader", serverapps.ServerAppFiles{Compose: strings.Replace(reads, "name: notes", "name: reader", 1)}, owner))
	if c.Plan != nil || !slices.ContainsFunc(c.Lines, func(l spec.Line) bool {
		return l.Code == spec.Elsewhere && l.Answer == spec.Refused && l.Detail == app
	}) {
		t.Fatalf("%+v", c.Lines)
	}
}

func TestAnInstallationThatGoesBackLeavesNothingOnTheMachine(t *testing.T) {
	t.Parallel()
	r, far := withAttic(t)
	far.fail("start", run.ErrFolder)
	c := r.draft(version("1"))
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Machine: attic}, owner))
	if j := r.ended(a.Job.ID); j.Status != serverapps.JobBack {
		t.Fatalf("%+v", j)
	}
	if far.HasData(app) || r.row().Machine != "" || r.row().State != string(serverapps.Draft) {
		t.Fatalf("%v %+v", far.HasData(app), r.row())
	}
	if _, err := r.put(app, version("1"), home); err != nil || !r.box.HasData(app) {
		t.Fatal(err)
	}
}

// forgets removes the second machine as lost.
func (r *rig) forgets(id string) {
	r.t.Helper()
	if _, err := r.st.Q.MachineRemove(r.t.Context(), db.MachineRemoveParams{RemovedAt: 5, ID: id}); err != nil {
		r.t.Fatal(err)
	}
	r.server()
	r.far[id] = nil
	r.list = r.list[:1]
	r.server()
	r.serve()
}

// TestALookFromBeforeTheRemovalDoesNotUndoIt has an app of a lost machine removed while a look goes on that read it before.
func TestALookFromBeforeTheRemovalDoesNotUndoIt(t *testing.T) {
	t.Parallel()
	r, _ := withAttic(t)
	if _, err := r.put(app, version("1"), attic); err != nil {
		t.Fatal(err)
	}
	before := r.row()
	r.forgets(attic)
	r.until("the app is lost", func() bool { return r.row().Code == serverapps.CodeLost })
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	if err := r.m.MarkLost(t.Context(), before); err != nil {
		t.Fatal(err)
	}
	if row := r.row(); row.State != string(serverapps.Removed) || len(r.notices()) != 1 {
		t.Errorf("%+v %+v", row, r.notices())
	}
}

func TestAnAppOfALostMachineComesBackOnAnother(t *testing.T) {
	t.Parallel()
	r, _ := withAttic(t)
	if _, err := r.put(app, version("1"), attic); err != nil {
		t.Fatal(err)
	}
	r.forgets(attic)
	r.until("the app is lost", func() bool {
		row := r.row()
		return row.State == string(serverapps.Failing) && row.Code == serverapps.CodeLost
	})
	if n := r.notices(); len(n) != 1 || n[0].Code != serverapps.CodeLost {
		t.Fatalf("%+v", n)
	}
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	d := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), app))
	if d.Code != serverapps.CodeNoData {
		t.Errorf("%+v", d.ServerApp)
	}
	if _, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: d.Draft.Hash, Yes: true, Again: true}, owner); !errors.Is(err, serverapps.ErrNoData) || r.box.HasData(app) {
		t.Fatal("an app whose data is gone would start empty", err)
	}
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.StartEmpty(t.Context(), app, owner)).ID); j.Status != serverapps.JobDone || r.row().Machine != "" || !r.box.HasData(app) {
		t.Fatalf("%+v %+v", j, r.row())
	}
}

func TestAppsOfALostMachineThatShareComeBackInAnyOrder(t *testing.T) {
	t.Parallel()
	names := []string{"films", "music", "photos"}
	for _, removed := range []bool{false, true} {
		r, far := withAttic(t)
		ids := map[string]string{}
		for _, name := range names {
			if _, err := r.put(name, sharing(), attic); err != nil {
				t.Fatal(err)
			}
			far.Write(name, name)
			r.ended(did[serverapps.ServerJob](t)(r.m.Copy(t.Context(), name, owner)).ID)
			ids[name] = did[serverapps.ServerAppCopies](t)(r.m.Copies(t.Context(), name)).Copies[0].ID
		}
		r.box.ShareBackups(far.Fake)
		r.forgets(attic)
		for _, name := range []string{"music", "photos", "films"} {
			if removed {
				r.good(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), name, false, owner)).ID)
			}
			r.good(did[serverapps.ServerJob](t)(r.m.Restore(t.Context(), name, serverapps.ServerAppRestore{Copy: ids[name]}, owner)).ID)
			d := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), name))
			if d.Machine != "" || d.State != serverapps.Running || r.box.Text(name) != name || !slices.Equal(d.Shared, []string{"Media"}) {
				t.Errorf("%s: %+v %q", name, d.ServerApp, r.box.Text(name))
			}
		}
	}
}

func TestAnInstallationThatBeganNothingEndsWithoutItsMachine(t *testing.T) {
	t.Parallel()
	r, far := withAttic(t)
	far.Away(true)
	c := r.draft(version("1"))
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Machine: attic}, owner))
	if j := r.ended(a.Job.ID); j.Status != serverapps.JobBack || j.Code != serverapps.CodeAway || r.row().Machine != "" || r.row().State != string(serverapps.Draft) {
		t.Fatalf("%+v %+v", j, r.row())
	}
	if _, err := r.put(app, version("1"), home); err != nil || !r.box.HasData(app) {
		t.Fatal(err)
	}
}

func TestAnOrderWaitsForAMachineThatJustJoined(t *testing.T) {
	t.Parallel()
	for name, order := range map[string]func(r *rig) error{
		"install": func(r *rig) error {
			c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), "other", serverapps.ServerAppFiles{Compose: strings.Replace(version("1"), "name: notes", "name: other", 1)}, owner))
			_, err := r.m.Apply(t.Context(), "other", serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Machine: attic}, owner)
			return err
		},
		"move": func(r *rig) error {
			_, err := r.m.Move(t.Context(), app, serverapps.ServerAppMove{Machine: attic}, owner)
			return err
		},
	} {
		r, _ := withAttic(t)
		room, asked := r.room, []string{}
		r.readies = func(_ context.Context, id string) error {
			asked, r.room, r.list[1].Starting = append(asked, id), room, false
			return nil
		}
		r.server()
		r.serve()
		r.installed(version("1"))
		r.room, r.list[1].Starting = serverapps.ServerAppRoom{}, true
		if err := order(r); err != nil || !slices.Equal(asked, []string{attic}) {
			t.Errorf("%s: %v %v", name, err, asked)
		}
	}
}
