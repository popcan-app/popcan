package serverapps

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// outcome is what an app is after a job.
type outcome struct {
	state  State
	code   string
	wanted bool
}

func (w *work) before() *outcome {
	if w.kind == Install {
		return &outcome{state: w.d.Was, wanted: w.d.Wanted}
	}
	return nil
}

func (w *work) after() *outcome {
	if p, ok := partOf(w.kind); ok && p.after != nil {
		return p.after(w)
	}
	switch w.kind {
	case Start, Restart:
		return &outcome{state: Running, wanted: true}
	case Stop:
		return &outcome{state: Stopped}
	case Remove:
		return &outcome{state: Removed}
	}
	return nil
}

func (w *work) codeOf(err error) string {
	for _, x := range []struct {
		err  error
		code string
	}{
		{errStopped, CodeStopped},
		{errAway, CodeAway},
		{errMemory, CodeMemory},
		{run.ErrMemory, CodeMemory},
		{run.ErrDisk, CodeDisk},
		{errDisk, CodeDisk},
		{ErrValue, CodeValue},
		{run.ErrPlacement, CodePlacement},
		{errLimit, CodeLimit},
		{errEnded, CodeEnded},
		{errUnhealthy, CodeUnhealthy},
		{errElsewhere, CodeElsewhere},
		{ErrLost, CodeLost},
		{errPlan, CodeUnreadable},
		{spec.ErrPlan, CodeUnreadable},
		{ErrStorage, CodeStorage},
	} {
		if errors.Is(err, x.err) {
			if x.code == CodeStorage && storageAway(err) {
				return CodeStorageAway
			}
			return x.code
		}
	}
	for _, x := range slices.Concat(shelfCodes, partCodes) {
		if errors.Is(err, x.err) {
			return x.code
		}
	}
	return string(w.step)
}

// ran says that the app started and is not well, which its log explains.
func ran(err error) bool {
	return errors.Is(err, errLimit) || errors.Is(err, errEnded) || errors.Is(err, errUnhealthy)
}

// failed ends the job, or writes down that it goes back.
func (w *work) failed(ctx context.Context, err error) (over bool, _ error) {
	code := w.codeOf(err)
	w.d.Waits = ""
	if code != CodeStopped {
		w.m.o.Log.Warn("a job of a server app failed", "app", w.app, "kind", string(w.kind), "step", string(w.step), "err", err)
	}
	if w.log = nil; ran(err) {
		w.log = w.m.last(ctx, w.d.Machine, w.app)
	}
	p, ok := partOf(w.kind)
	if ok && w.step != StepSweep {
		back, o := false, (*outcome)(nil)
		if p.failed != nil {
			back, o = p.failed(w, err)
		}
		if !back {
			return true, w.end(ctx, JobFailed, code, o)
		}
		w.d.Back = code
		return false, w.save(ctx)
	}
	switch {
	case w.step == StepSweep:
		return true, w.end(ctx, JobDone, "", nil)
	case code == CodeStopped || w.kind == Change && w.step != StepCheck:
	case w.kind == Install && w.step != StepCheck && !ran(err):
	case w.kind == Install && ran(err):
		return true, w.end(ctx, JobFailed, code, &outcome{state: Failing, code: code, wanted: true})
	case w.kind == Install || w.kind == Change:
		return true, w.end(ctx, JobFailed, code, w.before())
	case w.kind == Start && code == CodeMemory && w.d.Was == Failing && w.waiting(ctx):
		return true, w.end(ctx, JobFailed, code, &outcome{state: Failing, code: code, wanted: true})
	case (w.kind == Start || w.kind == Restart) && (code == CodeMemory || code == CodeNoData):
		return true, w.end(ctx, JobFailed, code, &outcome{state: Stopped, code: code})
	case w.kind == Start || w.kind == Restart:
		return true, w.end(ctx, JobFailed, code, &outcome{state: Failing, code: code, wanted: true})
	case w.step == StepStop:
		return true, w.end(ctx, JobFailed, code, &outcome{state: w.d.Was, wanted: w.d.Wanted})
	default:
		return true, w.end(ctx, JobFailed, code, nil)
	}
	w.d.Back = code
	return false, w.save(ctx)
}

// waiting says that the machine starts the app by itself once there is room.
func (w *work) waiting(ctx context.Context) bool {
	st, err := w.m.stateOf(ctx, w.d.Machine, w.app)
	return err == nil && st != nil && st.Why == run.WhyRoom
}

// untouched is a first installation on another machine that made nothing there yet. Its end needs no word of that machine,
// so the owner can choose another one at once.
func (w *work) untouched() bool {
	return w.kind == Install && w.d.Was == Draft && w.d.Machine != "" && (w.step == StepCheck || w.step == StepPull)
}

