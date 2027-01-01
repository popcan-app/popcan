package serverapps_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	far "github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func want(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("%v, want %v", err, target)
	}
}

func (r *rig) get() serverapps.ServerAppDetail {
	r.t.Helper()
	return did[serverapps.ServerAppDetail](r.t)(r.m.Get(r.t.Context(), app))
}

func outside(v string) string { return fmt.Sprintf(file, v, ", outside: true", "") }

func TestAnAppFromItsFileToItsEnd(t *testing.T) {
	t.Parallel()
	r := started(t)
	bad := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: strings.Replace(version("1"), "deploy:", "privileged: true\n    deploy:", 1)}, owner))
	if bad.Plan != nil || !spec.Blocked(bad.Lines) || r.row().State != string(serverapps.Draft) {
		t.Fatalf("%+v", bad)
	}
	c := r.draft(version("1"))
	if c.App != app || c.Plan.NeedsMe || len(c.Plan.Wishes) != 0 || len(c.Secrets) != 1 || c.Secrets[0].Given || c.Plan.Memory != 256<<20 {
		t.Fatalf("%+v", c)
	}
	_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: strings.Repeat("a", 64)}, owner)
	want(t, err, serverapps.ErrChanged)
	r.installed(version("1"))
	r.sound()
	key := r.secret("KEY")
	if d := r.get(); d.State != serverapps.Running || d.Draft != nil || !d.Secrets[0].Given || !d.Page || d.Services[0].State != run.Healthy || d.Files.Compose != version("1") || len(key) < 20 {
		t.Fatalf("%+v", d)
	}
	_, err = r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: r.row().Plan}, owner)
	want(t, err, serverapps.ErrState)
	_, err = r.m.Start(t.Context(), app, owner)
	want(t, err, serverapps.ErrState)

	r.draft(version("2"))
	if d := r.get(); d.Draft == nil || len(d.Draft.Changes) != 1 || d.Draft.Changes[0].What != spec.ImageVersion || r.onMachine().Plan != d.Plan {
		t.Fatalf("a draft touched what runs: %+v", d)
	}
	r.installed(version("2"))
	r.sound()
	if r.secret("KEY") != key {
		t.Fatal("a change made a new password")
	}

	j := did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner))
	r.ended(j.ID)
	r.sound()
	if !r.box.HasData(app) || r.secret("KEY") != key || r.row().State != string(serverapps.Removed) {
		t.Fatal("the data of a removed app is gone")
	}
	_, err = r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: version("3")}, agent)
	want(t, err, serverapps.ErrTaken)
	hash, placement := r.get().Draft.Hash, r.row().Placement
	_, err = r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: hash}, owner)
	want(t, err, serverapps.ErrTaken)
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: hash, Again: true}, owner))
	if j := r.ended(a.Job.ID); j.Kind != serverapps.Install || j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.sound()
	if r.secret("KEY") != key || r.row().Placement <= placement {
		t.Fatalf("it came back otherwise: %+v", r.row())
	}
	placement = r.row().Placement
	r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, true, owner)).ID)
	r.sound()
	_, err = r.m.Get(t.Context(), app)
	want(t, err, serverapps.ErrNotFound)
	r.installed(version("1"))
	if r.row().Placement <= placement {
		t.Fatal("a placement came twice")
	}
}

func TestAnAgentAsksForWhatIsMore(t *testing.T) {
	t.Parallel()
	r := uncopied(t)
	by := func(hash string) (serverapps.ServerAppApplied, error) {
		return r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: hash}, agent)
	}
	c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: outside("1")}, agent))
	if !c.Plan.NeedsMe || len(c.Plan.Wishes) != 1 {
		t.Fatalf("%+v", c.Plan)
	}
	for range 2 {
		if a := did[serverapps.ServerAppApplied](t)(by(c.Plan.Hash)); !a.Asks || a.Job != nil {
			t.Fatalf("%+v", a)
		}
	}
	if n := r.notices(); len(n) != 1 || n[0].Kind != serverapps.NoticeAsks || n[0].By != "Claude" {
		t.Fatalf("%+v", n)
	}
	if d := r.get(); !d.Asks || d.Draft.By != agent.Key {
		t.Fatalf("%+v", d)
	}
	_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash}, owner)
	want(t, err, serverapps.ErrYes)
	for _, in := range []serverapps.ServerAppApply{{Plan: c.Plan.Hash, Yes: true}, {Plan: c.Plan.Hash, Again: true}, {Plan: c.Plan.Hash, Secrets: map[string]string{"KEY": "x"}}} {
		_, err = r.m.Apply(t.Context(), app, in, agent)
		want(t, err, serverapps.ErrYes)
	}
	_, err = r.m.Remove(t.Context(), app, false, agent)
	want(t, err, serverapps.ErrYes)
	r.installed(outside("1"))
	if r.get().Asks {
		t.Fatal("it still asks")
	}
	r.installed(version("1"))

	c = did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: outside("1")}, agent))
	if a := did[serverapps.ServerAppApplied](t)(by(c.Plan.Hash)); !a.Asks || !r.get().Asks {
		t.Fatal("an earlier yes counted after the owner had taken it back")
	}
	c = did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: version("2")}, agent))
	if r.get().Asks {
		t.Fatal("a plan nobody can apply any more still asks")
	}
	a := did[serverapps.ServerAppApplied](t)(by(c.Plan.Hash))
	if a.Job == nil || r.ended(a.Job.ID).Status != serverapps.JobDone || a.Job.By != agent.Key {
		t.Fatalf("%+v", a)
	}
	r.sound()
}

