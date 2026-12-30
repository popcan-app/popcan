package serverapps_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

// restored is an app of a backup on another server: its row says that it is off, and the machine has nothing of it.
func restored(t *testing.T) *rig {
	t.Helper()
	r := started(t)
	restores(r)
	r.ended(did[serverapps.ServerJob](t)(r.m.Stop(t.Context(), app, owner)).ID)
	if err := r.box.Erase(t.Context()); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) nothing(when string) {
	r.t.Helper()
	if r.box.HasData(app) || r.onMachine() != nil {
		r.t.Fatalf("%s: the app began empty: %+v", when, r.onMachine())
	}
}

func TestAnAppWithoutItsDataIsNeverStartedEmpty(t *testing.T) {
	t.Parallel()
	r := restored(t)
	ctx := t.Context()
	draft := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(ctx, app, serverapps.ServerAppFiles{Compose: keeping("3")}, owner)).Plan.Hash
	for name, f := range map[string]func() error{
		"start":        func() error { _, err := r.m.Start(ctx, app, owner); return err },
		"agent":        func() error { _, err := r.m.Start(ctx, app, agent); return err },
		"copy":         func() error { _, err := r.m.Copy(ctx, app, owner); return err },
		"planned copy": func() error { _, err := r.m.CopyByPlan(ctx, app); return err },
		"move": func() error {
			_, err := r.m.Move(ctx, app, serverapps.ServerAppMove{Machine: attic}, owner)
			return err
		},
		"update": func() error {
			_, err := r.m.Apply(ctx, app, serverapps.ServerAppApply{Plan: draft, Yes: true}, owner)
			return err
		},
	} {
		if err := f(); !errors.Is(err, serverapps.ErrNoData) {
			t.Errorf("%s: %v", name, err)
		}
	}
	r.nothing("an order")
	r.advance(time.Minute)
	r.m.Look(ctx)
	if d := r.get(); d.State != serverapps.Stopped || d.Code != serverapps.CodeNoData {
		t.Errorf("%s %s", d.State, d.Code)
	}
	if _, err := r.st.Q.ServerAppStateSet(ctx, db.ServerAppStateSetParams{State: string(serverapps.Failing), ID: app}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.Restart(ctx, app, owner); !errors.Is(err, serverapps.ErrNoData) {
		t.Error("restart:", err)
	}
	if j := r.ended(r.restore(false).ID); j.Status != serverapps.JobDone || r.box.Text(app) != "then" {
		t.Errorf("%+v %q", j, r.box.Text(app))
	}
	r.sound()
	if d := r.get(); d.Code != "" {
		t.Error(d.Code)
	}
}

// A machine that did not answer at the order, or an order from before a stop of the server, is met by the job itself.
func TestAJobFindsThatTheDataIsMissing(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		was  serverapps.State
		data string
		kind serverapps.JobKind
	}{
		"start":   {serverapps.Stopped, "", serverapps.Start},
		"restart": {serverapps.Failing, "", serverapps.Restart},
		"copy":    {serverapps.Stopped, `,"copy":{"trigger":"manual"}`, serverapps.Copy},
		"change":  {serverapps.Stopped, "", serverapps.Change},
	} {
		r := restored(t)
		r.stop()
		row := r.row()
		if err := r.st.Q.ServerJobCreate(t.Context(), db.ServerJobCreateParams{
			ID: "sjob_aaaaaaaaaaaaaaaa", Thing: "app:" + app, Kind: string(x.kind), Step: string(serverapps.Steps[x.kind][0]), Actor: "owner", StartedAt: r.clock().Unix() + 1,
			Data: `{"plan":"` + row.Plan + `","old":"` + row.Plan + `","placement":1,"was":"` + string(x.was) + `"` + x.data + `}`,
		}); err != nil {
			t.Fatal(err)
		}
		r.server()
		r.serve()
		if j := r.ended("sjob_aaaaaaaaaaaaaaaa"); j.Status != serverapps.JobFailed || j.Code != serverapps.CodeNoData {
			t.Errorf("%s: %+v", name, j)
		}
		r.nothing(name)
		if row := r.row(); row.State != string(serverapps.Stopped) || row.Wanted != 0 {
			t.Errorf("%s: %+v", name, row)
		}
	}
}

func TestTheOwnerMayStartAnAppWithoutItsData(t *testing.T) {
	t.Parallel()
	r := restored(t)
	ctx := t.Context()
	if _, err := r.m.StartEmpty(ctx, app, agent); !errors.Is(err, serverapps.ErrYes) {
		t.Error("an agent:", err)
	}
	j := r.ended(did[serverapps.ServerJob](t)(r.m.StartEmpty(ctx, app, owner)).ID)
	r.sound()
	if j.Status != serverapps.JobDone || r.row().State != string(serverapps.Running) || !slices.Equal(r.emptied, []string{app}) || len(r.copies()) == 0 {
		t.Errorf("%+v %+v %v", j, r.row(), r.emptied)
	}
	if _, err := r.m.StartEmpty(ctx, app, owner); !errors.Is(err, serverapps.ErrState) {
		t.Error("an app with its data:", err)
	}
}

