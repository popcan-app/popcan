package repair

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

// quiet is a skill nobody may repair here: reading it fails, so a break ends where the repair would start.
type quiet struct {
	Skills
	effect bool
}

func (quiet) Get(context.Context, string) (skills.Skill, error) {
	return skills.Skill{}, errors.New("no skill")
}

func (q quiet) RunSteps(context.Context, string, string) ([]skills.RecordedStep, bool, error) {
	return []skills.RecordedStep{{Step: 1, Name: "send", OK: true, Effect: q.effect}}, false, nil
}

func (quiet) FixApplied(context.Context, string, string) (skills.SkillApply, []skills.FileDiff, bool) {
	return skills.SkillApply{}, nil, false
}

type booker struct {
	mu  sync.Mutex
	at  []time.Time
	off bool
}

func (b *booker) RetryAt(_ context.Context, _ string, at time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.off {
		return false
	}
	b.at = append(b.at, at)
	return true
}

func (b *booker) Seed() string { return "seed" }

func (b *booker) calls() []time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]time.Time(nil), b.at...)
}

type regressions struct {
	mu  sync.Mutex
	got []Report
}

func (r *regressions) Report(_ context.Context, x Report) {
	r.mu.Lock()
	r.got = append(r.got, x)
	r.mu.Unlock()
}

func (r *regressions) n() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.got)
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

var at0 = time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)

func failedTask(id, class string) runs.SkillRun {
	return runs.SkillRun{
		ID: id, Ref: "promo#claim", Skill: "promo", CallerKind: "task", CallerID: "task_1", TaskID: "task_1", Status: runs.StatusFailed,
		Failure: &skills.Failure{Ref: "promo#claim", Kind: "error", Class: class},
	}
}

func TestOnlyABookedRetryKeepsTheOwnerUninformed(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	retry := &booker{}
	sk := &quiet{}
	now := at0
	s := New(Deps{Q: st.Q, Skills: sk, Retry: retry, Now: func() time.Time { return now }})
	ctx := t.Context()
	r := failedTask("run_1", skills.ClassTransient)
	s.finished(r)
	if !s.Retrying(ctx, r) {
		t.Fatal("a booked retry is not seen")
	}
	if s.Retrying(ctx, failedTask("run_0", skills.ClassTransient)) {
		t.Fatal("another run's retry counts")
	}
	retry.off = true
	r = failedTask("run_2", skills.ClassTransient)
	s.finished(r)
	if s.Retrying(ctx, r) {
		t.Fatal("a retry the tasks refused keeps the notice back")
	}
	retry.off = false
	sk.effect = true
	r = failedTask("run_3", skills.ClassTransient)
	s.finished(r)
	if s.Retrying(ctx, r) {
		t.Fatal("a run that sent keeps the notice back")
	}
	sk.effect = false
	_ = st.Q.PutRepairRetry(ctx, db.PutRepairRetryParams{TaskID: "task_1", Skill: "promo", Ref: "promo#claim", Run: "run_3", Attempts: EscalateAttempts, FirstAt: now.Add(-EscalateAfter - time.Minute).Unix(), NextAt: now.Unix()})
	r = failedTask("run_4", skills.ClassTransient)
	s.finished(r)
	if s.Retrying(ctx, r) {
		t.Fatal("a failure that escalated keeps the notice back")
	}
	r = failedTask("run_5", skills.ClassTransient)
	r.CallerKind, r.TaskID = "widget", ""
	s.finished(r)
	if s.Retrying(ctx, r) {
		t.Fatal("a widget's run is retrying")
	}
}

func TestAnOfflineServerEscalatesAfterADay(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	now := at0
	s := New(Deps{Q: st.Q, Skills: quiet{}, Retry: &booker{}, Now: func() time.Time { return now }})
	for _, h := range []string{"a.example.com", "b.example.com", "c.example.com"} {
		s.Offline().Reach(h, false)
	}
	ctx := t.Context()
	put := func(first time.Duration) {
		_ = st.Q.PutRepairRetry(ctx, db.PutRepairRetryParams{TaskID: "task_1", Skill: "promo", Ref: "promo#claim", Run: "run_0", Attempts: 10, FirstAt: now.Add(-first).Unix(), NextAt: now.Unix()})
	}
	put(EscalateAfter + time.Hour)
	r := failedTask("run_1", skills.ClassTransient)
	s.finished(r)
	if !s.Retrying(ctx, r) {
		t.Fatal("an offline server escalated within a day")
	}
	put(EscalateOffline + time.Minute)
	r = failedTask("run_2", skills.ClassTransient)
	s.finished(r)
	if s.Retrying(ctx, r) {
		t.Fatal("an offline server never escalates")
	}
}