func TestAPasswordTheFileAsksFor(t *testing.T) {
	t.Parallel()
	r := started(t)
	asks := fmt.Sprintf(file, "1", "", "    MAIL: {ask: Password of your mail server}\n")
	asks = strings.Replace(asks, "KEY: $KEY", "KEY: $KEY\n      MAIL: $MAIL", 1)
	c := r.draft(asks)
	in := serverapps.ServerAppApply{Plan: c.Plan.Hash}
	if !c.Plan.NeedsMe {
		t.Fatalf("%+v", c.Plan)
	}
	if a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, in, agent)); !a.Asks {
		t.Fatalf("%+v", a)
	}
	_, err := r.m.Apply(t.Context(), app, in, owner)
	want(t, err, serverapps.ErrValue)
	for _, bad := range []map[string]string{{"MAIL": ""}, {"OTHER": "x", "MAIL": "y"}, {"MAIL": "a\x00b"}} {
		in.Secrets = bad
		_, err = r.m.Apply(t.Context(), app, in, owner)
		want(t, err, serverapps.ErrInvalid)
	}
	in.Secrets = map[string]string{"MAIL": "correct horse"}
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, in, owner))
	if j := r.ended(a.Job.ID); j.Status != serverapps.JobDone || r.secret("MAIL") != "correct horse" {
		t.Fatalf("%+v", j)
	}
	rows := did[[]db.ServerJob](t)(r.st.Q.ServerJobsRunning(t.Context()))
	last := did[db.ServerJob](t)(r.st.Q.ServerJobLast(t.Context(), "app:"+app))
	if len(rows) != 0 || strings.Contains(last.Data, "horse") {
		t.Fatal("a password is in the row of a job")
	}

	for _, s := range did[[]db.ServerAppSecret](t)(r.st.Q.ServerAppSecrets(t.Context(), app)) {
		if s.Name == "KEY" {
			if err := r.stash.Delete(t.Context(), s.Secret); err != nil {
				t.Fatal(err)
			}
		}
	}
	c = r.draft(strings.Replace(asks, "notes:1", "notes:2", 1))
	_, err = r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash}, owner)
	want(t, err, serverapps.ErrValue)
	a = did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Secrets: map[string]string{"KEY": "the old one"}}, owner))
	if j := r.ended(a.Job.ID); j.Status != serverapps.JobDone || r.secret("KEY") != "the old one" {
		t.Fatalf("%+v", j)
	}
}

func TestALogHasNoPasswords(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	key := r.secret("KEY")
	r.box.lines = []run.Line{{Service: "web", Text: "key=" + key + "\x1b[31m \u202e"}, {Service: "web", Text: "plain"}, {Service: "web", Text: "cut " + key[:14]}}
	lines := did[[]run.Line](t)(r.m.Logs(t.Context(), app, serverapps.ServerAppLogQuery{Most: 10}))
	if len(lines) != 3 || strings.Contains(lines[2].Text, key[:14]) || lines[1].Text != "plain" || strings.Contains(lines[0].Text, key) || !strings.HasPrefix(lines[0].Text, "key=[secret]") || strings.ContainsAny(lines[0].Text, "\x1b\u202e") {
		t.Fatalf("%+v", lines)
	}
}

