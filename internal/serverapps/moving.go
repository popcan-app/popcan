package serverapps

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// trialSlack is how much longer than the other machine this one waits until it believes that a trial is over.
	trialSlack = time.Minute
	movedEvery = 2 * time.Second
)

var (
	errTaken = errors.New("serverapps: a shared folder of the app has something in it on the other machine")
	errSlow  = errors.New("serverapps: the copy took too long")
)

// sooner says that a step comes before another one of the job.
func (w *work) sooner(than Step) bool {
	return slices.Index(Steps[w.kind], w.step) < slices.Index(Steps[w.kind], than)
}

func movePart() part {
	return part{
		heavy: true, perform: moves, undo: stays, canStop: untilSwitch(Move),
		failed: func(w *work, err error) (bool, *outcome) {
			if !untilSwitch(Move)(w.step) {
				return false, &outcome{state: Failing, code: w.codeOf(err), wanted: w.d.Wanted}
			}
			return w.step != StepCheck || errors.Is(err, errStopped), nil
		},
	}
}

func reclaimPart() part {
	return part{
		perform: reclaims, undo: letGo, canStop: untilSwitch(Reclaim),
		failed: func(w *work, err error) (bool, *outcome) {
			return w.step != StepCheck || errors.Is(err, errStopped), nil
		},
	}
}

// on makes every call of the work one to this side.
func (w *work) on(s carry.Slot) {
	w.d.Machine, w.d.Placement, w.d.Seat = s.Machine, s.Placement, s.Seat
}

func moves(ctx context.Context, w *work) error {
	v := w.d.Move
	if v == nil {
		return ErrInvalid
	}
	switch w.step {
	case StepCheck:
		w.on(v.From)
		if err := w.leads(ctx); err != nil {
			return err
		}
		w.on(v.To)
		return w.check(ctx)
	case StepPull:
		w.on(v.To)
		return w.pull(ctx)
	case StepPrepare:
		w.on(v.To)
		if err := w.clear(ctx); err != nil {
			return err
		}
		return w.prepare(ctx)
	case StepWarm:
		return w.warm(ctx)
	case StepStop:
		w.on(v.From)
		return w.stop(ctx)
	case StepLast:
		return w.last(ctx)
	case StepCompare:
		return w.compare(ctx)
	case StepTrial:
		return w.trial(ctx)
	case StepSwitch:
		return w.settles(ctx)
	case StepConfirm:
		return w.confirm(ctx)
	case StepSweep:
		w.on(v.To)
		return w.sweep(ctx)
	}
	return ErrInvalid
}

// leads says whether the machine the app is on answers and has the app where its row says.
func (w *work) leads(ctx context.Context) error {
	st, err := w.look(ctx)
	if err != nil {
		return err
	}
	if st == nil {
		return run.ErrNotFound
	}
	if st.Placement != w.d.Placement || st.Before {
		return run.ErrPlacement
	}
	if cmp.Or(st.Next, st.Plan) != w.d.Plan {
		// The numbers of the folders would mean others there.
		return run.ErrState
	}
	return nil
}

func isAway(err error) bool {
	return errors.Is(err, run.ErrUnavailable) || errors.Is(err, ErrUnavailable) || errors.Is(err, devices.ErrUnavailable)
}

// outOfReach is an error that the next try may not have: the machine or the disk is away.
func outOfReach(err error) bool { return isAway(err) || errors.Is(err, run.ErrAway) }

// ofMachine is an error that says nothing about the app or its data: the machine or the disk is away, or it refuses or
// lacks its setup.
func ofMachine(err error) bool {
	return errors.Is(err, errOff) || errors.Is(err, errAway) || errors.Is(err, run.ErrRefused) || errors.Is(err, run.ErrHost) || errors.Is(err, run.ErrPlacement) || errors.Is(err, run.ErrAway)
}

// awayCode is what a job says that waits for a machine because of err.
func awayCode(err error) string {
	switch {
	case errors.Is(err, run.ErrAway):
		return CodeDiskAway
	case errors.Is(err, run.ErrRefused):
		return CodeRefuses
	}
	return CodeAway
}

