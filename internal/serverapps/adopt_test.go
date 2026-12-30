package serverapps_test

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAnAppThatAMachineHasIsAdoptedAsItRuns(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := newRig(t)
	image := spec.Image{Source: "docker.io/example/web", Tag: "1", Digest: "sha256:0000000000000000000000000000000000000000000000000000000000000000"}
	p := runtest.Bench{Image: image}.Plan(app, "1")
	if err := errors.Join(r.box.Fake.Pull(ctx, []spec.Image{image}, nil), r.box.Fake.Prepare(ctx, run.Slot{Plan: p, Placement: 7}), r.box.Fake.Start(ctx, app, 7, 0)); err != nil {
		t.Fatal(err)
	}
	r.server()
	r.serve()
	if err := r.m.Adopt(ctx, serverapps.Adopted{App: app, Placement: 7, Runs: true}); !errors.Is(err, serverapps.ErrNotFound) {
		t.Fatalf("without a plan and a row: %v", err)
	}
	other := p
	other.App = "other"
	if err := r.m.Adopt(ctx, serverapps.Adopted{App: app, Placement: 7, Plan: &other}); !errors.Is(err, serverapps.ErrInvalid) {
		t.Fatalf("the plan of another app: %v", err)
	}
	for range 2 {
		if err := r.m.Adopt(ctx, serverapps.Adopted{App: app, Placement: 7, Runs: true, Plan: &p}); err != nil {
			t.Fatal(err)
		}
	}
	r.until("the app to be seen", func() bool { r.m.Look(ctx); return r.row().State == string(serverapps.Running) })
	r.sound()
	if port := r.row().Port; (port == config.FirstAppPort) != (p.Web != nil) {
		t.Errorf("its port is %d", port)
	}
	if d := did[serverapps.ServerAppDetail](t)(r.m.Get(ctx, app)); d.Draft != nil || d.Title != p.Title {
		t.Errorf("%+v", d)
	}
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.Stop(ctx, app, owner)).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.sound()
	if n := did[int64](t)(r.st.Q.ServerAppPlacementNext(ctx, app)); n != 8 {
		t.Errorf("the next number is %d", n)
	}
}

func TestAnAppNobodyDecidedAboutIsLeftAlone(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := newRig(t)
	r.held = true
	r.server()
	r.serve()
	c := r.draft(version("1.0"))
	if _, err := r.m.Apply(ctx, app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner); !errors.Is(err, serverapps.ErrState) {
		t.Fatal(err)
	}
	if err := r.st.Q.WayBackPut(ctx, db.WayBackPutParams{Job: "sjob_a", Thing: "app:" + app, Kind: serverapps.WayMove, Machine: "", Placement: 1, DeleteAt: 1}); err != nil {
		t.Fatal(err)
	}
	r.m.CleanUp(ctx)
	if ways := did[[]db.WaysBack](t)(r.st.Q.WaysBackOf(ctx, "app:"+app)); len(ways) != 1 {
		t.Error("an old side that may be the app was deleted")
	}
}

func TestTheAppThatIsTakenIsTheOnlyOneThatRuns(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r, far, _ := moving(t)
	r.advance(time.Minute)
	p, err := r.box.Plan(ctx, app)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, x := range p.Secrets {
		values[x.Ref] = "value"
	}
	if err := errors.Join(far.Fake.Pull(ctx, []spec.Image{p.Services[0].Image}, nil), far.Fake.Prepare(ctx, run.Slot{Plan: p, Placement: 7, Secrets: values}), far.Fake.Start(ctx, app, 7, 0)); err != nil {
		t.Fatal(err)
	}
	if err := r.m.Adopt(ctx, serverapps.Adopted{App: app, Machine: attic, Placement: 7, Runs: true, Plan: &p, Off: true}); err != nil {
		t.Fatal(err)
	}
	r.until("the app to be seen", func() bool { r.m.Look(ctx); return r.row().State == string(serverapps.Running) })
	r.settled(attic)
	if !r.box.HasData(app) {
		t.Error("the data of the other one is gone")
	}
}

func TestAnAppTakenFromItsOldSideIsAsItWas(t *testing.T) {
	t.Parallel()
	for name, on := range map[string]bool{"on": true, "off": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			r, _, _ := moving(t)
			was := r.row()
			p := did[spec.Plan](t)(r.box.Plan(ctx, app))
			r.ended(moveTo(attic)(r).ID)
			r.settled(attic)
			if !on {
				r.ended(did[serverapps.ServerJob](t)(r.m.Stop(ctx, app, owner)).ID)
			}
			if err := r.m.Adopt(ctx, serverapps.Adopted{App: app, Placement: was.Placement, Plan: &p, Off: true}); err != nil {
				t.Fatal(err)
			}
			want := map[bool]serverapps.State{true: serverapps.Running, false: serverapps.Stopped}[on]
			r.until("the app to be as it was", func() bool { r.m.Look(ctx); return r.row().State == string(want) })
			r.settled("")
			if row := r.row(); (row.Wanted == 1) != on || row.Placement != was.Placement || row.State != string(want) {
				t.Fatalf("%+v", row)
			}
		})
	}
}