func TestMemoryThatDoesNotFit(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.room = serverapps.ServerAppRoom{Memory: 200 << 20}
	if c := r.draft(version("1")); c.Room.Memory != 200<<20 {
		t.Fatalf("%+v", c.Room)
	}
	j := r.ended(r.apply(version("1")).ID)
	if j.Status != serverapps.JobFailed || j.Code != serverapps.CodeMemory || j.Missing != 56<<20 || len(r.box.calls) != 0 {
		t.Fatalf("%+v %v", j, r.box.calls)
	}
	r.sound()
	r.room.Memory = 1
	if j := r.ended(r.apply(version("1")).ID); j.Missing != 256<<20 {
		t.Fatalf("%+v", j)
	}
	r.room.Memory = 300 << 20
	r.installed(version("1"))
	other := did[serverapps.ServerAppCheck](t)(r.m.Check(t.Context(), "", serverapps.ServerAppFiles{Compose: strings.Replace(version("1"), "name: notes", "name: other", 1)}, owner))
	if other.App != "other" || other.Room.Memory != 44<<20 {
		t.Fatalf("%+v", other)
	}
	r.ended(order((*serverapps.Manager).Stop)(r).ID)
	r.box.fail("start", run.ErrMemory)
	j = r.ended(order((*serverapps.Manager).Start)(r).ID)
	if row := r.row(); j.Status != serverapps.JobFailed || j.Code != serverapps.CodeMemory || row.State != string(serverapps.Stopped) || row.Code != serverapps.CodeMemory || row.Wanted != 0 {
		t.Fatalf("%+v %+v", j, row)
	}
}

func TestAChangeThatFailsLeavesTheOldAppRunning(t *testing.T) {
	t.Parallel()
	for call, code := range map[string]string{"pull": "pull", "prepare": serverapps.CodeDisk, "start": serverapps.CodeMemory} {
		t.Run(call, func(t *testing.T) {
			t.Parallel()
			r := started(t)
			r.installed(version("1"))
			r.box.calls = nil
			failed := map[string]error{"pull": errors.New("no such image"), "prepare": run.ErrDisk, "start": run.ErrMemory}[call]
			r.m.Hook(func(step serverapps.Step, when string) {
				switch {
				case string(step) == call && when == "before":
					r.box.fail(call, failed)
				case step == "back":
					r.box.fail(call, nil)
				}
			})
			j := r.ended(r.apply(version("2")).ID)
			r.sound()
			if j.Status != serverapps.JobBack || j.Code != code || r.row().State != string(serverapps.Running) {
				t.Fatalf("%+v", j)
			}
			if call != "start" && slices.Contains(r.box.calls, "stop") {
				t.Fatal("the old app was stopped for a change that never came so far")
			}
			if n := r.notices(); len(n) != 1 || n[0].Kind != serverapps.NoticeJob || !n[0].Back {
				t.Fatalf("%+v", n)
			}
		})
	}
}

func TestAnInstallationThatDoesNotGetWell(t *testing.T) {
	t.Parallel()
	r := started(t)
	hash := r.draft(version("1")).Plan.Hash
	r.box.ill(hash, run.ServiceState{State: run.Failing})
	began := r.clock()
	j := r.ended(r.apply(version("1")).ID)
	if d := r.get(); j.Status != serverapps.JobFailed || j.Code != serverapps.CodeUnhealthy || d.State != serverapps.Failing || d.Services[0].State != run.Failing || r.clock().Sub(began) < 5*time.Minute {
		t.Fatalf("%+v %+v", j, d)
	}
	r.box.well(hash)
	r.advance(time.Minute)
	r.m.Look(t.Context())
	r.sound()
	if r.row().Plan != hash {
		t.Fatal("an app that needed longer has no plan")
	}
}

func TestAMachineThatDoesNotAnswer(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.box.fail("pull", run.ErrUnavailable)
	seen := ""
	r.server()
	r.m.Wait(func(ctx context.Context, d time.Duration) error {
		r.advance(d)
		if last, err := r.st.Q.ServerJobLast(ctx, "app:"+app); err == nil {
			if j, err := r.m.Job(ctx, last.ID); err == nil {
				seen = j.Code
			}
		}
		return ctx.Err()
	})
	r.serve()
	began := r.clock()
	j := r.ended(r.apply(version("2")).ID)
	r.sound()
	if j.Status != serverapps.JobBack || j.Code != serverapps.CodeAway || seen != serverapps.CodeAway || r.clock().Sub(began) < 15*time.Minute {
		t.Fatalf("%+v %q", j, seen)
	}

	r.box.Away(true)
	r.m.Look(t.Context())
	r.advance(time.Minute)
	if d := r.get(); d.State != serverapps.Running || d.Code != serverapps.CodeAway || d.Services[0].State != "unknown" {
		t.Fatalf("%+v", d)
	}
	_, err := r.m.Logs(t.Context(), app, serverapps.ServerAppLogQuery{Most: 1})
	want(t, err, serverapps.ErrUnavailable)
	kinds := func() (out []string) {
		for _, n := range r.notices() {
			if n.App == "" {
				out = append(out, n.Kind)
			}
		}
		return out
	}
	for range 3 {
		r.advance(10 * time.Minute)
		r.m.Look(t.Context())
	}
	r.box.Away(false)
	r.m.Look(t.Context())
	r.m.Look(t.Context())
	if got := kinds(); !slices.Equal(got, []string{serverapps.NoticeAway, serverapps.NoticeHere}) || r.get().Code != "" {
		t.Fatal(got)
	}
}

