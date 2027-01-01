package serverapps_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const notesSource = "example.org/notes"

var (
	updateScenes = []scene{
		{serverapps.Update, func(r *rig) { r.offered() }, func(r *rig) serverapps.ServerJob { return r.update() }},
		{serverapps.Downgrade, func(r *rig) {
			r.offered()
			if j := r.ended(r.update().ID); j.Status != serverapps.JobDone {
				r.t.Fatalf("%+v", j)
			}
		}, func(r *rig) serverapps.ServerJob {
			return did[serverapps.ServerJob](r.t)(r.m.GoBack(r.t.Context(), app, owner))
		}},
	}
	updatesNotBuilt = map[serverapps.JobKind]func(r *rig) (serverapps.ServerJob, error){}
)

// again is a new server that has what an update stands on.
func (r *rig) again(tags ...string) {
	r.t.Helper()
	if r.saver == nil {
		r.saver = &serverappstest.Copier{}
	}
	r.tags = serverappstest.Tags{notesSource: tags}
	r.server()
	r.serve()
}

// offered is an app of version 1 with data, and a version 2 that was found and changes the data when it starts.
func (r *rig) offered() serverapps.ServerAppVersions {
	r.t.Helper()
	r.again("1", "2")
	r.installed(version("1"))
	r.box.Write(app, "old")
	v := did[serverapps.ServerAppVersions](r.t)(r.m.LookForVersions(r.t.Context(), app, owner))
	if v.Plan == nil {
		r.t.Fatalf("nothing newer: %+v", v)
	}
	r.box.mu.Lock()
	r.box.leaves = map[string]string{v.Plan.Hash: "migrated"}
	r.box.mu.Unlock()
	return v
}

func (r *rig) versions() serverapps.ServerAppVersions {
	r.t.Helper()
	return did[serverapps.ServerAppVersions](r.t)(r.m.Versions(r.t.Context(), app))
}

func (r *rig) update() serverapps.ServerJob {
	r.t.Helper()
	return did[serverapps.ServerJob](r.t)(r.m.Update(r.t.Context(), app, serverapps.ServerAppUpdate{Plan: r.versions().Plan.Hash}, owner))
}

func TestAnUpdateAndItsWayBack(t *testing.T) {
	t.Parallel()
	r, ctx := started(t), t.Context()
	v := r.offered()
	was := r.row()
	if x := v.Versions[0]; x.Kind != serverapps.UpdateBig || x.Tag != "2" || x.Digest == "" || x.Looked == 0 || !r.get().Newer || len(v.Plan.Changes) != 1 {
		t.Fatalf("%+v", v)
	}
	if d := r.get(); d.Draft != nil || d.Files.Compose != version("1") {
		t.Fatalf("looking changed the file: %+v", d)
	}
	job := r.ended(r.update().ID)
	r.sound()
	if job.Bytes == 0 || job.Total == 0 {
		t.Fatalf("what was copied is forgotten: %+v", job)
	}
	if job.Kind != serverapps.Update || job.Status != serverapps.JobDone || r.row().Plan != v.Plan.Hash || r.box.Text(app) != "migrated" {
		t.Fatalf("%+v %q", job, r.box.Text(app))
	}
	d := r.get()
	if d.Newer || d.Draft != nil || d.Files.Compose != version("2") || d.Back == nil || !d.Back.Loses || d.Back.Until-r.clock().Unix() > int64(serverapps.KeepsBack/time.Second) {
		t.Fatalf("%+v", d)
	}
	saves := r.saver.(*serverappstest.Copier).Saves()
	if len(saves) != 2 || saves[0].Mode != serverapps.CopyWarm || saves[1].Mode != serverapps.CopyCold || saves[1].Days != 7 || saves[1].ID == "" || saves[1].Plan != was.Plan || !slices.Equal(saves[1].Images, []string{notesSource + ":1"}) {
		t.Fatalf("%+v", saves)
	}

	// A month later the plan of before is still there, since the way back needs it.
	if _, err := r.st.DB.ExecContext(ctx, "UPDATE server_app_plans SET created_at = 1 WHERE hash = ?", was.Plan); err != nil {
		t.Fatal(err)
	}
	r.ended(order((*serverapps.Manager).Restart)(r).ID)
	r.installed(strings.Replace(version("2"), "256M", "300M", 1))
	job = r.ended(did[serverapps.ServerJob](t)(r.m.GoBack(ctx, app, owner)).ID)
	r.sound()
	if job.Status != serverapps.JobDone || r.row().Plan != was.Plan || r.box.Text(app) != "old" || len(r.box.Beside()) != 0 || len(r.ways()) != 0 {
		t.Fatalf("%+v %q %v %v", job, r.box.Text(app), r.box.Beside(), r.ways())
	}
	if d := r.get(); d.Draft != nil || d.Files.Compose != version("1") || d.Back != nil {
		t.Fatalf("%+v", d)
	}
	_, err := r.m.GoBack(ctx, app, owner)
	want(t, err, serverapps.ErrState)
}

