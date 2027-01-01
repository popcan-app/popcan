package serverapps_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/carry/carrytest"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// A kind that is built leaves the list and gets a scene.
var (
	moveScenes = []scene{
		{serverapps.Move, func(r *rig) { r.attic(); r.installed(kept("1")); r.box.Write(app, "one") }, moveTo(attic)},
		{serverapps.Reclaim, func(r *rig) {
			r.attic()
			r.installed(kept("1"))
			r.box.Write(app, "one")
			r.ended(moveTo(attic)(r).ID)
			r.lose()
		}, goBack},
	}
	movesNotBuilt []serverapps.JobKind
)

// kept is an app with a folder.
func kept(v string) string {
	return strings.NewReplacer("    deploy:", "    volumes: ['data:/data']\n    deploy:", "x-popcan:\n  version", "volumes:\n  data: {}\nx-popcan:\n  version").Replace(version(v))
}

func moveTo(id string) func(r *rig) serverapps.ServerJob {
	return func(r *rig) serverapps.ServerJob {
		return did[serverapps.ServerJob](r.t)(r.m.Move(r.t.Context(), app, serverapps.ServerAppMove{Machine: id}, owner))
	}
}

func goBack(r *rig) serverapps.ServerJob {
	return did[serverapps.ServerJob](r.t)(r.m.GoBack(r.t.Context(), app, owner))
}

// wire copies the text of the app between the engines of a rig, only while a side that was told to stand still does.
type wire struct {
	*carrytest.Opener
	r *rig
}

func (w *wire) at(id string) *machine {
	if id == "" {
		return w.r.box
	}
	return w.r.far[id].(*machine)
}

func (w *wire) Open(ctx context.Context, j carry.Job) (carry.Carrying, error) {
	c, err := w.Opener.Open(ctx, j)
	if err == nil {
		for _, s := range []carry.Slot{j.From, j.To} {
			_, err = w.at(s.Machine).StartCarry(ctx, app, s.Placement, run.Carry{Job: j.ID, Deep: []string{}})
			if err != nil {
				return nil, err
			}
		}
	}
	return &load{c, w, j}, err
}

type load struct {
	carry.Carrying
	w *wire
	j carry.Job
}

func (l *load) copy(still bool) error {
	from, to := l.w.at(l.j.From.Machine), l.w.at(l.j.To.Machine)
	for _, m := range []*machine{from, to} {
		all, err := m.Fake.State(context.Background())
		if err != nil {
			return err
		}
		for _, s := range all {
			if s.State == run.Healthy && (still || m == to) {
				return errors.New("the app runs on a side that has to stand still")
			}
		}
	}
	to.Write(app, from.Text(app))
	return nil
}

func (l *load) Warm(ctx context.Context) error {
	if err := l.Carrying.Warm(ctx); err != nil {
		return err
	}
	return l.copy(false)
}

func (l *load) Last(ctx context.Context, since int64) (carry.Report, error) {
	out, err := l.Carrying.Last(ctx, since)
	if err != nil {
		return out, err
	}
	return out, l.copy(true)
}

func (l *load) Compare(ctx context.Context) (carry.Report, error) {
	out, err := l.Carrying.Compare(ctx)
	if err == nil && l.w.at(l.j.From.Machine).Text(app) != l.w.at(l.j.To.Machine).Text(app) {
		err = carry.ErrDiffers
	}
	return out, err
}

// attic gives a rig that runs a second machine and a line to it.
func (r *rig) attic() *machine {
	r.t.Helper()
	r.stop()
	far := &machine{Fake: runtest.NewFake(r.clock), sick: map[string]run.ServiceState{}, fails: map[string]error{}}
	r.far = serverappstest.Runtimes{attic: far}
	r.room = serverapps.ServerAppRoom{Memory: 4 << 30, Disk: 50 << 30}
	for i, id := range []string{home, attic} {
		if err := r.st.Q.MachineAdd(r.t.Context(), db.MachineAddParams{ID: id, Name: id, PublicKey: id, Address: "10.77.0." + string(rune('1'+i)), Now: 1}); err != nil {
			r.t.Fatal(err)
		}
	}
	if err := r.st.Q.MachineSelfPut(r.t.Context(), db.MachineSelfPutParams{Machine: home, KeySecret: "key"}); err != nil {
		r.t.Fatal(err)
	}
	r.list = []machines.AppMachine{{ID: home, Name: "Home", Main: true, State: machines.Works}, {ID: attic, Name: "Attic", State: machines.Works}}
	r.line = &wire{Opener: &carrytest.Opener{From: carry.Size{Disk: 100, Now: 5_000}, Bytes: 50}, r: r}
	r.server()
	r.serve()
	return far
}