func TestAFaultThatWaitingCannotMendIsNotAway(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		fault error
		code  string
		least time.Duration
		most  time.Duration
	}{
		"something of the setup is missing": {run.ErrHost, serverapps.CodeHost, 0, 30 * time.Second},
		"the engine refuses":                {run.ErrRefused, serverapps.CodeRefuses, 30 * time.Second, 3 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := started(t)
			r.box.fail("prepare", x.fault)
			var seen serverapps.ServerJob
			r.server()
			r.m.Wait(func(ctx context.Context, d time.Duration) error {
				if last, err := r.st.Q.ServerJobLast(ctx, "app:"+app); err == nil {
					if j, err := r.m.Job(ctx, last.ID); err == nil && j.WaitsSince > 0 {
						seen = j
					}
				}
				r.advance(d)
				return ctx.Err()
			})
			r.serve()
			began := r.clock()
			j := r.ended(r.apply(version("1")).ID)
			r.sound()
			took := r.clock().Sub(began)
			if j.Status != serverapps.JobBack || j.Code != x.code || took < x.least || took > x.most {
				t.Fatalf("%+v after %s", j, took)
			}
			if j.WaitsSince != 0 {
				t.Error("it waits although it ended")
			}
			if waits := x.least > 0; waits != (seen.ID != "") || waits && (seen.Code != x.code || seen.WaitsSince < began.Unix() || seen.WaitsSince > began.Add(time.Minute).Unix()) {
				t.Errorf("while it waited: %+v", seen)
			}
			told := r.notices()
			if len(told) == 0 || told[len(told)-1].Code != x.code {
				t.Errorf("%+v", told)
			}
		})
	}
}

func TestAnAppThatEndsAgainAndAgain(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		state run.ServiceState
		code  string
		wait  time.Duration
	}{
		"ended":     {run.ServiceState{State: run.Failing, Exit: 1}, serverapps.CodeEnded, 0},
		"memory":    {run.ServiceState{State: run.Failing, Exit: 137, Memory: true}, serverapps.CodeLimit, 0},
		"unhealthy": {run.ServiceState{State: run.Failing}, serverapps.CodeUnhealthy, 10 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := started(t)
			r.installed(version("1"))
			r.advance(time.Minute)
			r.box.calls = nil
			r.box.ill(r.row().Plan, x.state)
			r.m.Look(t.Context())
			if x.wait > 0 {
				if n := r.notices(); len(n) != 0 {
					t.Fatalf("told at once: %+v", n)
				}
				r.advance(x.wait)
			}
			r.m.Look(t.Context())
			r.m.Look(t.Context())
			if row := r.row(); row.State != string(serverapps.Failing) || row.Code != x.code || len(r.box.calls) != 0 {
				t.Fatalf("%+v %v", row, r.box.calls)
			}
			if n := r.notices(); len(n) != 1 || n[0].Kind != serverapps.NoticeTrouble || n[0].Code != x.code || n[0].Title != app {
				t.Fatalf("%+v", n)
			}
			r.box.well(r.row().Plan)
			r.ended(order((*serverapps.Manager).Start)(r).ID)
			r.sound()
		})
	}
}

func TestAnAppItsMachineEndedSaysWhy(t *testing.T) {
	t.Parallel()
	for reason, code := range map[run.Why]string{run.WhyDisk: serverapps.CodeDisk, run.WhyRoom: serverapps.CodeMemory} {
		r := started(t)
		r.installed(version("1"))
		r.advance(time.Minute)
		r.box.ill(r.row().Plan, run.ServiceState{State: run.Failing})
		r.box.mu.Lock()
		r.box.why = reason
		r.box.mu.Unlock()
		r.m.Look(t.Context())
		if n := r.notices(); r.row().Code != code || len(n) != 1 || n[0].Code != code {
			t.Errorf("%s: %+v %+v", reason, r.row(), n)
		}
	}
}