func TestARemovedAppOfAnotherServerWaitsForItsCopy(t *testing.T) {
	t.Parallel()
	for _, empty := range []bool{false, true} {
		r := started(t)
		restores(r)
		r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
		if err := r.box.Erase(t.Context()); err != nil {
			t.Fatal(err)
		}
		r.box.Write(app, "")
		r.waits = true
		if d := r.get(); d.State != serverapps.Removed || d.Code != serverapps.CodeNoData {
			t.Errorf("%s %s", d.State, d.Code)
		}
		if _, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: r.row().Plan, Again: true}, owner); !errors.Is(err, serverapps.ErrNoData) {
			t.Error(err)
		}
		want, begin := "then", func() (serverapps.ServerJob, error) {
			return r.m.Restore(t.Context(), app, serverapps.ServerAppRestore{Copy: byHand(r.copies()).ID}, owner)
		}
		if empty {
			want, begin = "", func() (serverapps.ServerJob, error) { return r.m.StartEmpty(t.Context(), app, owner) }
		}
		j := r.ended(did[serverapps.ServerJob](t)(begin()).ID)
		r.sound()
		if j.Status != serverapps.JobDone || r.box.Text(app) != want || (len(r.emptied) == 1) != empty {
			t.Errorf("%+v %q %v", j, r.box.Text(app), r.emptied)
		}
	}
}

// Nobody knows yet that a copy exists, as before the first place of the backups was read.
func TestARemovedAppIsNotBroughtBackEmptyBeforeItsCopyIsKnown(t *testing.T) {
	t.Parallel()
	for _, lost := range []bool{true, false} {
		r := started(t)
		restores(r)
		r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
		if lost {
			if err := r.box.Erase(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		got, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: r.row().Plan, Again: true}, owner)
		if lost {
			if !errors.Is(err, serverapps.ErrNoData) {
				t.Error(err)
			}
			r.nothing("an order")
			j := r.ended(did[serverapps.ServerJob](t)(r.m.StartEmpty(t.Context(), app, owner)).ID)
			if j.Status != serverapps.JobDone {
				t.Errorf("%+v", j)
			}
			continue
		}
		if err != nil || r.ended(got.Job.ID).Status != serverapps.JobDone {
			t.Error("an app whose data lies here:", err)
		}
	}
}

func TestAnAppWhoseImageHasOneMorePlaceStartsAgain(t *testing.T) {
	t.Parallel()
	r := started(t)
	restores(r)
	r.box.Adds(app)
	if _, err := r.st.Q.ServerAppStateSet(t.Context(), db.ServerAppStateSetParams{State: string(serverapps.Failing), ID: app}); err != nil {
		t.Fatal(err)
	}
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.Start(t.Context(), app, owner)).ID); j.Status != serverapps.JobDone {
		t.Errorf("%+v", j)
	}
	r.sound()
}

func TestDataThatVanishedIsToldAndDataOfABackupIsNot(t *testing.T) {
	t.Parallel()
	r := started(t)
	restores(r)
	if err := r.box.Erase(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.advance(time.Minute)
	r.m.Look(t.Context())
	if n := r.notices(); len(n) != 1 || n[0].Code != serverapps.CodeNoData || r.row().State != string(serverapps.Failing) {
		t.Errorf("%+v %+v", n, r.row())
	}
	r = restored(t)
	r.advance(time.Minute)
	r.m.Look(t.Context())
	if n := r.notices(); len(n) != 0 || r.row().Code != serverapps.CodeNoData {
		t.Errorf("%+v %+v", n, r.row())
	}
}

func TestBringingBackAnAppThatIsWorkedOnWaits(t *testing.T) {
	t.Parallel()
	r := restored(t)
	id := byHand(r.copies()).ID
	r.box.slow = make(chan struct{})
	j := did[serverapps.ServerJob](t)(r.m.BringBack(t.Context(), app, id))
	r.until("its download", func() bool { return r.box.downloads() == 1 })
	if _, err := r.m.BringBack(t.Context(), app, id); !errors.Is(err, serverapps.ErrBusy) {
		t.Error(err)
	}
	close(r.box.slow)
	r.ended(j.ID)
	if _, err := r.m.BringBack(t.Context(), app, id); !errors.Is(err, serverapps.ErrThere) || r.onMachine().State != run.Healthy {
		t.Error(err)
	}
}

func TestAnAppWhoseFileNamesNoFolderIsNotStartedEmptyEither(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.ended(did[serverapps.ServerJob](t)(r.m.Stop(t.Context(), app, owner)).ID)
	if err := r.box.Erase(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.Start(t.Context(), app, owner); !errors.Is(err, serverapps.ErrNoData) {
		t.Error(err)
	}
	r.nothing("a start")
}

func TestEveryAppWithoutItsDataComesBackAtOnce(t *testing.T) {
	t.Parallel()
	r := restored(t)
	ctx := t.Context()
	r.advance(time.Minute)
	r.m.Look(ctx)
	asked := []string{}
	var bad error
	r.returns = func(ctx context.Context, name string) error {
		if asked = append(asked, name); bad != nil {
			return bad
		}
		_, err := r.m.BringBack(ctx, name, byHand(r.copies()).ID)
		return err
	}
	bad = machines.ErrStore
	if _, err := r.m.BringAll(ctx); !errors.Is(err, machines.ErrStore) {
		t.Error(err)
	}
	bad, r.held = nil, true
	if _, err := r.m.BringAll(ctx); err != nil || len(asked) != 1 {
		t.Error("an app nobody decided about:", asked, err)
	}
	r.held = false
	all, err := r.m.BringAll(ctx)
	if err != nil || len(all) != 1 || all[0].Job == nil || !slices.Equal(asked, []string{app, app}) {
		t.Fatalf("%+v %v %v", all, asked, err)
	}
	if j := r.ended(all[0].Job.ID); j.Status != serverapps.JobDone || r.box.Text(app) != "then" {
		t.Errorf("%+v %q", j, r.box.Text(app))
	}
	if _, err := r.m.BringAll(ctx); err != nil || len(asked) != 2 {
		t.Error("an app that is here was asked for:", asked, err)
	}
}