func (w *work) copyJob(p spec.Plan) carry.Job {
	j := carry.Job{ID: w.id, App: w.app, From: w.d.Move.From, To: w.d.Move.To}
	for _, x := range run.Parts(p) {
		j.Parts = append(j.Parts, carry.Part{Deep: x.Deep, Shared: x.Shared, Made: x.Made})
	}
	return j
}

// carrying opens both sides and does f until by. A machine that is away is asked again as long.
func (w *work) carrying(ctx context.Context, by int64, f func(ctx context.Context, c carry.Carrying) error) error {
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return err
	}
	if w.m.o.Carry == nil {
		return ErrNotBuilt
	}
	j := w.copyJob(p)
	if len(j.Parts) == 0 {
		return nil
	}
	left := time.Unix(by, 0).Sub(w.m.o.Now())
	inner, stop := context.WithTimeout(ctx, max(left, time.Second))
	defer stop()
	for {
		if !w.m.o.On(ctx) {
			return firstOf(ctx.Err(), errOff)
		}
		c, err := w.m.o.Carry.Open(inner, j)
		if err == nil {
			err = w.counted(inner, c, f)
			_ = c.Close()
		}
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err == nil:
			return w.waits(ctx, "")
		case errors.Is(err, machines.ErrNotFound):
			return ErrLost
		case errors.Is(err, errors.ErrUnsupported):
			return ErrNotBuilt
		case inner.Err() != nil || isAway(err) && w.m.o.Now().Unix() >= by:
			switch {
			case errors.Is(err, run.ErrRefused):
				return err
			case isAway(err):
				return errAway
			}
			return errSlow
		case !isAway(err):
			return err
		}
		if err := w.waits(ctx, awayCode(err)); err != nil {
			return err
		}
		if err := w.m.wait(inner, retryEvery); err != nil && ctx.Err() == nil {
			return errAway
		}
	}
}

// counted shows meanwhile how much went over, and rests when the part is turned off.
func (w *work) counted(ctx context.Context, c carry.Carrying, f func(ctx context.Context, c carry.Carrying) error) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	before, all := w.d.Move.Moved, w.d.Move.All
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		t := time.NewTicker(movedEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			if !w.m.o.On(ctx) {
				stop()
				return
			}
			n := before + c.Moved()
			w.m.mu.Lock()
			w.m.fetched[w.id] = devices.Fetched{Bytes: n, Total: max(n, all)}
			w.m.mu.Unlock()
			w.m.ring()
		}
	}()
	err := f(ctx, c)
	stop()
	<-ended
	w.d.Move.Moved = before + c.Moved()
	return err
}

func (w *work) warm(ctx context.Context) error {
	v := w.d.Move
	if v.WarmBy == 0 {
		v.WarmBy = w.m.o.Now().Add(WarmLimit).Unix()
		if err := w.save(ctx); err != nil {
			return err
		}
	}
	return w.carrying(ctx, v.WarmBy, func(ctx context.Context, c carry.Carrying) error {
		if !v.Begun {
			from, to, err := c.Sizes(ctx)
			if err != nil {
				return err
			}
			if to.Taken && !v.Based {
				return errTaken
			}
			v.All, v.Begun = from.Disk, true
			if !v.Based {
				v.Since = from.Now
			}
			// From now on what lies there is no way back any more.
			if err := w.m.o.Store.Tx(ctx, func(q *db.Queries) error {
				if err := dropWaysAt(ctx, q, w.app, v.To.Machine); err != nil {
					return err
				}
				_, err := q.ServerJobStep(ctx, db.ServerJobStepParams{Step: string(w.step), Data: w.d.encode(), ID: w.id})
				return err
			}); err != nil {
				v.Begun = false
				return err
			}
		}
		if err := w.m.at(ctx, w.step, "during"); err != nil {
			return err
		}
		return c.Warm(ctx)
	})
}