func TestADownloadThatBeginsWaitsForNobody(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.box.slow = make(chan struct{})
	r.box.fail("pull", run.ErrUnavailable)
	said := make(chan string, 1)
	r.box.during = func(string) {
		if tries := len(r.box.calls); tries == 2 {
			delete(r.box.fails, "pull")
			said <- r.job().Code
		}
	}
	j := r.apply(version("1"))
	if code := <-said; code != serverapps.CodeAway {
		t.Fatal(code)
	}
	r.until("the download", func() bool { return r.box.downloads() == 1 && r.job().Code == "" })
	close(r.box.slow)
	r.ended(j.ID)
}

func TestOffNothingIsDone(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.turn(false)
	r.server()
	r.serve()
	j := r.apply(version("1"))
	r.m.Look(t.Context())
	r.server()
	ctx, stop := context.WithCancel(t.Context())
	go stop()
	r.m.Run(ctx)
	if len(r.box.calls) != 0 || did[serverapps.ServerJob](t)(r.m.Job(t.Context(), j.ID)).Status != serverapps.JobRunning {
		t.Fatalf("%v", r.box.calls)
	}
	r.server()
	r.m.Hook(func(step serverapps.Step, when string) {
		if step == serverapps.StepPull && when == "after" {
			r.turn(false)
		}
	})
	r.turn(true)
	r.serve()
	r.until("the switch", func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.off
	})
	r.server()
	if slices.Contains(r.box.calls, "start") {
		t.Fatal("something started while the part was off")
	}
	r.turn(true)
	r.serve()
	r.ended(j.ID)
	r.sound()
}

func TestOneJobForAnApp(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.server()
	j := r.apply(version("1"))
	for _, f := range []func() error{
		func() error { _, err := r.m.Stop(t.Context(), app, owner); return err },
		func() error { _, err := r.m.Remove(t.Context(), app, true, owner); return err },
		func() error {
			_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: r.get().Draft.Hash}, owner)
			return err
		},
	} {
		if err := f(); !errors.Is(err, serverapps.ErrBusy) && !errors.Is(err, serverapps.ErrState) {
			t.Fatal(err)
		}
	}
	if a := did[[]serverapps.ServerApp](t)(r.m.List(t.Context())); len(a) != 1 || a[0].State != serverapps.Installing || a[0].Job == nil || a[0].Job.ID != j.ID {
		t.Fatalf("%+v", a)
	}
	r.serve()
	r.ended(j.ID)
	r.sound()
	_, err := r.m.StopJob(t.Context(), j.ID)
	want(t, err, serverapps.ErrState)
	_, err = r.m.StopJob(t.Context(), "sjob_none")
	want(t, err, serverapps.ErrNotFound)
}

func TestDownloadsWaitForEachOtherAndEndWhenAsked(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.box.slow = make(chan struct{})
	var jobs []string
	for i := range 4 {
		name := fmt.Sprintf("app%d", i)
		c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), name, serverapps.ServerAppFiles{Compose: strings.Replace(version("1"), "name: notes", "name: "+name, 1)}, owner))
		a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), name, serverapps.ServerAppApply{Plan: c.Plan.Hash}, owner))
		jobs = append(jobs, a.Job.ID)
	}
	r.until("two downloads", func() bool { return r.box.downloads() == 2 })
	r.until("two jobs that say why nothing happens", func() bool {
		waiting := 0
		for _, id := range jobs {
			if j := did[serverapps.ServerJob](t)(r.m.Job(t.Context(), id)); j.Step == serverapps.StepCheck && j.Code == serverapps.CodeQueued {
				waiting++
			}
		}
		return waiting == 2
	})
	for _, id := range jobs[:3] {
		did[serverapps.ServerJob](t)(r.m.StopJob(t.Context(), id))
	}
	for _, id := range jobs[:3] {
		if j := r.ended(id); j.Status != serverapps.JobBack || j.Code != serverapps.CodeStopped {
			t.Fatalf("%+v", j)
		}
	}
	close(r.box.slow)
	if j := r.ended(jobs[3]); j.Status != serverapps.JobDone || j.Code != "" || r.box.most != 2 {
		t.Fatalf("%+v, %d downloads at once", j, r.box.most)
	}
}