func moving(t *testing.T) (*rig, *machine, *wire) {
	t.Helper()
	r := newRig(t)
	far := r.attic()
	r.installed(kept("1"))
	r.box.Write(app, "one")
	return r, far, r.line.(*wire)
}

// settled is what holds after every move: one side runs the app, and nothing of a copy is left.
func (r *rig) settled(on string) {
	r.t.Helper()
	r.sound()
	if r.row().Machine != on {
		r.t.Fatalf("%+v", r.row())
	}
	for name, rt := range map[string]run.Runtime{"": r.box, attic: r.far[attic]} {
		m, _ := rt.(*machine)
		if m == nil || name == on {
			continue
		}
		for _, s := range did[[]run.AppState](r.t)(m.Fake.State(r.t.Context())) {
			if s.State == run.Healthy {
				r.t.Fatalf("it runs at %q too: %+v", name, s)
			}
		}
	}
	if left := r.line.(*wire).Jobs(); len(left) > 0 {
		r.t.Fatalf("a copy is left: %+v", left)
	}
}

func (r *rig) ways() []db.WaysBack {
	r.t.Helper()
	return did[[]db.WaysBack](r.t)(r.st.Q.WaysBackOf(r.t.Context(), "app:"+app))
}

func TestAnAppMovesAndGoesBack(t *testing.T) {
	t.Parallel()
	r, far, line := moving(t)
	was := r.row()
	j := r.ended(moveTo(attic)(r).ID)
	r.settled(attic)
	if !far.Came(app) {
		t.Fatal("the machine that takes does not look for places the image names no more")
	}
	if j.Bytes == 0 || j.Total < j.Bytes {
		t.Fatalf("what went over is forgotten: %+v", j)
	}
	if j.Status != serverapps.JobDone || far.Text(app) != "one" || !r.box.HasData(app) || r.row().Placement != was.Placement+1 {
		t.Fatalf("%+v %+v", j, r.row())
	}
	got := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), app))
	if got.Back == nil || got.Back.Kind != serverapps.WayMove || got.Back.Machine != "" || got.Back.Loses || got.Back.Until-got.Back.Since != int64(serverapps.KeepsBack/time.Second) {
		t.Fatalf("%+v", got.Back)
	}
	far.Write(app, "two")
	j = r.ended(goBack(r).ID)
	r.settled("")
	if j.Status != serverapps.JobDone || r.box.Text(app) != "two" || r.row().Placement != was.Placement+2 {
		t.Fatalf("%+v %+v", j, r.row())
	}
	if s := line.Since(); !slices.Equal(s, []int64{5_000, 0}) {
		t.Fatalf("the clock of the giving side: %v", s)
	}
	if w := r.ways(); len(w) != 1 || w[0].Machine != attic {
		t.Fatalf("%+v", w)
	}
}

func TestAStoppedAppMovesAndStaysOff(t *testing.T) {
	t.Parallel()
	r, far, _ := moving(t)
	r.ended(order((*serverapps.Manager).Stop)(r).ID)
	j := r.ended(moveTo(attic)(r).ID)
	r.settled(attic)
	if j.Status != serverapps.JobDone || r.row().State != string(serverapps.Stopped) || slices.Contains(far.calls, "start") || far.Text(app) != "one" {
		t.Fatalf("%+v %+v", j, r.row())
	}
}

