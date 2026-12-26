package serverapps_test

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

func TestTwoInstallationsNeverTakeTheSameRoom(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.room = serverapps.ServerAppRoom{Memory: 400 << 20, Disk: 1 << 40}
	r.box.slow = make(chan struct{})
	var asking atomic.Bool
	r.rooming = func() {
		if !asking.CompareAndSwap(false, true) {
			t.Error("two jobs look for room at once")
		}
		time.Sleep(20 * time.Millisecond)
		asking.Store(false)
	}
	r.server()
	jobs := []string{}
	for _, name := range []string{"a", "b"} {
		c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), name, serverapps.ServerAppFiles{Compose: named(name)}, owner))
		jobs = append(jobs, did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), name, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job.ID)
	}
	r.serve()
	state := func(id string) serverapps.ServerJob { return did[serverapps.ServerJob](t)(r.m.Job(t.Context(), id)) }
	r.until("one to be refused and one to download", func() bool {
		return r.box.downloads() > 0 && slices.ContainsFunc(jobs, func(id string) bool { return state(id).Status != serverapps.JobRunning })
	})
	if n := r.box.downloads(); n != 1 {
		t.Fatal("downloads:", n)
	}
	c := did[serverapps.ServerAppCheck](t)(r.m.Check(t.Context(), "", serverapps.ServerAppFiles{Compose: named("c")}, owner))
	if c.Room.Memory != 144<<20 {
		t.Errorf("the room does not count an installation: %d", c.Room.Memory>>20)
	}
	close(r.box.slow)
	done, short := 0, 0
	for _, id := range jobs {
		switch j := r.ended(id); {
		case j.Status == serverapps.JobDone:
			done++
		case j.Code == serverapps.CodeMemory && j.Step == serverapps.StepCheck && j.Missing == 112<<20:
			short++
		default:
			t.Errorf("%+v", j)
		}
	}
	if done != 1 || short != 1 {
		t.Error(done, short)
	}
}

func TestAJobKeepsTheRoomItMayGoBackTo(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.room = serverapps.ServerAppRoom{Memory: 1 << 30, Disk: 1 << 40}
	r.server()
	var left atomic.Int64
	r.m.Hook(func(s serverapps.Step, when string) {
		if s != serverapps.StepStop || when != "after" {
			return
		}
		c, err := r.m.Check(context.Background(), "", serverapps.ServerAppFiles{Compose: named("other")}, owner)
		if err != nil {
			t.Error(err)
		}
		left.Store(c.Room.Memory)
	})
	r.serve()
	r.installed(version("1"))
	r.installed(strings.Replace(version("1"), "256M", "64M", 1))
	if got := left.Load(); got != 768<<20 {
		t.Errorf("%d MiB are free while the app may go back", got>>20)
	}
}

func TestASlowStartIsNoFailure(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.advance(time.Minute)
	hash := r.row().Plan
	r.box.ill(hash, run.ServiceState{State: run.Failing})
	r.is(app, serverapps.Failing, serverapps.CodeUnhealthy)
	r.advance(9 * time.Minute)
	r.turn(false)
	r.m.Look(t.Context())
	r.turn(true)
	r.advance(2 * time.Minute)
	r.m.Look(t.Context())
	if told := r.troubles(); len(told) != 0 {
		t.Fatalf("the time went on while the part was off: %+v", told)
	}
	r.box.ill(hash, run.ServiceState{State: run.Starting})
	r.is(app, serverapps.Starting, "")
	r.box.ill(hash, run.ServiceState{State: run.Failing})
	r.is(app, serverapps.Failing, serverapps.CodeUnhealthy)
	r.advance(11 * time.Minute)
	r.m.Look(t.Context())
	if told := r.troubles(); len(told) != 1 || told[0].Code != serverapps.CodeUnhealthy {
		t.Errorf("%+v", told)
	}
}

func TestTheLastLinesAreThoseOfThePartThatEnded(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.advance(time.Minute)
	r.box.mu.Lock()
	r.box.lines = []run.Line{{Service: "web", Text: "a retired value"}, {Service: "db", Text: "shutting down"}}
	r.box.says = func(s *run.AppState) {
		at := time.Unix(1_800_000_000, 0)
		s.State, s.Why = run.Failing, run.WhyEnded
		s.Services = []run.ServiceState{
			{Service: "db", State: run.Stopped, Exit: 143, Since: at.Add(time.Second)}, {Service: "web", State: run.Stopped, Exit: 1, Since: at}, {Service: "once", State: run.Stopped, Since: at.Add(-time.Minute)},
		}
	}
	r.box.mu.Unlock()
	r.is(app, serverapps.Failing, serverapps.CodeEnded)
	if told := r.troubles(); len(told) != 1 || !slices.Equal(told[0].Log, []string{"a retired value"}) {
		t.Errorf("%+v", told)
	}
}

func TestAnAppWhosePageAnswersRunsWithoutAPart(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.advance(time.Minute)
	r.box.mu.Lock()
	r.box.lines = []run.Line{{Service: "web", Text: "fine"}, {Service: "proxy", Text: "no such port"}}
	r.box.says = func(s *run.AppState) {
		s.Services = append(s.Services, run.ServiceState{Service: "once", State: run.Stopped}, run.ServiceState{Service: "proxy", State: run.Failing, Exit: 1})
	}
	r.box.mu.Unlock()
	r.is(app, serverapps.Running, serverapps.CodePart)
	r.advance(11 * time.Minute)
	r.m.Look(t.Context())
	if told := r.troubles(); len(told) != 1 || told[0].Code != serverapps.CodePart || !slices.Equal(told[0].Log, []string{"no such port"}) {
		t.Errorf("%+v", told)
	}
	r.box.mu.Lock()
	r.box.says = func(s *run.AppState) {
		s.Services = append(s.Services, run.ServiceState{Service: "once", State: run.Stopped})
	}
	r.box.mu.Unlock()
	r.is(app, serverapps.Running, "")
}

func TestARegistryIsAskedAgainForImages(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		err   error
		code  string
		pulls int
	}{{run.ErrRegistry, serverapps.CodeRegistry, 3}, {devices.ErrDownload, string(serverapps.StepPull), 3}, {run.ErrRegistryLimit, serverapps.CodeRegistryLimit, 1}} {
		r := started(t)
		r.box.fail("pull", x.err)
		j := r.ended(r.apply(version("1")).ID)
		r.box.mu.Lock()
		calls := slices.DeleteFunc(slices.Clone(r.box.calls), func(c string) bool { return c != "pull" })
		r.box.mu.Unlock()
		if j.Code != x.code || len(calls) != x.pulls {
			t.Errorf("%+v %v", j, calls)
		}
		r.sound()
	}
}