func TestABrokenVersionEndsOnTheOldOneWithItsData(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name string
		set  func(r *rig)
		want serverapps.State
	}{
		{"an app that ran", func(*rig) {}, serverapps.Running},
		{"a stopped app", func(r *rig) { r.ended(order((*serverapps.Manager).Stop)(r).ID) }, serverapps.Stopped},
	} {
		for _, when := range []string{"never", "before", "during", "brought", "swapped", "after"} {
			t.Run(x.name+" "+when, func(t *testing.T) {
				t.Parallel()
				r := started(t)
				v := r.offered()
				x.set(r)
				was := r.row()
				r.box.ill(v.Plan.Hash, run.ServiceState{State: run.Failing, Exit: 1})
				var j serverapps.ServerJob
				if when == "never" {
					j = r.ended(r.update().ID)
				} else {
					j = r.cut("back", when, func(r *rig) serverapps.ServerJob { return r.update() })
				}
				r.sound()
				if j.Status != serverapps.JobBack || j.Code != serverapps.CodeEnded || r.row().Plan != was.Plan || r.row().State != string(x.want) {
					t.Fatalf("%+v %+v", j, r.row())
				}
				if r.box.Text(app) != "old" || len(r.box.Beside()) != 0 || len(r.ways()) != 0 {
					t.Fatalf("%q %v %v", r.box.Text(app), r.box.Beside(), r.ways())
				}
			})
		}
	}
}

func TestGoingBackThatFailsLeavesTheNewVersion(t *testing.T) {
	t.Parallel()
	for _, when := range []string{"never", "before", "during", "after"} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			r := started(t)
			updateScenes[1].set(r)
			was := r.row()
			r.box.ill(r.ways()[0].Plan, run.ServiceState{State: run.Failing, Exit: 1})
			var j serverapps.ServerJob
			if when == "never" {
				j = r.ended(updateScenes[1].begin(r).ID)
			} else {
				j = r.cut("back", when, updateScenes[1].begin)
			}
			r.sound()
			if j.Status != serverapps.JobBack || r.row() != was || r.box.Text(app) != "migrated" || len(r.box.Beside()) != 0 || len(r.ways()) != 1 {
				t.Fatalf("%+v %+v %q %v", j, r.row(), r.box.Text(app), r.ways())
			}
		})
	}
}

func TestNoGoodCopyNoUpdate(t *testing.T) {
	t.Parallel()
	r := started(t)
	v := r.offered()
	was := r.row()
	c := r.saver.(*serverappstest.Copier)
	c.Fail(errors.New("no place"))
	if j := r.ended(r.update().ID); j.Status != serverapps.JobBack || j.Code != serverapps.CodeCopy || j.Step != serverapps.StepWarm || r.row() != was {
		t.Fatalf("%+v %+v", j, r.row())
	}
	r.sound()
	c.Fail(nil)
	r.m.Hook(func(s serverapps.Step, when string) {
		if s == serverapps.StepCopy && when == "before" {
			c.Fail(errors.New("no place"))
		}
	})
	if j := r.ended(r.update().ID); j.Status != serverapps.JobBack || j.Code != serverapps.CodeCopy || j.Step != serverapps.StepCopy || r.box.Text(app) != "old" {
		t.Fatalf("%+v", j)
	}
	r.sound()
	r.m.Hook(func(s serverapps.Step, when string) {
		if s == serverapps.StepStart && when == "before" {
			c.Fail(errors.New("the place is gone"))
		}
	})
	c.Fail(nil)
	r.box.ill(v.Plan.Hash, run.ServiceState{State: run.Failing, Exit: 1})
	j := r.ended(r.update().ID)
	if j.Status != serverapps.JobFailed || r.row().State != string(serverapps.Stopped) || r.row().Code != serverapps.CodeCopy || r.row().Plan != was.Plan {
		t.Fatalf("an app started on data of another version: %+v %+v", j, r.row())
	}
	_, err := r.m.Start(t.Context(), app, owner)
	want(t, err, serverapps.ErrState)
	r.stop()
	c.Fail(nil)
	r.room.Disk = 1
	r.server()
	r.serve()
	if j := r.ended(r.update().ID); j.Status != serverapps.JobBack || j.Step != serverapps.StepCopy || r.row().Code != serverapps.CodeCopy {
		t.Fatalf("a job that went back made the app look sound: %+v %+v", j, r.row())
	}
	r.stop()
	r.room.Disk = 0
	r.server()
	r.box.well(v.Plan.Hash)
	r.serve()
	if j := r.ended(r.update().ID); j.Status != serverapps.JobDone || r.row().Plan != v.Plan.Hash || r.box.Text(app) != "migrated" || len(r.ways()) != 0 {
		t.Fatalf("%+v %+v %q %v", j, r.row(), r.box.Text(app), r.ways())
	}
}