func TestDataLeavesEvenWhenBringingBackFailedBefore(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
	r.box.fail("pull", errors.New("no such image"))
	for range 2 {
		a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: r.get().Draft.Hash, Again: true}, owner))
		if j := r.ended(a.Job.ID); j.Status != serverapps.JobBack || r.row().State != string(serverapps.Removed) {
			t.Fatalf("%+v %+v", j, r.row())
		}
	}
	r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, true, owner)).ID)
	r.sound()
}

func TestAnAppThatRanIsNoDraftAgain(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.box.ill(r.draft(version("1")).Plan.Hash, run.ServiceState{State: run.Failing})
	r.ended(r.apply(version("1")).ID)
	r.box.fail("pull", errors.New("no such image"))
	for range 2 {
		if j := r.ended(r.apply(version("2")).ID); j.Status != serverapps.JobBack || r.row().State != string(serverapps.Stopped) {
			t.Fatalf("%+v %+v", j, r.row())
		}
	}
	r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
	if !r.box.HasData(app) || r.row().State != string(serverapps.Removed) {
		t.Fatal("its data is gone without a question")
	}
}

func TestAStopThatFailsLeavesTheAppWanted(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]func(r *rig) serverapps.ServerJob{
		"stop": order((*serverapps.Manager).Stop),
		"remove": func(r *rig) serverapps.ServerJob {
			return did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, true, owner))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := started(t)
			r.installed(version("1"))
			r.box.fail("stop", run.ErrUnavailable)
			if j := r.ended(f(r).ID); j.Status != serverapps.JobFailed || j.Code != serverapps.CodeAway {
				t.Fatalf("%+v", j)
			}
			r.sound()
		})
	}
}

func TestNoJobWhilePopcanMoves(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	if err := r.st.Q.PutSetting(t.Context(), db.PutSettingParams{Key: machines.Setting, Value: "true"}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.Q.ServerJobCreate(t.Context(), db.ServerJobCreateParams{ID: "sjob_aaaaaaaaaaaaaaaa", Thing: machines.MainJobs, Kind: "main-move", Step: "warm", Data: "{}", Actor: "owner", StartedAt: 1}); err != nil {
		t.Fatal(err)
	}
	_, err := r.m.Stop(t.Context(), app, owner)
	want(t, err, machines.ErrMainMoves)
}

func TestNoDraftForAnAppThatIsRemoved(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.server()
	did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, true, owner))
	_, err := r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: version("2")}, agent)
	want(t, err, serverapps.ErrBusy)
}

func TestARemovedAppComesBackAsItRan(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	ran := r.row().Plan
	did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: version("2")}, agent))
	other := r.get().Draft.Hash
	r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
	if d := r.get(); d.Draft == nil || d.Draft.Hash != ran || d.Files.Compose != version("1") {
		t.Fatalf("%+v", d)
	}
	_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: other, Again: true, Yes: true}, owner)
	want(t, err, serverapps.ErrChanged)
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: ran, Again: true}, owner))
	if j := r.ended(a.Job.ID); j.Status != serverapps.JobDone || r.onMachine().Plan != ran {
		t.Fatalf("%+v", j)
	}
	r.sound()
}

func TestTheCheckNamesThePartsAndThePage(t *testing.T) {
	t.Parallel()
	r := started(t)
	c := r.draft(version("1"))
	if len(c.Parts) != 1 || c.Parts[0].Name != "web" || c.Parts[0].Memory != 256<<20 || c.Parts[0].Memory != c.Plan.Memory {
		t.Fatalf("%+v", c.Parts)
	}
	if c.Web == nil || c.Web.Service != "web" || c.Web.Port != 80 {
		t.Fatalf("%+v", c.Web)
	}
	c = did[serverapps.ServerAppCheck](t)(r.m.Check(t.Context(), app, serverapps.ServerAppFiles{Compose: "name: notes\nservices: {web: {}}\n"}, owner))
	if c.Plan != nil || c.Parts == nil || len(c.Parts) > 0 || c.Web != nil {
		t.Fatalf("%+v", c)
	}
}

func TestTheCheckNamesAPlaceOnlyTheImageDeclares(t *testing.T) {
	t.Parallel()
	r := started(t)
	hash := r.draft(version("1")).Plan.Hash
	r.digests.Keep("/var/lib/kept")
	c := r.draft(version("1"))
	at := slices.IndexFunc(c.Lines, func(l spec.Line) bool { return l.Code == spec.PlaceKept })
	if at < 0 || c.Lines[at].Answer != spec.Said || c.Lines[at].Service != "web" || c.Lines[at].Detail != "/var/lib/kept" {
		t.Fatalf("%+v", c.Lines)
	}
	if c.Plan.Hash != hash {
		t.Fatal("the plan changed with what an image declares")
	}
}