func TestTheOldSideGoesAfterAWeekAndOnlyWhenTheNewOneIsWell(t *testing.T) {
	t.Parallel()
	r, far, _ := moving(t)
	r.ended(moveTo(attic)(r).ID)
	r.advance(serverapps.KeepsBack - 2*time.Hour)
	r.m.CleanUp(t.Context())
	if !r.box.HasData(app) {
		t.Fatal("it went before its time")
	}
	far.Away(true)
	r.advance(3 * time.Hour)
	r.m.CleanUp(t.Context())
	if !r.box.HasData(app) {
		t.Fatal("it went while nobody knew how the new side is")
	}
	far.Away(false)
	if got := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), app)); got.Back == nil {
		t.Fatal("what is kept cannot be gone back to")
	}
	r.advance(25 * time.Hour)
	r.m.CleanUp(t.Context())
	if r.box.HasData(app) || !far.HasData(app) || len(r.ways()) != 0 {
		t.Fatal("it stayed")
	}
	r.settled(attic)
	if _, err := r.m.GoBack(t.Context(), app, owner); !errors.Is(err, serverapps.ErrState) {
		t.Fatal(err)
	}
}

func TestTheOldSideOfAStoppedAppGoesToo(t *testing.T) {
	t.Parallel()
	r, far, _ := moving(t)
	r.ended(order((*serverapps.Manager).Stop)(r).ID)
	r.ended(moveTo(attic)(r).ID)
	r.advance(serverapps.KeepsBack - time.Hour)
	r.m.CleanUp(t.Context())
	if !r.box.HasData(app) {
		t.Fatal("it went before its time")
	}
	r.advance(2 * time.Hour)
	r.m.CleanUp(t.Context())
	if r.box.HasData(app) || !far.HasData(app) || len(r.ways()) != 0 {
		t.Fatal("it stayed")
	}
	r.settled(attic)
}

func TestAMoveThatFailsLeavesTheAppWhereItWas(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name  string
		spoil func(r *rig, far *machine, line *wire)
		code  string
		stood bool
	}{
		{"no room", func(_ *rig, _ *machine, l *wire) { l.Fail("warm", carry.ErrRoom) }, serverapps.CodeDisk, false},
		{"a taken folder", func(_ *rig, _ *machine, l *wire) { l.To.Taken = true }, serverapps.CodeTaken, false},
		{"the last pass", func(_ *rig, _ *machine, l *wire) { l.Fail("last", carry.ErrRoom) }, serverapps.CodeDisk, true},
		{"the comparison", func(_ *rig, _ *machine, l *wire) { l.Fail("compare", carry.ErrDiffers) }, serverapps.CodeDiffers, true},
		{"a line that refuses", func(_ *rig, _ *machine, l *wire) { l.Fail("last", run.ErrRefused) }, serverapps.CodeRefuses, true},
		{"a line that stays away", func(_ *rig, _ *machine, l *wire) { l.Fail("last", run.ErrUnavailable) }, serverapps.CodeAway, true},
		{"an app that ends there", func(r *rig, far *machine, _ *wire) {
			far.ill(r.row().Plan, run.ServiceState{State: run.Failing, Exit: 1})
		}, serverapps.CodeEnded, true},
		{"memory there", func(_ *rig, far *machine, _ *wire) { far.fail("start", run.ErrMemory) }, serverapps.CodeMemory, true},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			r, far, line := moving(t)
			was := r.row()
			x.spoil(r, far, line)
			j := r.ended(moveTo(attic)(r).ID)
			r.settled("")
			if j.Status != serverapps.JobBack || j.Code != x.code || r.box.Text(app) != "one" || r.row().Placement > was.Placement != x.stood {
				t.Fatalf("%+v %+v", j, r.row())
			}
			r.until("the given up side to go", func() bool {
				r.advance(time.Hour)
				r.m.CleanUp(t.Context())
				return !far.HasData(app) && len(r.ways()) == 0
			})
		})
	}
}