func TestAnUpdateNeedsRoomToComeBack(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.offered()
	was := r.row()
	r.stop()
	r.room.Disk = 1
	r.server()
	r.serve()
	if j := r.ended(r.update().ID); j.Status != serverapps.JobBack || j.Code != serverapps.CodeDisk || j.Step != serverapps.StepCopy || r.row() != was || r.box.Text(app) != "old" {
		t.Fatalf("%+v %+v", j, r.row())
	}
	r.sound()
}

func TestACopyStaysWhileAJobMayNeedIt(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.offered()
	r.stop()
	r.server()
	var err error
	r.m.Hook(func(s serverapps.Step, when string) {
		if s == serverapps.StepStart && when == "before" {
			saves := r.saver.(*serverappstest.Copier).Saves()
			err = r.m.DeleteCopy(context.Background(), app, saves[len(saves)-1].ID)
		}
	})
	j := updateScenes[0].begin(r)
	r.serve()
	r.ended(j.ID)
	want(t, err, serverapps.ErrBusy)
}

func TestWhatWasFoundIsForgottenWithThePlan(t *testing.T) {
	t.Parallel()
	r, ctx := started(t), t.Context()
	r.again("1.0", "1.1")
	r.installed(version("1.0"))
	next := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(ctx, app, serverapps.ServerAppFiles{Compose: version("1.5-alpine")}, owner))
	r.advance(time.Minute)
	if v := did[serverapps.ServerAppVersions](t)(r.m.LookForVersions(ctx, app, owner)); v.Versions[0].Tag != "1.1" {
		t.Fatalf("%+v", v)
	}
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(ctx, app, serverapps.ServerAppApply{Plan: next.Plan.Hash, Yes: true}, owner))
	r.ended(a.Job.ID)
	if v := r.versions(); v.Plan != nil || r.get().Newer {
		t.Fatalf("a version of before is offered as newer: %+v", v)
	}
}

func TestAnUpdateThatFailedAloneHoldsBackNoLaterOne(t *testing.T) {
	t.Parallel()
	r, ctx := started(t), t.Context()
	r.again("1.0", "1.1")
	r.installed(version("1.0"))
	did[serverapps.ServerAppVersions](t)(r.m.UpdateAlone(ctx, app, true, owner))
	r.box.ill(did[serverapps.ServerAppVersions](t)(r.m.LookForVersions(ctx, app, owner)).Plan.Hash, run.ServiceState{State: run.Failing, Exit: 1})
	night := func() serverapps.ServerJob {
		r.advance(25 * time.Hour)
		for r.clock().UTC().Hour() != 3 {
			r.advance(time.Hour)
		}
		r.m.Browse(ctx)
		return r.ended(r.job().ID)
	}
	first := night()
	if first.Kind != serverapps.Update || first.Status != serverapps.JobBack {
		t.Fatalf("%+v", first)
	}
	if j := night(); j.ID != first.ID {
		t.Fatalf("tried again: %+v", j)
	}
	r.again("1.0", "1.1", "1.2")
	if j := night(); j.Status != serverapps.JobDone || !strings.Contains(r.get().Files.Compose, "notes:1.2") {
		t.Fatalf("%+v", j)
	}
}

