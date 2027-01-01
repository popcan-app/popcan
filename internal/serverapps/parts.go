package serverapps

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// CodeNotBuilt is a step this version of Popcan has no work for.
	CodeNotBuilt = "not-built"
	// CodeDiffers is a move whose two sides were not the same at the end.
	CodeDiffers = "differs"
	// CodeCopy is a copy that could not be made, read or put back.
	CodeCopy = "copy"
	// CodeBefore is an app of the same name with data that is on the machine already.
	CodeBefore = "before"
	// CodeTaken is a shared folder that has something in it on the other machine.
	CodeTaken = "shared-taken"
	// CodeDiskAway is an app whose disk is not connected. One that should run starts by itself when the disk is back.
	CodeDiskAway = "disk-away"
	// CodeDiskTrouble is the same for a disk that is connected and cannot be used. Only answers have it.
	CodeDiskTrouble = "disk-trouble"
	// CodeDiskLeft is an app that did not go to a disk with files of an app of its name.
	CodeDiskLeft = "disk-left"
	// CodePlaceAway is a copy whose places could not be reached.
	CodePlaceAway = "place-away"
)

// ErrNotBuilt: this version of Popcan cannot do it yet. Nothing was changed.
var ErrNotBuilt = errors.New("serverapps: this version of Popcan cannot do this yet")

// part is a kind of job with a file of its own. Each may leave out what it has no use for.
type part struct {
	// heavy jobs share the two places of a machine with installations.
	heavy bool
	// single jobs run one after another on a machine. One that had begun when the server stopped waits for no other.
	single bool
	// perform does w.step. It can be repeated, and the server can end at any moment in it.
	perform func(ctx context.Context, w *work) error
	// failed says what a failure of w.step means: back to what was, with undo, or an end with what the app is then. Nil
	// leaves the app as it was before the job. A failure of the last step never comes here: that job is done.
	failed func(w *work, err error) (back bool, o *outcome)
	// undo can be repeated and waits for a machine as long as it takes. w.step is where the job failed.
	undo func(ctx context.Context, w *work) (*outcome, error)
	// after is what the app is when all steps are done, nil when a step wrote it down.
	after func(w *work) *outcome
	// canStop says whether the owner can still ask for the way back at a step.
	canStop func(step Step) bool
	// truth is the step that changes the truth. A wish to stop that comes during it is too late.
	truth Step
}

// partOf answers false for the kinds of job.go.
func partOf(kind JobKind) (part, bool) {
	switch kind {
	case Copy:
		return copyPart(), true
	case Restore:
		return restorePart(), true
	case Update:
		return updatePart(), true
	case Downgrade:
		return downgradePart(), true
	case Move:
		return movePart(), true
	case Reclaim:
		return reclaimPart(), true
	case PutAway:
		return putAwayPart(), true
	case Arrange:
		return arrangePart(), true
	}
	return part{}, false
}

// arrangePart leaves the work to the arranger, which only a job knows. Such a job is never heavy and goes on to its end.
func arrangePart() part {
	return part{
		perform: func(ctx context.Context, w *work) error {
			err := w.m.arranger.part().perform(ctx, w)
			if steps := Steps[Arrange]; err != nil || w.step != steps[len(steps)-1] {
				return err
			}
			return w.arrangedNow(ctx)
		},
		failed: func(w *work, err error) (bool, *outcome) {
			if f := w.m.arranger.part().failed; f != nil {
				return f(w, err)
			}
			return false, nil
		},
		undo: func(ctx context.Context, w *work) (*outcome, error) {
			if f := w.m.arranger.part().undo; f != nil {
				return f(ctx, w)
			}
			return nil, ErrNotBuilt
		},
		after: func(w *work) *outcome {
			if f := w.m.arranger.part().after; f != nil {
				return f(w)
			}
			return nil
		},
	}
}

// orderPart writes a job of a part down. What runs is not told to stop or start: the steps do that.
func (m *Manager) orderPart(ctx context.Context, app string, kind JobKind, by By, fill func(q *db.Queries, now db.ServerApp, d *jobData) error, states ...State) (ServerJob, error) {
	return m.write(ctx, app, kind, by, func(q *db.Queries, now db.ServerApp) (jobData, error) {
		ok := now.Plan != ""
		for _, s := range states {
			if ok && s == State(now.State) {
				d := jobData{Plan: now.Plan, Old: now.Plan, Placement: now.Placement, Wanted: now.Wanted == 1, Was: s}
				err := fill(q, now, &d)
				return d, err
			}
		}
		return jobData{}, ErrState
	})
}

var partCodes = []struct {
	err  error
	code string
}{
	{ErrNotBuilt, CodeNotBuilt},
	{ErrPlaceAway, CodePlaceAway},
	{ErrCopy, CodeCopy},
	{ErrNoData, CodeNoData},
	{carry.ErrRoom, CodeDisk},
	{carry.ErrDiffers, CodeDiffers},
	{run.ErrBefore, CodeBefore},
	{errTaken, CodeTaken},
	{run.ErrAway, CodeDiskAway},
	{run.ErrGone, CodeNoData},
	{run.ErrLeft, CodeDiskLeft},
}