func TestAMoveGoesBackAtEveryStepAndOutlivesTheServer(t *testing.T) {
	t.Parallel()
	for _, step := range serverapps.Steps[serverapps.Move] {
		for _, when := range append(slices.Clone(moments), "") {
			if step == serverapps.StepConfirm || step == serverapps.StepSweep {
				continue
			}
			t.Run(string(step)+" "+when, func(t *testing.T) {
				t.Parallel()
				r, _, _ := moving(t)
				r.server()
				ctx, stop := context.WithCancel(context.Background())
				var id string
				r.m.Hook(func(s serverapps.Step, w string) {
					if s == step && w == "before" {
						if _, err := r.m.StopJob(context.Background(), id); err != nil {
							t.Error(err)
						}
					}
					if s == "back" && w == when {
						stop()
					}
				})
				id = moveTo(attic)(r).ID
				if when != "" {
					r.m.Run(ctx)
					r.server()
				}
				r.serve()
				j := r.ended(id)
				stop()
				r.settled("")
				if j.Status != serverapps.JobBack || j.Code != serverapps.CodeStopped || r.box.Text(app) != "one" {
					t.Fatalf("%+v %+v", j, r.row())
				}
			})
		}
	}
}

func TestAMoveOutlivesEitherMachineAtEveryStep(t *testing.T) {
	t.Parallel()
	for _, step := range serverapps.Steps[serverapps.Move] {
		for _, when := range moments {
			for _, side := range []string{"giving", "taking"} {
				t.Run(side+" "+when+" "+string(step), func(t *testing.T) {
					t.Parallel()
					r, far, _ := moving(t)
					r.server()
					gone := r.box
					if side == "taking" {
						gone = far
					}
					done := false
					r.m.Hook(func(s serverapps.Step, w string) {
						if s == step && w == when && !done {
							done = true
							gone.Away(true)
						}
					})
					waits := 0
					r.m.Wait(func(ctx context.Context, d time.Duration) error {
						r.advance(d)
						if waits++; waits == 3 {
							gone.Away(false)
						}
						return ctx.Err()
					})
					id := moveTo(attic)(r).ID
					r.serve()
					j := r.ended(id)
					gone.Away(false)
					if j.Status != serverapps.JobDone {
						t.Fatalf("%+v", j)
					}
					r.settled(attic)
					if far.Text(app) != "one" {
						t.Fatal(far.Text(app))
					}
				})
			}
		}
	}
}

func TestALineLostOnTrialLetsTheAppStartHereOnlyAfterTheTrial(t *testing.T) {
	t.Parallel()
	r, far, _ := moving(t)
	r.server()
	var from time.Time
	r.m.Hook(func(s serverapps.Step, w string) {
		if s == serverapps.StepTrial && w == "during" && from.IsZero() {
			from = r.clock()
			far.Away(true)
		}
	})
	r.box.during = func(name string) {
		if name == "start" && !from.IsZero() && r.clock().Sub(from) < serverapps.TrialTime {
			t.Error("both sides ran")
		}
	}
	id := moveTo(attic)(r).ID
	r.serve()
	if j := r.ended(id); j.Status != serverapps.JobBack || j.Code != serverapps.CodeAway {
		t.Fatalf("%+v", j)
	}
	far.Away(false)
	r.settled("")
}

func TestAnOrderForATrialThatArrivesLateMovesItsEnd(t *testing.T) {
	t.Parallel()
	r, far, _ := moving(t)
	r.server()
	var began time.Time
	far.during = func(name string) {
		if name == "start" {
			r.advance(9 * time.Minute)
			began = r.clock()
		}
	}
	r.m.Hook(func(s serverapps.Step, w string) {
		if s == serverapps.StepTrial && w == "during" {
			far.Away(true)
		}
	})
	r.box.during = func(name string) {
		if name == "start" && !began.IsZero() && r.clock().Sub(began) < serverapps.TrialTime {
			t.Error("both sides ran")
		}
	}
	r.m.Wait(func(ctx context.Context, d time.Duration) error {
		if row, err := r.st.Q.ServerJobLast(context.Background(), "app:"+app); err == nil && !began.IsZero() {
			if _, err := r.m.StopJob(context.Background(), row.ID); err != nil {
				t.Error(err)
			}
		}
		r.advance(d)
		return ctx.Err()
	})
	id := moveTo(attic)(r).ID
	r.serve()
	if j := r.ended(id); j.Status != serverapps.JobBack {
		t.Fatalf("%+v", j)
	}
	far.Away(false)
	r.settled("")
}