func TestTheOwnerStopsAnUpdateBeforeTheTruthChanges(t *testing.T) {
	t.Parallel()
	for i, s := range updateScenes {
		for _, step := range serverapps.Steps[s.kind] {
			t.Run(string(s.kind)+" "+string(step), func(t *testing.T) {
				t.Parallel()
				r := started(t)
				s.set(r)
				was, text := r.row(), r.box.Text(app)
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
				if step == serverapps.StepSweep {
					if !errors.Is(err, serverapps.ErrState) || j.Status != serverapps.JobDone {
						t.Fatalf("%v %+v", err, j)
					}
					return
				}
				if err != nil || j.Status != serverapps.JobBack || j.Code != serverapps.CodeStopped || r.row() != was || r.box.Text(app) != text || len(r.ways()) != i || len(r.box.Beside()) != 0 {
					t.Fatalf("%v %+v %+v %q %v", err, j, r.row(), r.box.Text(app), r.ways())
				}
			})
		}
	}
}

func TestUpdatesRunOneAfterAnother(t *testing.T) {
	t.Parallel()
	r, ctx := started(t), t.Context()
	r.again("1", "2")
	names := []string{"one", "two", "three"}
	for _, name := range names {
		file := strings.Replace(version("1"), "name: notes", "name: "+name, 1)
		c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(ctx, name, serverapps.ServerAppFiles{Compose: file}, owner))
		a := did[serverapps.ServerAppApplied](t)(r.m.Apply(ctx, name, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner))
		r.ended(a.Job.ID)
	}
	var busy, most atomic.Int32
	r.m.Hook(func(s serverapps.Step, when string) {
		switch {
		case s == serverapps.StepCheck && when == "before":
			most.Store(max(most.Load(), busy.Add(1)))
		case s == serverapps.StepSweep && when == "after":
			busy.Add(-1)
		}
	})
	jobs := map[string]string{}
	for _, name := range names {
		v := did[serverapps.ServerAppVersions](t)(r.m.LookForVersions(ctx, name, owner))
		jobs[name] = did[serverapps.ServerJob](t)(r.m.Update(ctx, name, serverapps.ServerAppUpdate{Plan: v.Plan.Hash}, owner)).ID
	}
	for _, id := range slices.Collect(maps.Values(jobs)) {
		if j := r.ended(id); j.Status != serverapps.JobDone {
			t.Fatalf("%+v", j)
		}
	}
	if most.Load() != 1 {
		t.Fatal(most.Load(), "updates at once")
	}
}

func TestAnAgentAsksForAnUpdateAndTheOwnerBeginsIt(t *testing.T) {
	t.Parallel()
	r, ctx := started(t), t.Context()
	v := r.offered()
	_, err := r.m.Update(ctx, app, serverapps.ServerAppUpdate{Plan: v.Plan.Hash}, agent)
	want(t, err, serverapps.ErrYes)
	_, err = r.m.UpdateAlone(ctx, app, true, agent)
	want(t, err, serverapps.ErrYes)
	_, err = r.m.AskUpdate(ctx, app, strings.Repeat("a", 64), agent)
	want(t, err, serverapps.ErrChanged)
	for range 2 {
		got := did[serverapps.ServerAppVersions](t)(r.m.AskUpdate(ctx, app, v.Plan.Hash, agent))
		if got.Plan == nil || got.Plan.Asked == 0 || got.Plan.By != agent.Key {
			t.Fatalf("%+v", got.Plan)
		}
	}
	d := r.get()
	if len(r.notices()) != 1 || !d.Asks || d.Draft == nil || d.Draft.Hash != v.Plan.Hash || d.Job.Kind != serverapps.Install || r.row().Plan == v.Plan.Hash {
		t.Fatalf("%+v %+v", r.notices(), d)
	}
	if a := did[serverapps.ServerAppApplied](t)(r.m.Apply(ctx, app, serverapps.ServerAppApply{Plan: v.Plan.Hash}, agent)); !a.Asks || a.Job != nil {
		t.Fatalf("an agent began an update: %+v", a)
	}
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(ctx, app, serverapps.ServerAppApply{Plan: v.Plan.Hash, Yes: true}, owner))
	if j := r.ended(a.Job.ID); j.Kind != serverapps.Update || j.Status != serverapps.JobDone || len(r.ways()) != 1 {
		t.Fatalf("the owner's yes made no copy: %+v", j)
	}
}