// undo brings back what was there before the job. It can be repeated and waits for the machine as long as it takes.
func (w *work) undo(ctx context.Context) error {
	if err := w.m.at(ctx, "back", "before"); err != nil {
		return err
	}
	if p, ok := partOf(w.kind); ok {
		return w.undoPart(ctx, p)
	}
	o, status := &outcome{}, JobBack
	var err error
	untouched := w.untouched()
	if !untouched && (w.kind != Change || !w.d.Wanted) {
		err = w.halt(ctx)
	}
	if err == nil {
		err = w.m.at(ctx, "back", "during")
	}
	switch {
	case w.kind == Install:
		o.state = Draft
		switch w.d.Was {
		case Removed:
			o.state = Removed
		case Failing, Stopped:
			o.state = Stopped
		}
		switch {
		case err != nil || untouched:
		case o.state == Draft:
			// Nobody has used it. A first start that was cut short leaves data the next try could not go on with.
			if err = w.wipe(ctx); err == nil {
				err = w.endBuckets(ctx, true)
			}
		default:
			err = w.drop(ctx)
		}
	case w.kind == Start:
		o.state = Stopped
	case !w.d.Wanted:
		o.state = Stopped
		if err == nil {
			err = w.old(ctx)
		}
	default:
		o.state, o.wanted = Running, true
		if err == nil {
			err = w.start(ctx, w.d.Old)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	err = w.off(ctx, err)
	if errors.Is(err, errOff) {
		return err
	}
	if err != nil {
		w.m.o.Log.Warn("a server app did not come back as it was", "app", w.app, "err", err)
		o.state, o.code, o.wanted = Failing, w.codeOf(err), w.kind == Change
		if !ran(err) {
			status = JobFailed
		}
	}
	if err := w.m.at(ctx, "back", "after"); err != nil {
		return err
	}
	return w.end(ctx, status, w.d.Back, o)
}

func (w *work) undoPart(ctx context.Context, p part) error {
	var o *outcome
	err := ErrNotBuilt
	if p.undo != nil {
		o, err = p.undo(ctx, w)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	status := JobBack
	if err = w.off(ctx, err); errors.Is(err, errOff) {
		return err
	}
	if err != nil {
		w.m.o.Log.Warn("a server app did not come back as it was", "app", w.app, "err", err)
		status = JobFailed
	}
	if err := w.m.at(ctx, "back", "after"); err != nil {
		return err
	}
	return w.end(ctx, status, w.d.Back, o)
}

func (w *work) old(ctx context.Context) error {
	p, err := w.plan(ctx, w.d.Old)
	if err != nil {
		return err
	}
	return w.ready(ctx, p)
}

func (w *work) end(ctx context.Context, status JobStatus, code string, o *outcome) error {
	w.d.Waits = ""
	w.count()
	title, refused := w.app, false
	refold := w.comesBack() && status != JobDone
	if refold {
		if err := w.m.o.Files.Remove(ctx, w.app); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	w.m.tellPacks(ctx, w.app)
	err := w.m.o.Store.Tx(ctx, func(q *db.Queries) error {
		j, err := q.ServerJobGet(ctx, w.id)
		if err != nil {
			return err
		}
		if status == JobDone && w.kind == Start && j.Stopping == 1 {
			return errStopped
		}
		now := w.m.o.Now().Unix()
		if o != nil {
			wanted := int64(0)
			if o.wanted {
				wanted = 1
			}
			code := o.code
			if status != JobDone && o.state == Stopped && code == "" {
				was, err := q.ServerAppGet(ctx, w.app)
				if err != nil {
					return err
				}
				if isBroken(was) {
					code = was.Code
				}
			}
			if _, err := q.ServerAppWantedSet(ctx, db.ServerAppWantedSetParams{Wanted: wanted, ID: w.app}); err != nil {
				return err
			}
			if _, err := q.ServerAppStateSet(ctx, db.ServerAppStateSetParams{State: string(o.state), Code: code, Now: now, ID: w.app}); err != nil {
				return err
			}
			if o.state == Removed {
				if err := q.DeviceKeysDeleteOfApp(ctx, sql.NullString{String: w.app, Valid: true}); err != nil {
					return err
				}
			}
			if o.state == Draft {
				if _, err := q.ServerAppSeatSet(ctx, db.ServerAppSeatSetParams{ID: w.app}); err != nil {
					return err
				}
			}
			if o.state == Draft && w.d.Machine != "" {
				if _, err := q.ServerAppMachineSet(ctx, db.ServerAppMachineSetParams{ID: w.app}); err != nil {
					return err
				}
			}
		}
		if row, err := some(q.ServerAppGet(ctx, w.app)); err != nil {
			return err
		} else if row != nil {
			title, refused = row.Title, row.CardRefusedAt > 0
		}
		if refold {
			was, err := w.m.refold(ctx, q, w.d.Away.ID)
			if err != nil {
				return err
			}
			title = cmp.Or(was, title)
		}
		if _, err := q.ServerAppAwayOver(ctx, w.id); err != nil {
			return err
		}
		if _, err := q.ServerJobStep(ctx, db.ServerJobStepParams{Step: string(w.step), Data: w.d.encode(), ID: w.id}); err != nil {
			return err
		}
		_, err = q.ServerJobEnd(ctx, db.ServerJobEndParams{Status: string(status), Code: code, EndedAt: now, ID: w.id})
		return err
	})
	if err != nil {
		return err
	}
	if status != JobDone && code != CodeStopped {
		w.m.o.Tell(ctx, Notice{App: w.app, Title: title, Kind: NoticeJob, Code: code, Job: w.kind, Back: status == JobBack, Log: w.log})
	}
	if status == JobDone && w.kind == Install && title != "" {
		w.m.o.Tell(ctx, Notice{App: w.app, Title: title, Kind: NoticeReady, Refused: refused})
	}
	w.m.ring()
	return nil
}