func dropWaysAt(ctx context.Context, q *db.Queries, app, machine string) error {
	rows, err := q.WaysBackOf(ctx, thingPrefix+app)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Kind == WayMove && r.Machine == machine {
			if _, err := q.WayBackDelete(ctx, r.Job); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *work) lastly(ctx context.Context) error {
	if w.d.Move.LastBy > 0 {
		return nil
	}
	w.d.Move.LastBy = w.m.o.Now().Add(LastLimit).Unix()
	return w.save(ctx)
}

func (w *work) last(ctx context.Context) error {
	if err := w.lastly(ctx); err != nil {
		return err
	}
	if err := w.carrying(ctx, w.d.Move.LastBy, func(ctx context.Context, c carry.Carrying) error {
		_, err := c.Last(ctx, w.d.Move.Since)
		return err
	}); err != nil {
		return err
	}
	return w.m.at(ctx, w.step, "during")
}

func (w *work) compare(ctx context.Context) error {
	if err := w.lastly(ctx); err != nil {
		return err
	}
	if err := w.carrying(ctx, w.d.Move.LastBy, func(ctx context.Context, c carry.Carrying) error {
		_, err := c.Compare(ctx)
		return err
	}); err != nil {
		return err
	}
	if err := w.endCarry(ctx); err != nil {
		return err
	}
	return w.m.at(ctx, w.step, "during")
}

// endCarry waits for nobody: a start ends whatever still writes, and the machines drop what was forgotten.
func (w *work) endCarry(ctx context.Context) error {
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil || w.m.o.Carry == nil {
		return err
	}
	j := w.copyJob(p)
	if len(j.Parts) == 0 {
		return nil
	}
	if err := w.m.o.Carry.End(ctx, j); err != nil && ctx.Err() == nil {
		w.m.o.Log.Info("the containers of a copy between machines stay for now", "app", w.app, "err", err)
	}
	return ctx.Err()
}

// trial leaves the app running and healthy at the new side, which ends it by itself unless it is confirmed. An app that
// the owner stopped stays off.
func (w *work) trial(ctx context.Context) error {
	v := w.d.Move
	w.on(v.To)
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return err
	}
	if err := w.ready(ctx, p); err != nil {
		return err
	}
	if !w.d.Wanted {
		return w.m.at(ctx, w.step, "during")
	}
	w.leave()
	err = w.call(ctx, func(rt run.Runtime) error {
		// Written down before each try: the answer may be lost and the app run. The order may also arrive late, so the
		// time counts from the end of the call.
		over := func(late time.Duration) { v.Trial = w.m.o.Now().Add(late + TrialTime + trialSlack).Unix() }
		over(patience)
		if err := w.save(ctx); err != nil {
			return err
		}
		err := rt.Start(ctx, w.app, v.To.Placement, TrialTime)
		over(0)
		return err
	})
	if err == nil {
		err = w.started(ctx)
	}
	if errors.Is(err, run.ErrMemory) {
		w.d.Missing = w.m.short(ctx, w.app, w.d.Machine, p)
	}
	if err != nil {
		return err
	}
	if err := w.save(ctx); err != nil {
		return err
	}
	if err := w.m.at(ctx, w.step, "during"); err != nil {
		return err
	}
	return w.healthy(ctx, w.d.Plan)
}

// settles is the point where the new side becomes the truth.
func (w *work) settles(ctx context.Context) error {
	v, now := w.d.Move, w.m.o.Now()
	drops, err := w.drops(ctx)
	if err != nil {
		return err
	}
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return err
	}
	return w.m.o.Store.Tx(ctx, func(q *db.Queries) error {
		// An app that shares something with this one may have come to the old side meanwhile.
		if far, err := w.m.elsewhere(ctx, q, p, v.To.Machine); err != nil || len(far) > 0 {
			return firstOf(err, errElsewhere)
		}
		if err := w.onward(ctx, q); err != nil {
			return err
		}
		return errors.Join(
			q.WayBackPut(ctx, db.WayBackPutParams{
				Job: w.id, Thing: thingPrefix + w.app, Kind: WayMove, Machine: v.From.Machine, Seat: v.From.Seat, Placement: v.From.Placement, Plan: w.d.Plan,
				Copy: oldSide{Drop: drops}.encode(), LeftAt: now.Unix(), DeleteAt: now.Add(KeepsBack).Unix(),
			}),
			w.next(ctx, q, StepConfirm),
		)
	})
}

