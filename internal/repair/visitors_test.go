package repair_test

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
)

type oneRun struct {
	repair.Runs
	run runs.SkillRun
}

func (o oneRun) Get(context.Context, string) (runs.SkillRun, error) { return o.run, nil }

func TestARunOfAVisitorIsNotHandedToTheAgent(t *testing.T) {
	t.Parallel()
	svc := repair.New(repair.Deps{Runs: oneRun{run: runs.SkillRun{ID: "run_1", Skill: "public/poll", CallerKind: skills.CallerVisitor, Status: runs.StatusFailed, Failure: &skills.Failure{Message: "typed by a stranger"}}}})
	if _, err := svc.Repair(t.Context(), "run_1"); !errors.Is(err, repair.ErrNotFailed) {
		t.Fatal(err)
	}
}
