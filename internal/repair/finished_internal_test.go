package repair

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

// nobody fails the test whenever the repair reaches past its classes.
type nobody struct {
	Skills
	Agent
	t *testing.T
}

func (n nobody) Get(context.Context, string) (skills.Skill, error) {
	n.t.Fatal("the skill was read for a repair")
	return skills.Skill{}, nil
}

func (n nobody) Check(context.Context, string) error {
	n.t.Fatal("the agent was asked")
	return nil
}

type tries struct{ n int }

func (r *tries) RetryAt(context.Context, string, time.Time) bool { r.n++; return true }
func (r *tries) Seed() string                                    { return "seed" }

func TestLocalAndUnscheduledTransientFailuresStayWithTheOwner(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	n := nobody{t: t}
	retry := &tries{}
	s := New(Deps{Q: st.Q, Skills: n, Agent: n, Retry: retry})
	for _, r := range []runs.SkillRun{
		{ID: "run_1", Ref: "promo#claim", Skill: "promo", CallerKind: "task", CallerID: "task_1", TaskID: "task_1", Status: runs.StatusFailed, Failure: &skills.Failure{Kind: "error", Class: skills.ClassLocal}},
		{ID: "run_2", Ref: "promo#claim", Skill: "promo", CallerKind: "widget", CallerID: "w", Status: runs.StatusFailed, Failure: &skills.Failure{Kind: "error", Class: skills.ClassTransient}},
		{ID: "run_3", Ref: "promo#load", Skill: "promo", CallerKind: skills.CallerSource, CallerID: "promo#load", Status: runs.StatusFailed, Failure: &skills.Failure{Kind: "error", Class: skills.ClassTransient}},
		{ID: "run_4", Ref: "promo#load", Skill: "promo", CallerKind: skills.CallerSource, CallerID: "promo#load", Status: runs.StatusFailed, Failure: &skills.Failure{Kind: "error", Class: skills.ClassLocal}},
	} {
		s.finished(r)
	}
	if retry.n != 0 {
		t.Fatalf("%d retries of runs that are not a schedule's or need the owner", retry.n)
	}
	if rows, _ := st.Q.ListRepairRetries(t.Context()); len(rows) != 0 {
		t.Fatalf("%+v", rows)
	}
}
