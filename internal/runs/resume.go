package runs

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/popcan-app/popcan/internal/skills"
)

var ErrResume = errors.New("runs: this run cannot be resumed")

type Recorder interface {
	Authorize(ctx context.Context, c skills.Caller, slug, name string) (skills.Grant, error)
	RunSteps(ctx context.Context, wk, run string) (steps []skills.RecordedStep, outside bool, err error)
}

// Resuming is the request that goes on with a run on the current approved version. Finished steps give their
// recorded results, and one that paid, sent or deleted is never run again: ErrResume when that cannot be promised.
func Resuming(ctx context.Context, sk Recorder, c skills.Caller, label string, old SkillRun, from int) (Request, error) {
	g, err := sk.Authorize(ctx, c, old.Skill, old.Function)
	if err != nil {
		return Request{}, err
	}
	risky := slices.ContainsFunc(g.Function.Risk, func(r string) bool { return r == "pays" || r == "sends" || r == "deletes" })
	var steps []skills.RecordedStep
	outside := false
	if old.Work != "" {
		steps, outside, err = sk.RunSteps(ctx, old.Work, old.ID)
		if err != nil && risky {
			return Request{}, ErrResume
		}
	} else if risky {
		return Request{}, ErrResume
	}
	if outside {
		return Request{}, fmt.Errorf("%w: it paid, sent or deleted outside a step", ErrResume)
	}
	at, err := skills.ResumeFrom(steps, from)
	if err != nil {
		return Request{}, fmt.Errorf("%w: a step at or after %d paid, sent or deleted", ErrResume, max(from, 1))
	}
	return Request{
		Ref: old.Ref, Params: old.Params, Caller: c, CallerLabel: label, Profile: old.Profile, Display: old.Display, TaskID: old.TaskID, KeptFor: old.TaskID, Event: old.Event,
		Resume: &skills.Resume{From: at, Steps: steps}, ResumeOf: old.ID, ForTask: old.ForTask,
	}, nil
}