// lose takes the machine of the app away for good.
func (r *rig) lose() {
	r.t.Helper()
	r.stop()
	r.far = serverappstest.Runtimes{attic: nil}
	r.list = r.list[:1]
	if _, err := r.st.Q.MachineRemove(r.t.Context(), db.MachineRemoveParams{RemovedAt: 1, ID: attic}); err != nil {
		r.t.Fatal(err)
	}
	r.server()
	r.serve()
}

func TestAnAppComesBackWithoutTheMachineItWasOn(t *testing.T) {
	t.Parallel()
	r, far, _ := moving(t)
	r.ended(moveTo(attic)(r).ID)
	far.Write(app, "two")
	r.lose()
	got := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), app))
	if got.Back == nil || !got.Back.Loses {
		t.Fatalf("%+v", got.Back)
	}
	j := goBack(r)
	if j.Kind != serverapps.Reclaim {
		t.Fatalf("%+v", j)
	}
	j = r.ended(j.ID)
	r.sound()
	if j.Status != serverapps.JobDone || r.row().Machine != "" || r.box.Text(app) != "one" || len(r.ways()) != 0 {
		t.Fatalf("%+v %+v", j, r.row())
	}
}

func TestTheOldSideOfAnAppThatIsLostIsAllThereIs(t *testing.T) {
	t.Parallel()
	for _, removed := range []bool{false, true} {
		r, _, _ := moving(t)
		first := r.row().Plan
		r.advance(40 * 24 * time.Hour)
		r.ended(moveTo(attic)(r).ID)
		r.ended(r.apply(kept("2")).ID)
		if r.row().Plan == first {
			t.Fatal("it did not change")
		}
		r.lose()
		if removed {
			r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
		}
		for range 3 {
			r.advance(9 * 24 * time.Hour)
			r.m.CleanUp(t.Context())
		}
		if j := r.ended(goBack(r).ID); j.Status != serverapps.JobDone || r.box.Text(app) != "one" || r.row().Plan != first {
			t.Fatalf("%+v %+v", j, r.row())
		}
		r.sound()
	}
}

func TestAnAppThatCameMeanwhileAndSharesAFolderKeepsTheOther(t *testing.T) {
	t.Parallel()
	r, _, _ := moving(t)
	r.ended(order((*serverapps.Manager).Stop)(r).ID)
	films := func(name, v string) string {
		return strings.NewReplacer("name: notes", "name: "+name, "data: {}", "data: {x-popcan: {folder: Films}}").Replace(kept(v))
	}
	r.installed(films(app, "2"))
	r.server()
	var id string
	r.m.Hook(func(s serverapps.Step, w string) {
		if s != serverapps.StepTrial || w != "after" {
			return
		}
		c, err := r.m.PutDraft(context.Background(), "player", serverapps.ServerAppFiles{Compose: films("player", "1")}, owner)
		if err != nil || c.Plan == nil {
			t.Errorf("%+v %v", c, err)
			return
		}
		if _, err := r.st.Q.ServerAppPlanSwitch(context.Background(), db.ServerAppPlanSwitchParams{Plan: c.Plan.Hash, Title: "player", ID: "player"}); err != nil {
			t.Error(err)
		}
		if _, err := r.st.Q.ServerAppStateSet(context.Background(), db.ServerAppStateSetParams{State: string(serverapps.Stopped), ID: "player"}); err != nil {
			t.Error(err)
		}
	})
	id = moveTo(attic)(r).ID
	r.serve()
	if j := r.ended(id); j.Status != serverapps.JobBack || j.Code != serverapps.CodeElsewhere || r.row().Machine != "" {
		t.Fatalf("%+v %+v", j, r.row())
	}
}