func TestAnAppUpdatesByItselfOnlyWhenTheOwnerChoseIt(t *testing.T) {
	t.Parallel()
	r, ctx := started(t), t.Context()
	r.again("1.0")
	r.installed(version("1.0"))
	r.box.Write(app, "old")
	night := func() {
		r.t.Helper()
		for r.clock().UTC().Hour() != 3 {
			r.advance(time.Hour)
		}
		r.m.Browse(ctx)
	}
	night()
	r.again("1.0", "1.1", "2.0")
	r.advance(25 * time.Hour)
	night()
	if d := r.get(); !d.Newer || d.Job.Kind != serverapps.Install || r.versions().Versions[0].Tag != "1.1" {
		t.Fatalf("%+v", d)
	}
	if v := did[serverapps.ServerAppVersions](t)(r.m.UpdateAlone(ctx, app, true, owner)); !v.Alone {
		t.Fatalf("%+v", v)
	}
	for r.clock().UTC().Hour() != 12 {
		r.advance(time.Hour)
	}
	r.m.Browse(ctx)
	if j := r.job(); j.Kind != serverapps.Install {
		t.Fatalf("an app was closed at noon: %+v", j)
	}
	night()
	j := r.ended(r.job().ID)
	if j.Kind != serverapps.Update || j.Status != serverapps.JobDone || j.By != "popcan" || !strings.Contains(r.get().Files.Compose, "notes:1.1") {
		t.Fatalf("%+v", j)
	}
	r.ended(did[serverapps.ServerJob](t)(r.m.GoBack(ctx, app, owner)).ID)
	r.advance(25 * time.Hour)
	night()
	if j := r.job(); j.Kind != serverapps.Downgrade || !r.get().Newer {
		t.Fatalf("what the owner went back from came again: %+v", j)
	}
	r.again("1.0", "2.0")
	r.advance(25 * time.Hour)
	night()
	if j := r.job(); j.Kind != serverapps.Downgrade || r.versions().Versions[0].Kind != serverapps.UpdateBig {
		t.Fatalf("a big version came by itself: %+v", j)
	}
}

func TestTheWayBackEndsAfterSevenDays(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.offered()
	r.ended(r.update().ID)
	r.advance(serverapps.KeepsBack - time.Minute)
	r.m.Browse(t.Context())
	if len(r.ways()) != 1 {
		t.Fatal("the way back ended early")
	}
	r.advance(2 * time.Minute)
	r.m.Browse(t.Context())
	if len(r.ways()) != 0 || r.get().Back != nil {
		t.Fatal(r.ways())
	}
}

func TestWhatIsNewer(t *testing.T) {
	t.Parallel()
	tags := strings.Fields("latest 1 1.2.3 1.2.10 1.3.0-rc1 1.3 2.0.0 2.1.0 v1.9.9 2021.12.16 12.0.1 21.4.1 20250612 r70 1.2.11-alpine3.19 1.2.12-alpine3.20 1.#.9 #.#.5 99999999999999999999.1.1")
	for now, want := range map[string][2]string{
		"1.2.3": {"1.2.10", "1.2.10"}, "1.2.10": {"", "2.1.0"}, "2.1.0": {"", ""}, "latest": {"", ""}, "v1.0.0": {"v1.9.9", "v1.9.9"}, "1.2.3-alpine3.18": {"1.2.12-alpine3.20", "1.2.12-alpine3.20"},
		"2021.1.1": {"2021.12.16", "2021.12.16"},
		"10.3.2":   {"", "12.0.1"}, "16.1.1": {"", "21.4.1"}, "21.4.1": {"", ""}, "20240101": {"", "20250612"}, "r45": {"", "r70"},
	} {
		if small, big := serverapps.NextTag(tags, now, false), serverapps.NextTag(tags, now, true); small != want[0] || big != want[1] {
			t.Errorf("%s: %q %q", now, small, big)
		}
	}
	r := started(t)
	r.again("1", "2")
	db := strings.Replace(version("1"), "example.org/notes:1", "docker.io/postgres:16", 1)
	r.tags = serverappstest.Tags{"docker.io/library/postgres": {"16", "17"}}
	r.server()
	r.serve()
	r.installed(db)
	v := did[serverapps.ServerAppVersions](t)(r.m.LookForVersions(t.Context(), app, owner))
	if v.Plan != nil || v.Versions[0].Code != "" || v.Versions[0].Looked == 0 {
		t.Fatalf("a database went to a version that does not open its data: %+v", v)
	}
	r.digests.Move(spec.Image{Source: "docker.io/library/postgres", Tag: "16"})
	v = did[serverapps.ServerAppVersions](t)(r.m.LookForVersions(t.Context(), app, owner))
	if v.Plan == nil || v.Versions[0].Kind != serverapps.UpdateSame || v.Versions[0].Tag != "16" {
		t.Fatalf("%+v", v)
	}
	r.digests.Away(true)
	v = did[serverapps.ServerAppVersions](t)(r.m.LookForVersions(t.Context(), app, owner))
	if v.Plan != nil || v.Versions[0].Code != serverapps.CodeAway {
		t.Fatalf("%+v", v)
	}
}