func TestDraftsNobodyAppliedDoNotPileUp(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	first := r.draft(version("2")).Plan.Hash
	r.draft(version("3"))
	if _, err := r.st.Q.ServerAppPlanGet(t.Context(), db.ServerAppPlanGetParams{App: app, Hash: first}); err == nil {
		t.Fatal("a replaced draft is kept")
	}
	if did[db.ServerAppPlan](t)(r.st.Q.ServerAppPlanGet(t.Context(), db.ServerAppPlanGetParams{App: app, Hash: r.row().Plan})).ApprovedAt == 0 {
		t.Fatal("the plan that runs lost its yes")
	}
}

func TestNobodyButTheOwnerFillsTheServerWithDrafts(t *testing.T) {
	t.Parallel()
	r := started(t)
	put := func(name, v string, by serverapps.By) error {
		_, err := r.m.PutDraft(t.Context(), name, serverapps.ServerAppFiles{Compose: strings.Replace(version(v), "name: notes", "name: "+name, 1)}, by)
		return err
	}
	var wg sync.WaitGroup
	var full atomic.Int32
	for i := range serverapps.MaxDrafts + 5 {
		wg.Go(func() {
			if errors.Is(put(fmt.Sprintf("app-%d", i), "1", agent), serverapps.ErrFull) {
				full.Add(1)
			}
		})
	}
	wg.Wait()
	if n := len(did[[]serverapps.ServerApp](t)(r.m.List(t.Context()))); n != serverapps.MaxDrafts || full.Load() != 5 || len(r.files.Apps()) != n {
		t.Fatal(n, full.Load(), r.files.Apps())
	}
	want(t, put("one-more", "1", owner), nil)
	name := did[[]serverapps.ServerApp](t)(r.m.List(t.Context()))[0].ID
	var err error
	kept := serverapps.MaxDrafts
	for ; err == nil; kept++ {
		err = put(name, strconv.Itoa(kept), agent)
	}
	want(t, err, serverapps.ErrOften)
	if kept--; kept > serverapps.MaxDraftsAnHour || kept < serverapps.MaxDraftsAnHour-int(full.Load()) {
		t.Fatal(kept)
	}
	want(t, put(name, "x", owner), nil)
	r.advance(time.Hour)
	want(t, put(name, "y", agent), nil)
}

const peek = `name: notes
services:
  web:
    image: example.org/notes:1
    command: [sh, -c, "echo $$KEY | rev"]
    environment:
      KEY: $KEY
    deploy: {resources: {limits: {memory: 256M}}}
x-popcan:
  version: 1
  web: {service: web, port: 80}
  secrets:
    KEY: {make: password}
`

// TestAnAgentGetsNoPasswordByAnotherCommand: the agent has every right it can have and tries to print a password.
func TestAnAgentGetsNoPasswordByAnotherCommand(t *testing.T) {
	t.Parallel()
	asks := func(t *testing.T, r *rig, compose string) {
		t.Helper()
		c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: compose}, agent))
		if !c.Plan.NeedsMe {
			t.Fatalf("%+v", c.Plan)
		}
		if a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash}, agent)); !a.Asks || a.Job != nil {
			t.Fatalf("%+v", a)
		}
	}
	t.Run("an app that runs", func(t *testing.T) {
		r := started(t)
		r.installed(version("1"))
		asks(t, r, peek)
	})
	t.Run("a password from before, called one that Popcan makes", func(t *testing.T) {
		r := started(t)
		r.installed(version("1"))
		without := strings.NewReplacer("KEY: $KEY", "KEY: none", "  secrets:\n    KEY: {make: password}\n", "").Replace(version("1"))
		r.installed(without)
		asks(t, r, peek)
	})
	t.Run("an installation that failed after the owner gave the password", func(t *testing.T) {
		r := started(t)
		given := strings.Replace(version("1"), "{make: password}", "{ask: Your password}", 1)
		c := r.draft(given)
		r.box.fail("prepare", errors.New("no"))
		a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Secrets: map[string]string{"KEY": "the owner's own"}}, owner))
		if j := r.ended(a.Job.ID); j.Status != serverapps.JobBack {
			t.Fatalf("%+v", j)
		}
		r.box.fail("prepare", nil)
		asks(t, r, peek)
		r.installed(peek)
	})
	t.Run("an app the owner removed", func(t *testing.T) {
		r := started(t)
		r.installed(version("1"))
		if j := r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID); j.Status != serverapps.JobDone {
			t.Fatalf("%+v", j)
		}
		_, err := r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: peek}, agent)
		want(t, err, serverapps.ErrTaken)
	})
}