func TestAnOldSideWhoseRecordIsHigherAndGoneHoldsNothingUp(t *testing.T) {
	t.Parallel()
	r, _, _ := moving(t)
	r.ended(moveTo(attic)(r).ID)
	n := r.row().Placement + 5
	p := did[db.ServerAppPlan](t)(r.st.Q.ServerAppPlanGet(t.Context(), db.ServerAppPlanGetParams{App: app, Hash: r.row().Plan}))
	plan, err := spec.Decode([]byte(p.Plan))
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, x := range plan.Secrets {
		values[x.Ref] = "a value"
	}
	if err := errors.Join(r.box.Prepare(t.Context(), run.Slot{Plan: plan, Placement: n, Secrets: values}), r.box.Remove(t.Context(), app, n, true)); err != nil {
		t.Fatal(err)
	}
	r.advance(8 * 24 * time.Hour)
	r.m.CleanUp(t.Context())
	if left := r.ways(); len(left) != 0 {
		t.Fatalf("%+v", left)
	}
}

func TestARemovalWithDataTakesTheOldSideToo(t *testing.T) {
	t.Parallel()
	r, far, _ := moving(t)
	r.ended(moveTo(attic)(r).ID)
	r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, true, owner)).ID)
	r.until("both sides to go", func() bool { return !r.box.HasData(app) && !far.HasData(app) && len(r.ways()) == 0 })
	r.installed(kept("1"))
	r.sound()
}

func TestAMoveCountsTheRoomItReallyNeeds(t *testing.T) {
	t.Parallel()
	const gb = int64(1 << 30)
	r, far, _ := moving(t)
	r.box.mu.Lock()
	r.box.takes = run.AppState{Disk: 60 * gb, Shared: 40 * gb, Images: 5 * gb}
	r.box.mu.Unlock()
	r.advance(time.Minute)
	r.is(app, serverapps.Running, "")
	there := func() serverapps.ServerAppTarget {
		return did[[]serverapps.ServerAppTarget](t)(r.m.Targets(t.Context(), app))[1]
	}
	// The data and a tenth of it, the images, and one more.
	need := 116 * gb
	r.room.Disk = need - 1
	at := there()
	if at.Bytes != 100*gb || !slices.Equal(codes(at.ServerAppPlace), []machines.ProblemCode{machines.ProblemDisk}) || at.Problems[0].Need != need || at.Problems[0].Have != need-1 {
		t.Fatalf("%+v", at)
	}
	if _, err := r.m.Move(t.Context(), app, serverapps.ServerAppMove{Machine: attic}, owner); !errors.Is(err, serverapps.ErrFit) {
		t.Fatal(err)
	}
	r.room.Disk = need
	if at := there(); len(at.Problems) != 0 {
		t.Fatalf("%+v", at)
	}
	r.ended(moveTo(attic)(r).ID)
	far.mu.Lock()
	far.takes = r.box.takes
	far.mu.Unlock()
	r.advance(time.Minute)
	r.is(app, serverapps.Running, "")
	// The old side is still at home, so only what changed has to fit there.
	for free, fits := range map[int64]bool{11*gb - 1: false, 11 * gb: true} {
		r.room.Disk = free
		if at := did[[]serverapps.ServerAppTarget](t)(r.m.Targets(t.Context(), app))[0]; at.Bytes != 100*gb || (len(at.Problems) == 0) != fits {
			t.Fatalf("%d: %+v", free, at)
		}
	}
}

func TestAMoveNamesTheSharedFoldersThatGoWithIt(t *testing.T) {
	t.Parallel()
	r, _, _ := moving(t)
	if at := did[[]serverapps.ServerAppTarget](t)(r.m.Targets(t.Context(), app)); at[1].Shared == nil || len(at[1].Shared) != 0 {
		t.Fatalf("%+v", at)
	}
	shares := strings.NewReplacer("    deploy:", "    volumes: ['media:/media']\n    deploy:", "x-popcan:\n  version", "volumes:\n  media: {x-popcan: {folder: Media}}\nx-popcan:\n  version").Replace(version("1"))
	if _, err := r.put("photos", shares, home); err != nil {
		t.Fatal(err)
	}
	if at := did[[]serverapps.ServerAppTarget](t)(r.m.Targets(t.Context(), "photos")); !slices.Equal(at[1].Shared, []string{"Media"}) {
		t.Fatalf("%+v", at)
	}
}