func (m *machine) Bring(ctx context.Context, app string, placement int64, job string, v run.Vault, said func(devices.Fetched)) error {
	if err := m.called("bring"); err != nil {
		// A part of it came.
		_ = m.Fake.Bring(ctx, app, placement, job, v, said)
		return err
	}
	return m.Fake.Bring(ctx, app, placement, job, v, said)
}

func TestAMachineThatComesBackLateGetsItsDataBack(t *testing.T) {
	t.Parallel()
	r := started(t)
	v := r.offered()
	was := r.row()
	r.box.ill(v.Plan.Hash, run.ServiceState{State: run.Failing, Exit: 1})
	calls := 0
	r.box.mu.Lock()
	r.box.during = func(name string) {
		if name != "bring" {
			return
		}
		switch calls++; calls {
		case 1:
			r.advance(5 * time.Hour)
			r.box.fails["bring"] = run.ErrUnavailable
		case 2:
			r.box.fails["bring"] = errors.New("not yet")
		default:
			delete(r.box.fails, "bring")
		}
	}
	r.box.mu.Unlock()
	if j := r.ended(r.update().ID); j.Status != serverapps.JobBack || r.row() != was || r.box.Text(app) != "old" || calls != 3 {
		t.Fatalf("%+v %+v %q %d", j, r.row(), r.box.Text(app), calls)
	}
	r.sound()
}

func TestWhatAFailedWayBackLeftBesideTheAppIsCleared(t *testing.T) {
	t.Parallel()
	bad := errors.New("the disk does not answer")
	fails := func(what ...string) (*rig, string) {
		r := started(t)
		v := r.offered()
		r.box.ill(v.Plan.Hash, run.ServiceState{State: run.Failing, Exit: 1})
		for _, w := range what {
			r.box.fail(w, bad)
		}
		if j := r.ended(r.update().ID); j.Status != serverapps.JobFailed && len(what) == 1 && what[0] != "drop" {
			t.Fatalf("%+v", j)
		}
		return r, v.Plan.Hash
	}

	r, _ := fails("bring")
	if len(r.box.Beside()) != 0 || r.row().Code != serverapps.CodeCopy {
		t.Fatalf("a copy that came in part stays: %v %+v", r.box.Beside(), r.row())
	}

	r, _ = fails("drop")
	if len(r.box.Beside()) != 1 {
		t.Fatal(r.box.Beside())
	}
	r.box.fail("drop", nil)
	r.ended(order((*serverapps.Manager).Restart)(r).ID)
	r.stop()
	r.server()
	r.m.CleanUp(t.Context())
	if len(r.box.Beside()) != 0 {
		t.Fatalf("after a job and a restart it is still there: %v", r.box.Beside())
	}

	r, hash := fails("swap")
	r.advance(time.Hour)
	r.m.CleanUp(t.Context())
	if len(r.box.Beside()) != 1 || r.row().Code != serverapps.CodeCopy {
		t.Fatalf("what a broken app may need is gone: %v %+v", r.box.Beside(), r.row())
	}
	r.box.fail("swap", nil)
	r.box.well(hash)
	if j := r.ended(r.update().ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.until("it is cleared", func() bool { r.m.CleanUp(t.Context()); return len(r.box.Beside()) == 0 })
	r.sound()
}
