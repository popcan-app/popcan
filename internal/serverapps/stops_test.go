package serverapps_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

var moments = []string{"before", "during", "after"}

// scene is one kind of job: what is there before it and how it begins.
type scene struct {
	kind  serverapps.JobKind
	set   func(r *rig)
	begin func(r *rig) serverapps.ServerJob
}

func order(f func(m *serverapps.Manager, ctx context.Context, app string, by serverapps.By) (serverapps.ServerJob, error)) func(r *rig) serverapps.ServerJob {
	return func(r *rig) serverapps.ServerJob {
		return did[serverapps.ServerJob](r.t)(f(r.m, r.t.Context(), app, owner))
	}
}

// slower is version 1 with another setting: another image would be an update.
func slower() string {
	return strings.Replace(version("1"), "    environment:", "    stop_grace_period: 20s\n    environment:", 1)
}

var scenes = []scene{
	{serverapps.Install, func(*rig) {}, func(r *rig) serverapps.ServerJob { return r.apply(version("1")) }},
	{serverapps.Change, func(r *rig) { r.installed(version("1")) }, func(r *rig) serverapps.ServerJob { return r.apply(slower()) }},
	{serverapps.Start, func(r *rig) {
		r.installed(version("1"))
		r.ended(order((*serverapps.Manager).Stop)(r).ID)
	}, order((*serverapps.Manager).Start)},
	{serverapps.Stop, func(r *rig) { r.installed(version("1")) }, order((*serverapps.Manager).Stop)},
	{serverapps.Restart, func(r *rig) { r.installed(version("1")) }, order((*serverapps.Manager).Restart)},
	{serverapps.Remove, func(r *rig) { r.installed(version("1")) }, func(r *rig) serverapps.ServerJob {
		return did[serverapps.ServerJob](r.t)(r.m.Remove(r.t.Context(), app, true, owner))
	}},
}

// notBuilt are the kinds whose steps are still empty, from the files of their tests.
var (
	notBuilt  = slices.Concat(slices.Collect(maps.Keys(copiesNotBuilt)), slices.Collect(maps.Keys(updatesNotBuilt)), movesNotBuilt, arrangesNotBuilt)
	allScenes = slices.Concat(scenes, copyScenes, updateScenes, moveScenes, awayScenes)
)

// cut begins a job, stops the server at one moment for good and starts it anew.
func (r *rig) cut(step serverapps.Step, when string, begin func(r *rig) serverapps.ServerJob) serverapps.ServerJob {
	r.t.Helper()
	r.server()
	ctx, stop := context.WithCancel(context.Background())
	var hit atomic.Bool
	r.m.Hook(func(s serverapps.Step, w string) {
		if s == step && w == when {
			hit.Store(true)
			stop()
		}
	})
	j := begin(r)
	r.m.Run(ctx)
	if !hit.Load() {
		r.t.Fatalf("the job never came %s %s", when, step)
	}
	if left := did[serverapps.ServerJob](r.t)(r.m.Job(r.t.Context(), j.ID)); left.Status != serverapps.JobRunning {
		r.t.Fatalf("the job ended without a server: %+v", left)
	}
	r.server()
	r.serve()
	return r.ended(j.ID)
}

func TestAJobOutlivesTheServerAtEveryStep(t *testing.T) {
	t.Parallel()
	for kind, steps := range serverapps.Steps {
		if slices.Contains(notBuilt, kind) {
			continue
		}
		at := slices.IndexFunc(allScenes, func(s scene) bool { return s.kind == kind })
		if at < 0 {
			t.Errorf("%s has no scene", kind)
			continue
		}
		s := allScenes[at]
		for _, step := range steps {
			for _, when := range moments {
				t.Run(string(kind)+" "+when+" "+string(step), func(t *testing.T) {
					t.Parallel()
					r := started(t)
					s.set(r)
					key := ""
					if kind != serverapps.Install {
						key = r.secret("KEY")
					}
					j := r.cut(step, when, s.begin)
					if kind != serverapps.Reclaim || step != serverapps.StepCheck {
						r.sound()
					}
					if step == serverapps.StepCheck {
						if j.Status != serverapps.JobFailed || j.Code != serverapps.CodeInterrupted {
							t.Fatalf("%+v", j)
						}
						if slices.Contains([]serverapps.JobKind{serverapps.Install, serverapps.Change}, kind) {
							c := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), app))
							a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Draft.Hash}, owner))
							j = r.ended(a.Job.ID)
						} else {
							j = r.ended(s.begin(r).ID)
						}
						r.sound()
					}
					if j.Status != serverapps.JobDone || j.Code != "" {
						t.Fatalf("%+v", j)
					}
					if kind != serverapps.Install && kind != serverapps.Remove && kind != serverapps.PutAway && r.secret("KEY") != key {
						t.Fatal("the password of the app changed")
					}
				})
			}
		}
	}
}

func TestGoingBackOutlivesTheServerToo(t *testing.T) {
	t.Parallel()
	ends := run.ServiceState{State: run.Failing, Exit: 1}
	for _, x := range []struct {
		name string
		set  func(r *rig)
		plan string
		want serverapps.State
	}{
		{"a change of an app that ran", func(r *rig) { r.installed(version("1")) }, "2", serverapps.Running},
		{"a change of a stopped app", func(r *rig) {
			r.installed(version("1"))
			r.ended(order((*serverapps.Manager).Stop)(r).ID)
		}, "2", serverapps.Stopped},
	} {
		for _, when := range moments {
			t.Run(x.name+" "+when, func(t *testing.T) {
				t.Parallel()
				r := started(t)
				x.set(r)
				was := r.row()
				r.box.ill(r.draft(version(x.plan)).Plan.Hash, ends)
				j := r.cut("back", when, func(r *rig) serverapps.ServerJob { return r.apply(version(x.plan)) })
				r.sound()
				if j.Status != serverapps.JobBack || j.Code != serverapps.CodeEnded || r.row().Plan != was.Plan || r.row().State != string(x.want) {
					t.Fatalf("%+v %+v", j, r.row())
				}
			})
		}
	}
	for _, when := range moments {
		t.Run("an installation "+when, func(t *testing.T) {
			t.Parallel()
			r := started(t)
			r.box.fail("start", run.ErrMemory)
			j := r.cut("back", when, func(r *rig) serverapps.ServerJob { return r.apply(version("1")) })
			r.sound()
			if j.Status != serverapps.JobBack || j.Code != serverapps.CodeMemory || r.row().State != string(serverapps.Draft) {
				t.Fatalf("%+v %+v", j, r.row())
			}
		})
	}
}

func TestTheOwnerStopsAJobAtEveryStepBeforeTheTruthChanges(t *testing.T) {
	t.Parallel()
	for _, s := range scenes {
		for _, step := range serverapps.Steps[s.kind] {
			t.Run(string(s.kind)+" "+string(step), func(t *testing.T) {
				t.Parallel()
				r := started(t)
				s.set(r)
				was := serverapps.Draft
				if s.kind != serverapps.Install {
					was = serverapps.State(r.row().State)
				}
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
				late := s.kind == serverapps.Stop || s.kind == serverapps.Restart || s.kind == serverapps.Remove || step == serverapps.StepSweep
				if late {
					if !errors.Is(err, serverapps.ErrState) || j.Status != serverapps.JobDone {
						t.Fatalf("%v %+v", err, j)
					}
					return
				}
				r.sound()
				if err != nil || j.Status != serverapps.JobBack || j.Code != serverapps.CodeStopped || r.row().State != string(was) {
					t.Fatalf("%v %+v %+v", err, j, r.row())
				}
			})
		}
	}
}