func TestOnlyTheOwnerMovesAnApp(t *testing.T) {
	t.Parallel()
	r, _, _ := moving(t)
	if _, err := r.m.Move(t.Context(), app, serverapps.ServerAppMove{Machine: attic}, agent); !errors.Is(err, serverapps.ErrYes) {
		t.Fatal(err)
	}
	for id, want := range map[string]error{home: serverapps.ErrState, "nowhere": serverapps.ErrFit} {
		if _, err := r.m.Move(t.Context(), app, serverapps.ServerAppMove{Machine: id}, owner); !errors.Is(err, want) {
			t.Fatal(id, err)
		}
	}
}

func TestAnAppFromBeforeAMachineJoinedIsNotTakenOver(t *testing.T) {
	t.Parallel()
	r, far, _ := moving(t)
	r.ended(moveTo(attic)(r).ID)
	far.Rejoin()
	r.advance(time.Minute)
	r.is(app, serverapps.Failing, serverapps.CodeBefore)
	if err := r.m.DropBefore(t.Context(), "nothing", attic, owner); !errors.Is(err, serverapps.ErrNotFound) {
		t.Fatal(err)
	}
	j := r.ended(goBack(r).ID)
	if j.Status == serverapps.JobDone {
		t.Fatalf("an app that is not there moved: %+v", j)
	}
	if r.row().Machine != attic || far.Text(app) != "one" {
		t.Fatalf("%+v", r.row())
	}
	if err := r.m.DropBefore(t.Context(), app, attic, agent); !errors.Is(err, serverapps.ErrYes) {
		t.Fatal(err)
	}
	far.Away(true)
	if err := r.m.DropBefore(t.Context(), app, attic, owner); !errors.Is(err, serverapps.ErrUnavailable) {
		t.Fatal(err)
	}
	far.Away(false)
	if err := r.m.DropBefore(t.Context(), app, attic, owner); err != nil || far.HasData(app) {
		t.Fatal(err)
	}
}

func TestAMoveToAMachineWithAnAppFromBeforeFailsAndCanBeCleared(t *testing.T) {
	t.Parallel()
	r, far, _ := moving(t)
	r.ended(moveTo(attic)(r).ID)
	r.ended(goBack(r).ID)
	far.Rejoin()
	if _, err := r.st.Q.WaysBackLost(t.Context(), attic); err != nil {
		t.Fatal(err)
	}
	j := r.ended(moveTo(attic)(r).ID)
	if j.Status != serverapps.JobBack || j.Code != serverapps.CodeBefore {
		t.Fatalf("%+v", j)
	}
	r.settled("")
	if err := r.m.DropBefore(t.Context(), app, attic, owner); err != nil {
		t.Fatal(err)
	}
	if j = r.ended(moveTo(attic)(r).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.settled(attic)
}

func TestAfterTheSwitchTheNewMachineIsWaitedForAndNothingGoesBack(t *testing.T) {
	t.Parallel()
	for _, sick := range []bool{false, true} {
		r, far, _ := moving(t)
		r.server()
		var from time.Time
		r.m.Hook(func(s serverapps.Step, w string) {
			if s == serverapps.StepConfirm && w == "before" && from.IsZero() {
				from = r.clock()
				far.Away(true)
				if sick {
					far.ill(r.row().Plan, run.ServiceState{State: run.Failing, Exit: 1})
				}
			}
		})
		r.m.Wait(func(ctx context.Context, d time.Duration) error {
			r.advance(d)
			if !from.IsZero() && r.clock().Sub(from) > 3*time.Hour {
				far.Away(false)
			}
			return ctx.Err()
		})
		id := moveTo(attic)(r).ID
		r.serve()
		j := r.ended(id)
		if r.clock().Sub(from) < 3*time.Hour || r.row().Machine != attic {
			t.Fatalf("%+v %+v", j, r.row())
		}
		if !sick {
			if j.Status != serverapps.JobDone {
				t.Fatalf("%+v", j)
			}
			r.settled(attic)
			continue
		}
		if j.Status != serverapps.JobFailed || r.row().State != string(serverapps.Failing) || len(r.ways()) != 1 {
			t.Fatalf("%+v %+v", j, r.row())
		}
		if all := did[[]run.AppState](t)(r.box.Fake.State(t.Context())); all[0].State == run.Healthy {
			t.Fatal("both sides run")
		}
	}
}