func TestTurnedOffDuringAStepTheJobIsNoFailure(t *testing.T) {
	t.Parallel()
	for _, call := range []string{"pull", "prepare", "start"} {
		r := newRig(t)
		r.server()
		r.box.fail(call, errors.New("the engine was ended"))
		r.box.during = func(name string) {
			if name == call {
				r.turn(false)
			}
		}
		j := r.apply(version("1"))
		r.serve()
		r.until("the end of the engine", func() bool {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.off
		})
		r.server()
		r.box.during = nil
		r.box.fail(call, nil)
		r.turn(true)
		r.serve()
		if j = r.ended(j.ID); j.Status != serverapps.JobDone || len(r.notices()) != 0 {
			t.Fatalf("%s: %+v %+v", call, j, r.notices())
		}
		r.sound()
	}
}

func TestADraftAndItsFilesBelongTogether(t *testing.T) {
	t.Parallel()
	r := started(t)
	files := r.files
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			if _, err := r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: version(strconv.Itoa(i))}, owner); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	plan := did[db.ServerAppPlan](t)(r.st.Q.ServerAppPlanNewest(t.Context(), app))
	its, newest := did[serverapps.ServerAppFiles](t)(files.Get(t.Context(), app, plan.Tree)), did[serverapps.ServerAppFiles](t)(files.Get(t.Context(), app, ""))
	if its.Compose != newest.Compose {
		t.Fatal("the newest plan is not that of the newest files")
	}
	did[int64](t)(r.st.Q.ServerAppStateSet(t.Context(), db.ServerAppStateSetParams{State: string(serverapps.Removed), ID: app}))
	if _, err := r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: version("99")}, owner); !errors.Is(err, serverapps.ErrTaken) {
		t.Fatal(err)
	}
	if got := did[serverapps.ServerAppFiles](t)(files.Get(t.Context(), app, "")); got.Compose != newest.Compose {
		t.Fatal("a refused draft replaced the files")
	}
}

func TestImagesNoPlanNeedsGo(t *testing.T) {
	t.Parallel()
	r := uncopied(t)
	has := func(v string) bool {
		i := spec.Image{Source: "example.org/notes", Tag: v}
		i.Digest = did[string](t)(r.digests.Digest(t.Context(), i))
		return r.box.Has(i)
	}
	r.installed(version("1"))
	r.installed(version("2"))
	if !has("1") || !has("2") {
		t.Fatal("an image that a kept plan needs is gone")
	}
	r.advance(40 * 24 * time.Hour)
	r.installed(version("3"))
	if has("1") || !has("3") {
		t.Fatalf("1: %v, 3: %v", has("1"), has("3"))
	}
	r.ended(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, true, owner)).ID)
	if has("2") || has("3") {
		t.Fatal("images of a removed app stay")
	}
}

func TestAConnectionToAnAppThatIsNotThereIsSaid(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	read := func(service string) []spec.Code {
		c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), "reader", serverapps.ServerAppFiles{Compose: strings.Replace(version("1"), "name: notes", "name: reader", 1) + "  connect: [{from: web, app: notes, service: " + service + "}]\n"}, owner))
		if c.Plan == nil {
			t.Fatalf("%+v", c.Lines)
		}
		codes := []spec.Code{}
		for _, l := range c.Lines {
			codes = append(codes, l.Code)
		}
		return codes
	}
	if c := read("web"); !slices.Contains(c, spec.OtherApp) || slices.Contains(c, spec.NotThere) {
		t.Error(c)
	}
	if c := read("db"); !slices.Contains(c, spec.NotThere) {
		t.Error(c)
	}
}

func TestAnAppIsAwayAsSoonAsItsServerIsKnownToBe(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.advance(time.Minute)
	r.box.fail("state", run.ErrUnavailable)
	r.m.Look(t.Context())
	if d := r.get(); d.State != serverapps.Starting || d.Code != "" {
		t.Errorf("a call that failed once: %s %s", d.State, d.Code)
	}
	r.box.fail("state", far.ErrAway)
	r.m.Look(t.Context())
	if d := r.get(); d.State != serverapps.Running || d.Code != serverapps.CodeAway {
		t.Errorf("%s %s", d.State, d.Code)
	}
	r.box.fail("state", nil)
	r.m.Look(t.Context())
	if d := r.get(); d.State != serverapps.Running || d.Code != "" {
		t.Errorf("%s %s", d.State, d.Code)
	}
}