func TestABreakOrALocalFailureEndsAWaitingRetry(t *testing.T) {
	t.Parallel()
	for _, class := range []string{skills.ClassBreak, skills.ClassLocal} {
		st := openStore(t)
		s := New(Deps{Q: st.Q, Skills: quiet{}, Retry: &booker{}, Now: func() time.Time { return at0 }})
		s.finished(failedTask("run_1", skills.ClassTransient))
		if rows, _ := st.Q.ListRepairRetries(t.Context()); len(rows) != 1 {
			t.Fatalf("%s: %+v", class, rows)
		}
		s.finished(failedTask("run_2", class))
		if rows, _ := st.Q.ListRepairRetries(t.Context()); len(rows) != 0 {
			t.Fatalf("a %s failure left the retry: %+v", class, rows)
		}
	}
}

func TestRetriesComeBackAfterARestartAndANewSchedule(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	now := at0
	first := &booker{}
	s := New(Deps{Q: st.Q, Skills: quiet{}, Retry: first, Now: func() time.Time { return now }})
	s.finished(failedTask("run_1", skills.ClassTransient))
	booked := first.calls()
	if len(booked) != 1 {
		t.Fatalf("%v", booked)
	}
	s.Restore(t.Context())
	if got := first.calls(); len(got) != 2 || got[1].Unix() != booked[0].Unix() {
		t.Fatalf("a new schedule lost the retry: %v", got)
	}
	again := &booker{}
	s2 := New(Deps{Q: st.Q, Skills: quiet{}, Retry: again, Now: func() time.Time { return now }, Runs: noRuns{}})
	s2.Start(t.Context())
	t.Cleanup(func() { _ = s2.Close() })
	if got := again.calls(); len(got) != 1 || got[0].Unix() != booked[0].Unix() {
		t.Fatalf("a restart lost the retry: %v", got)
	}
}

type noRuns struct{ Runs }

func (noRuns) OnFinish(func(runs.SkillRun)) {}

func fixedRepair(t *testing.T, q *db.Queries, finished time.Time) runs.SkillRun {
	t.Helper()
	f := &skills.Failure{Ref: "promo#claim", Checkpoint: "promos", Kind: "ui-timeout", TreeHash: "old"}
	if err := q.InsertRepair(t.Context(), db.InsertRepairParams{ID: "rep_1", Skill: "promo", Ref: "promo#claim", Signature: f.Signature(), Tree: "old", Run: "run_0", Status: StatusRunning, CreatedAt: finished.Unix() - 60}); err != nil {
		t.Fatal(err)
	}
	if err := q.FinishRepair(t.Context(), db.FinishRepairParams{ID: "rep_1", Status: StatusFixed, FixedTree: "new", FinishedAt: finished.Unix(), Watch: Watch}); err != nil {
		t.Fatal(err)
	}
	return runs.SkillRun{Ref: "promo#claim", Skill: "promo", CallerKind: "widget", Status: runs.StatusFailed, Failure: f}
}

func watching(t *testing.T, q *db.Queries) db.Repair {
	t.Helper()
	row, err := q.GetRepair(t.Context(), "rep_1")
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func TestTheWatchSkipsRunsOfTheOldCode(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	rep := &regressions{}
	s := New(Deps{Q: st.Q, Skills: quiet{}, Reports: rep, Now: func() time.Time { return at0 }})
	old := fixedRepair(t, st.Q, at0)
	old.ID, old.StartedAt = "run_1", at0.Unix()-30
	s.watch(t.Context(), old)
	late := old
	late.ID, late.StartedAt = "run_2", at0.Unix()+30
	s.watch(t.Context(), late)
	early := runs.SkillRun{ID: "run_3", Ref: "promo#claim", Skill: "promo", CallerKind: "widget", Status: runs.StatusDone, StartedAt: at0.Unix() - 30}
	s.watch(t.Context(), early)
	if row := watching(t, st.Q); row.RegressedAt != 0 || row.Watch != Watch || rep.n() != 0 {
		t.Fatalf("a run of the old code counted: %+v %d", row, rep.n())
	}
	done := early
	done.ID, done.StartedAt = "run_4", at0.Unix()
	s.watch(t.Context(), done)
	if row := watching(t, st.Q); row.Watch != Watch-1 {
		t.Fatalf("a run of the fix was not watched: %+v", row)
	}
	f := *old.Failure
	f.TreeHash = "new"
	again := old
	again.ID, again.StartedAt, again.Failure = "run_5", at0.Unix()+60, &f
	s.watch(t.Context(), again)
	if row := watching(t, st.Q); row.RegressedAt == 0 || rep.n() != 1 {
		t.Fatalf("the fix broke the same way unseen: %+v", row)
	}
}

func TestRunsFinishingTogetherEachEndOneWatch(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	s := New(Deps{Q: st.Q, Skills: quiet{}, Now: func() time.Time { return at0 }})
	fixedRepair(t, st.Q, at0)
	var wg sync.WaitGroup
	for i := range 2 * Watch {
		wg.Go(func() {
			s.watch(t.Context(), runs.SkillRun{ID: "run_" + string(rune('a'+i)), Ref: "promo#claim", Skill: "promo", CallerKind: "widget", Status: runs.StatusDone, StartedAt: at0.Unix() + 1})
		})
	}
	wg.Wait()
	if row := watching(t, st.Q); row.Watch != 0 {
		t.Fatalf("%d runs left to watch", row.Watch)
	}
}