// onward moves the row of the app to the other side.
func (w *work) onward(ctx context.Context, q *db.Queries) error {
	v := w.d.Move
	j, err := q.ServerJobGet(ctx, w.id)
	if err != nil {
		return err
	}
	if j.Stopping == 1 {
		return errStopped
	}
	n, err := q.ServerAppMove(ctx, db.ServerAppMoveParams{Machine: v.To.Machine, Seat: v.To.Seat, Placement: v.To.Placement, ID: w.app, Was: v.From.Placement})
	if err != nil || n == 0 {
		return firstOf(err, run.ErrPlacement)
	}
	if err := w.m.at(ctx, w.step, "during"); err != nil {
		return err
	}
	if err := dropWaysAt(ctx, q, w.app, v.To.Machine); err != nil {
		return err
	}
	state := Running
	if !w.d.Wanted {
		state = Stopped
	}
	_, err = q.ServerAppStateSet(ctx, db.ServerAppStateSetParams{State: string(state), Now: w.m.o.Now().Unix(), ID: w.app})
	return err
}

func (w *work) next(ctx context.Context, q *db.Queries, step Step) error {
	_, err := q.ServerJobStep(ctx, db.ServerJobStepParams{Step: string(step), Data: w.d.encode(), ID: w.id})
	return err
}

// confirm has no way back any more, so it waits for the new machine as long as it takes.
func (w *work) confirm(ctx context.Context) error {
	w.on(w.d.Move.To)
	if !w.d.Wanted {
		return w.m.at(ctx, w.step, "during")
	}
	for {
		err := w.call(ctx, func(rt run.Runtime) error { return rt.Confirm(ctx, w.app, w.d.Placement) })
		if err == nil {
			return w.m.at(ctx, w.step, "during")
		}
		if errors.Is(err, run.ErrState) || errors.Is(err, run.ErrNotFound) {
			// The trial ran out meanwhile.
			if err = w.start(ctx, w.d.Plan); err == nil {
				return nil
			}
		}
		if !errors.Is(err, errAway) && !errors.Is(err, run.ErrRefused) {
			return err
		}
	}
}

// stays gives the app back to the side it was on. That side gets a new placement, higher than the one that was given up.
func stays(ctx context.Context, w *work) (*outcome, error) {
	if w.sooner(StepPrepare) {
		return nil, w.m.at(ctx, "back", "during")
	}
	v := w.d.Move
	if err := w.givenUp(ctx); err != nil {
		return nil, err
	}
	if err := w.m.at(ctx, "back", "during"); err != nil {
		return nil, err
	}
	if err := w.endCarry(ctx); err != nil {
		return nil, err
	}
	if err := w.abandon(ctx); err != nil {
		return nil, err
	}
	if w.sooner(StepStop) {
		return nil, nil
	}
	if v.Back == 0 {
		if err := w.m.o.Store.Tx(ctx, func(q *db.Queries) error {
			n, err := q.ServerAppPlacementNext(ctx, w.app)
			if err != nil {
				return err
			}
			moved, err := q.ServerAppMove(ctx, db.ServerAppMoveParams{Machine: v.From.Machine, Seat: v.From.Seat, Placement: n, ID: w.app, Was: v.From.Placement})
			if err != nil || moved == 0 {
				return firstOf(err, run.ErrPlacement)
			}
			v.Back = n
			if err = w.next(ctx, q, w.step); err != nil {
				v.Back = 0
			}
			return err
		}); err != nil {
			return nil, err
		}
	}
	w.on(carry.Slot{Machine: v.From.Machine, Placement: v.Back, Seat: v.From.Seat})
	if !w.d.Wanted {
		return &outcome{state: w.d.Was}, w.old(ctx)
	}
	if err := w.start(ctx, w.d.Old); err != nil {
		return &outcome{state: Failing, code: w.codeOf(err), wanted: true}, err
	}
	return &outcome{state: Running, wanted: true}, nil
}

// givenUp waits until the new side said that it is stopped, or its trial is over by the clock.
func (w *work) givenUp(ctx context.Context) error {
	v := w.d.Move
	if v.Trial == 0 {
		return nil
	}
	for {
		if !w.m.o.On(ctx) {
			return firstOf(ctx.Err(), errOff)
		}
		rt, err := w.m.o.Runtimes.Apps(ctx, v.To.Machine)
		if err == nil {
			err = rt.Stop(ctx, w.app, v.To.Placement)
		}
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err == nil, errors.Is(err, run.ErrNotFound), errors.Is(err, run.ErrPlacement), errors.Is(err, ErrLost):
			return w.waits(ctx, "")
		case w.m.o.Now().Unix() >= v.Trial:
			return w.waits(ctx, "")
		}
		if err := w.waits(ctx, awayCode(err)); err != nil {
			return err
		}
		if err := w.m.wait(ctx, retryEvery); err != nil {
			return err
		}
	}
}

// drops are the shared folders of the app that go with a side of it.
func (w *work) drops(ctx context.Context) ([]string, error) {
	p, err := w.plan(ctx, w.d.Plan)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, x := range run.Parts(p) {
		if x.Shared && x.Path != "." {
			out = append(out, x.Path)
		}
	}
	return out, nil
}

// abandon has what was copied to the new side deleted as soon as that machine answers. An old side that was not written
// to stays the way back it was.
func (w *work) abandon(ctx context.Context) error {
	v, now := w.d.Move, w.m.o.Now().Unix()
	if v.Based && !v.Begun {
		return nil
	}
	left := oldSide{Abandoned: true}
	if v.Begun {
		drops, err := w.drops(ctx)
		if err != nil {
			return err
		}
		left.Drop = drops
	}
	return w.m.o.Store.Q.WayBackPut(ctx, db.WayBackPutParams{
		Job: w.id, Thing: thingPrefix + w.app, Kind: WayMove, Machine: v.To.Machine, Seat: v.To.Seat, Placement: v.To.Placement, Plan: w.d.Plan, Copy: left.encode(), LeftAt: now, DeleteAt: now,
	})
}

func reclaims(ctx context.Context, w *work) error {
	v := w.d.Move
	if v == nil {
		return ErrInvalid
	}
	w.on(v.To)
	switch w.step {
	case StepCheck:
		return w.check(ctx)
	case StepPrepare:
		if err := w.clear(ctx); err != nil {
			return err
		}
		return w.prepare(ctx)
	case StepStart:
		return w.start(ctx, w.d.Plan)
	case StepSwitch:
		w.d.Wanted = true
		p, err := w.plan(ctx, w.d.Plan)
		if err != nil {
			return err
		}
		return w.m.o.Store.Tx(ctx, func(q *db.Queries) error {
			if err := w.onward(ctx, q); err != nil {
				return err
			}
			if ok, err := switchPlan(ctx, q, w.app, w.d.Plan, p); err != nil || !ok {
				return firstOf(err, ErrYes)
			}
			if _, err := q.ServerAppWantedSet(ctx, db.ServerAppWantedSetParams{Wanted: 1, ID: w.app}); err != nil {
				return err
			}
			return w.next(ctx, q, StepSweep)
		})
	case StepSweep:
		return w.sweep(ctx)
	}
	return ErrInvalid
}

// letGo stops the old side again. Its data and the way to it stay.
func letGo(ctx context.Context, w *work) (*outcome, error) {
	w.on(w.d.Move.To)
	if w.step != StepCheck {
		if err := w.halt(ctx); err != nil {
			return nil, err
		}
	}
	return nil, w.m.at(ctx, "back", "during")
}
