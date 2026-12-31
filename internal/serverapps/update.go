package serverapps

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const keepsBackDays = int(KeepsBack / (24 * time.Hour))

type ServerAppUpdate struct {
	Plan string `json:"plan" minLength:"64" maxLength:"64" doc:"The hash of the plan that was looked at"`
	Yes  bool   `json:"yes,omitempty" doc:"The owner agrees to what the plan changes"`
	// Parts makes another plan of the one that was looked at. Who chooses them says yes to what they bring.
	Parts map[string]bool `json:"parts,omitempty" maxProperties:"8" doc:"Parts to switch on or off with the update, by their ids in include"`
}

// updateData is what an Update and a Downgrade keep beside jobData.Plan, Old and Copy.
type updateData struct {
	// Stopped is when the old version was stopped: what was written before is in the copy.
	Stopped int64 `json:"stopped,omitempty"`
	// Brought and Swapped are how far going back is with the data. Neither may be done again once the app ran after it.
	Brought bool `json:"brought,omitempty"`
	Swapped bool `json:"swapped,omitempty"`
	// Broken is an app whose data was not that of its plan when the job began. Nothing leads back to that.
	Broken bool `json:"broken,omitempty"`
}

// Update is an Apply of what the last look found. A plan of a draft goes there too, and every change of an image makes a
// copy first, whichever way it comes.
func (m *Manager) Update(ctx context.Context, app string, in ServerAppUpdate, by By) (ServerJob, error) {
	if !by.Owner {
		return ServerJob{}, ErrYes
	}
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerJob{}, err
	}
	if m.o.Copier == nil {
		return ServerJob{}, ErrNotBuilt
	}
	if r.isNew() {
		return ServerJob{}, ErrState
	}
	if len(in.Parts) > 0 {
		if in.Plan, err = m.draftChosen(ctx, r, in, by); err != nil {
			return ServerJob{}, err
		}
	} else if r.newest.Hash != in.Plan {
		if err := m.draftNewer(ctx, r, in.Plan, by); err != nil {
			return ServerJob{}, err
		}
	}
	a, err := m.Apply(ctx, app, ServerAppApply{Plan: in.Plan, Yes: in.Yes}, by)
	if err != nil {
		return ServerJob{}, err
	}
	return *a.Job, nil
}

// AskUpdate keeps the plan as the newest draft and asks the owner for it.
func (m *Manager) AskUpdate(ctx context.Context, app, plan string, by By) (ServerAppVersions, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerAppVersions{}, err
	}
	if r.isNew() {
		return ServerAppVersions{}, ErrState
	}
	if r.newest.Hash != plan {
		if !by.Owner {
			m.drafting.Lock()
			err := m.often(&m.drafted, MaxDraftsAnHour)
			m.drafting.Unlock()
			if err != nil {
				return ServerAppVersions{}, err
			}
		}
		if err := m.draftNewer(ctx, r, plan, by); err != nil {
			return ServerAppVersions{}, err
		}
		if r, err = m.find(ctx, app); err != nil {
			return ServerAppVersions{}, err
		}
	}
	if r.newest.Hash != plan {
		return ServerAppVersions{}, ErrChanged
	}
	if len(spec.PartsLacking(r.newest.plan)) > 0 {
		return ServerAppVersions{}, ErrParts
	}
	if _, err := m.ask(ctx, r, by); err != nil {
		return ServerAppVersions{}, err
	}
	return m.Versions(ctx, app)
}

// draftChosen is draftNewer with other parts on. It answers the hash of that plan.
func (m *Manager) draftChosen(ctx context.Context, r record, in ServerAppUpdate, by By) (string, error) {
	from := m.runsFromPack(ctx, r)
	if from == nil || from.next == nil || from.next.hash != in.Plan {
		return "", ErrChanged
	}
	f := from.next.files
	f.Wish = in.Parts
	f, err := wished(f, false)
	if err != nil {
		return "", err
	}
	next, why := m.readNext(ctx, r.ID, f)
	switch {
	case next == nil:
		return "", ErrInvalid
	case why == MisfitParts:
		return "", ErrParts
	}
	b, err := spec.Encode(next.plan)
	if err != nil {
		return "", ErrInvalid
	}
	return next.hash, m.renew(ctx, r.ID, next.hash, string(b), int64(from.pack.Version), next.files, by)
}

// draftNewer makes the plan with everything newer the newest one, when its hash is still the one that was looked at.
func (m *Manager) draftNewer(ctx context.Context, r record, hash string, by By) error {
	if from := m.runsFromPack(ctx, r); from != nil {
		if from.next == nil || from.next.hash != hash {
			return ErrChanged
		}
		// Kept as a draft it would hold up every later update.
		if len(spec.PartsLacking(from.next.plan)) > 0 {
			return ErrParts
		}
		b, err := spec.Encode(from.next.plan)
		if err != nil {
			return ErrInvalid
		}
		return m.renew(ctx, r.ID, hash, string(b), int64(from.pack.Version), from.next.files, by)
	}
	rows, err := m.o.Store.Q.ServerAppVersions(ctx, r.ID)
	if err != nil {
		return err
	}
	for _, big := range []bool{true, false} {
		p, changed := newerPlan(r, rows, big)
		if got, err := spec.Hash(p); err != nil || len(changed) == 0 || got != hash {
			continue
		}
		f, err := m.o.Files.Get(ctx, r.ID, r.runs.Tree)
		if err != nil {
			return err
		}
		if f, err = m.withImages(ctx, r.ID, f, changed); err != nil {
			return err
		}
		b, err := spec.Encode(p)
		if err != nil {
			return ErrInvalid
		}
		return m.renew(ctx, r.ID, hash, string(b), r.runs.PackVersion, f, by)
	}
	return ErrChanged
}

// renew makes a plan the newest one with its files. Nothing that runs changes.
func (m *Manager) renew(ctx context.Context, app, hash, plan string, version int64, f ServerAppFiles, by By) error {
	m.drafting.Lock()
	defer m.drafting.Unlock()
	resting := func(q *db.Queries) error {
		last, err := some(q.ServerJobLast(ctx, thingPrefix+app))
		if err == nil && last != nil && last.Status == string(JobRunning) {
			err = ErrBusy
		}
		return err
	}
	if err := resting(m.o.Store.Q); err != nil {
		return err
	}
	tree, err := m.o.Files.Put(ctx, app, f, by)
	if err != nil {
		return err
	}
	return m.o.Store.Tx(ctx, func(q *db.Queries) error {
		if err := resting(q); err != nil {
			return err
		}
		newest, err := q.ServerAppPlanNewest(ctx, app)
		if err != nil {
			return err
		}
		at := newest.CreatedAt
		if newest.Hash != hash {
			at = max(m.o.Now().Unix(), at+1)
		}
		if err := q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: app, Hash: hash, Plan: plan, Tree: tree, PackVersion: version, CreatedAt: at}); err != nil {
			return err
		}
		_, err = q.ServerAppPlanReplaced(ctx, db.ServerAppPlanReplacedParams{App: app, Newest: hash})
		return err
	})
}

// downgrade goes back from an update, on the way that r says. The files of that plan are the newest again.
func (m *Manager) downgrade(ctx context.Context, app string, r db.WaysBack, by By) (ServerJob, error) {
	if m.o.Copier == nil {
		return ServerJob{}, ErrNotBuilt
	}
	k, err := found(m.o.Store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: app, Hash: r.Plan}))
	if err != nil {
		return ServerJob{}, err
	}
	f, err := m.o.Files.Get(ctx, app, k.Tree)
	if err != nil {
		return ServerJob{}, err
	}
	row, err := found(m.o.Store.Q.ServerAppGet(ctx, app))
	if err != nil {
		return ServerJob{}, err
	}
	states := []State{Running, Starting, Failing, Stopped}
	if !slices.Contains(states, State(row.State)) {
		return ServerJob{}, ErrState
	}
	if err := m.presentNow(ctx, app); err != nil {
		return ServerJob{}, err
	}
	if err := m.renew(ctx, app, k.Hash, k.Plan, k.PackVersion, f, by); err != nil {
		return ServerJob{}, err
	}
	return m.orderPart(ctx, app, Downgrade, by, func(q *db.Queries, _ db.ServerApp, d *jobData) error {
		// The copy is taken once: what was written since the last time is not in it.
		if now, err := q.WayBackNewest(ctx, db.WayBackNewestParams{Thing: r.Thing, Now: m.o.Now().Unix()}); err != nil || now.Job != r.Job {
			return ErrState
		}
		d.Plan, d.Copy, d.Way, d.Update = r.Plan, &copyData{ID: r.Copy}, r.Job, &updateData{}
		n, err := q.ServerAppPlanApprove(ctx, db.ServerAppPlanApproveParams{ApprovedAt: m.o.Now().Unix(), ApprovedBy: by.Key, App: app, Hash: r.Plan})
		if n == 0 {
			err = firstOf(err, ErrChanged)
		}
		return err
	}, states...)
}

func untilSwitch(kind JobKind) func(Step) bool {
	return func(s Step) bool { return slices.Index(Steps[kind], s) <= slices.Index(Steps[kind], StepSwitch) }
}

// afterCheck goes back from every step but the first, which changed nothing.
func afterCheck(w *work, err error) (bool, *outcome) {
	return w.step != StepCheck || errors.Is(err, errStopped), nil
}

func updatePart() part {
	return part{
		heavy: true, single: true, canStop: untilSwitch(Update), failed: afterCheck,
		perform: func(ctx context.Context, w *work) error {
			switch w.step {
			case StepWarm:
				return w.saveOld(ctx, CopyWarm)
			case StepCopy:
				return w.saveOld(ctx, CopyCold)
			case StepSwitch:
				return w.change(ctx, func(q *db.Queries) error {
					if w.d.Update.Broken {
						return nil
					}
					// The copy was made after Stopped, so it outlives the way back.
					return q.WayBackPut(ctx, db.WayBackPutParams{
						Job: w.id, Thing: thingPrefix + w.app, Kind: WayUpdate, Machine: w.d.Machine, Placement: w.d.Placement, Plan: w.d.Old, Copy: w.d.Copy.Made,
						LeftAt: w.d.Update.Stopped, DeleteAt: w.d.Update.Stopped + int64(KeepsBack/time.Second),
					})
				})
			}
			return w.usual(ctx)
		},
		undo: func(ctx context.Context, w *work) (*outcome, error) {
			switch w.step {
			case StepCheck, StepPull, StepWarm:
				return nil, w.m.at(ctx, "back", "during")
			case StepStart, StepSwitch:
				// The new version ran, so the data may be in its form.
				if err := w.halt(ctx); err != nil {
					return w.broken(), err
				}
				if err := w.m.at(ctx, "back", "during"); err != nil {
					return nil, err
				}
				if err := w.dataBack(ctx); err != nil {
					return w.broken(), err
				}
			default:
				if err := w.m.at(ctx, "back", "during"); err != nil {
					return nil, err
				}
			}
			o, err := w.oldAgain(ctx)
			w.dropCopy(ctx)
			return o, err
		},
	}
}

func downgradePart() part {
	return part{
		heavy: true, canStop: untilSwitch(Downgrade), failed: afterCheck,
		perform: func(ctx context.Context, w *work) error {
			switch w.step {
			case StepBring:
				// The folders that are brought get the owners the prepared plan names.
				p, err := w.plan(ctx, w.d.Plan)
				if err == nil {
					err = w.ready(ctx, p)
				}
				if err != nil {
					return err
				}
				if err := w.lies(ctx); err != nil {
					return err
				}
				if err := w.data(ctx, w.bring(ctx, w.d.Copy.ID)); err != nil {
					return err
				}
				return w.m.at(ctx, w.step, "during")
			case StepSwap:
				if err := w.data(ctx, w.swap(ctx, false)); err != nil {
					return err
				}
				return w.m.at(ctx, w.step, "during")
			case StepSwitch:
				return w.change(ctx, func(q *db.Queries) error {
					_, err := q.WayBackDelete(ctx, w.d.Way)
					return err
				})
			case StepSweep:
				w.dropCopy(ctx)
			}
			return w.usual(ctx)
		},
		undo: func(ctx context.Context, w *work) (*outcome, error) {
			if slices.Index(Steps[Downgrade], w.step) < slices.Index(Steps[Downgrade], StepStop) {
				err := w.old(ctx)
				w.dropCopy(ctx)
				return nil, firstOf(err, w.m.at(ctx, "back", "during"))
			}
			if !w.d.Update.Swapped {
				if err := w.halt(ctx); err != nil {
					return w.broken(), err
				}
				if err := w.m.at(ctx, "back", "during"); err != nil {
					return nil, err
				}
				if err := w.data(ctx, w.swap(ctx, true)); err != nil {
					return w.broken(), err
				}
				w.d.Update.Swapped = true
				if err := w.save(ctx); err != nil {
					return nil, err
				}
			}
			o, err := w.oldAgain(ctx)
			w.dropCopy(ctx)
			return o, err
		},
	}
}

func (w *work) saveOld(ctx context.Context, mode CopyMode) error {
	p, err := w.plan(ctx, w.d.Old)
	if err != nil {
		return err
	}
	o := CopyOrder{App: w.app, Machine: w.d.Machine, Placement: w.d.Placement, Plan: w.d.Old, Images: []string{}, Tree: w.tree(ctx, w.d.Old), Trigger: CopyBeforeUpdate, Mode: mode, Days: keepsBackDays}
	if mode == CopyCold {
		o.ID = w.d.Copy.Made
	}
	for _, i := range images(p) {
		i.Digest = ""
		o.Images = append(o.Images, i.String())
	}
	done := func(err error) error { return err }
	if mode == CopyCold {
		if done, err = w.inTurn(ctx, &o, w.d.Wanted && w.d.Update.Stopped == 0, func(ctx context.Context) error {
			w.d.Update.Stopped = w.m.o.Now().Unix()
			if err := w.save(ctx); err != nil {
				return err
			}
			if err := w.halt(ctx); err != nil {
				return err
			}
			return w.m.at(ctx, w.step, "stopped")
		}); err != nil {
			return err
		}
	}
	size := int64(0)
	if err := done(w.data(ctx, func(rt run.Runtime) error {
		c, err := w.m.o.Copier.Save(ctx, rt, o, w.said(ctx))
		size = c.Size
		return err
	})); err != nil {
		return err
	}
	// Going back puts the copy beside the data first.
	if free := w.m.room(ctx, w.app, w.d.Machine).Disk; mode == CopyCold && free > 0 && size > free {
		return run.ErrDisk
	}
	return w.m.at(ctx, w.step, "during")
}

// data is a call about the data of the app. What goes wrong there has one code, but for a full disk.
func (w *work) data(ctx context.Context, f func(rt run.Runtime) error) error {
	err := w.call(ctx, f)
	switch {
	case err == nil, ctx.Err() != nil, errors.Is(err, errOff), errors.Is(err, errAway), errors.Is(err, run.ErrDisk), errors.Is(err, run.ErrPlacement):
		return err
	}
	return fmt.Errorf("%w: %w", ErrCopy, err)
}

func (w *work) bring(ctx context.Context, id string) func(run.Runtime) error {
	return func(rt run.Runtime) error {
		return w.m.o.Copier.Bring(ctx, rt, w.app, w.d.Placement, w.id, id, w.said(ctx))
	}
}

func (w *work) swap(ctx context.Context, back bool) func(run.Runtime) error {
	return func(rt run.Runtime) error {
		f, err := run.CopiesOf(rt)
		if err != nil {
			return err
		}
		err = f.Swap(ctx, w.app, w.d.Placement, w.id, back)
		if back && errors.Is(err, run.ErrNotFound) {
			err = nil
		}
		return err
	}
}

// dataBack puts the copy of this job in place of what the new version left. The app stands still.
func (w *work) dataBack(ctx context.Context) error {
	u := w.d.Update
	if !u.Brought {
		if err := w.old(ctx); err != nil {
			return err
		}
		if err := w.lies(ctx); err != nil {
			return err
		}
		// Tries are counted: a machine that was away for hours has all of them left.
		for left := patience / retryEvery; ; left-- {
			err := w.data(ctx, w.bring(ctx, w.d.Copy.Made))
			if err == nil {
				break
			}
			if ctx.Err() != nil || errors.Is(err, errOff) || left <= 0 {
				if ctx.Err() == nil {
					// Nothing of it was swapped, so what came is no data of the app.
					w.dropCopy(ctx)
				}
				return err
			}
			if err := w.m.wait(ctx, retryEvery); err != nil {
				return err
			}
		}
		u.Brought = true
		if err := w.save(ctx); err != nil {
			return err
		}
		if err := w.m.at(ctx, "back", "brought"); err != nil {
			return err
		}
	}
	if u.Swapped {
		return nil
	}
	if err := w.data(ctx, w.swap(ctx, false)); err != nil {
		return err
	}
	if err := w.m.at(ctx, "back", "swapped"); err != nil {
		return err
	}
	u.Swapped = true
	return w.save(ctx)
}

// broken is an app whose data is not what its plan expects. Its code keeps it off until the owner decides.
func (w *work) broken() *outcome { return &outcome{state: Stopped, code: CodeCopy} }

// isBroken is an app that may not start with its plan: a restore, a way back or another version helps.
func isBroken(r db.ServerApp) bool { return State(r.State) == Stopped && r.Code == CodeCopy }

// oldAgain starts the plan of before the job when the app ran then.
func (w *work) oldAgain(ctx context.Context) (*outcome, error) {
	if !w.d.Wanted {
		err := w.halt(ctx)
		if err == nil {
			err = w.old(ctx)
		}
		if err != nil {
			return &outcome{state: Failing, code: w.codeOf(err)}, err
		}
		return &outcome{state: Stopped}, nil
	}
	switch err := w.start(ctx, w.d.Old); {
	case ran(err):
		return &outcome{state: Failing, code: w.codeOf(err), wanted: true}, nil
	case err != nil:
		return &outcome{state: Failing, code: w.codeOf(err), wanted: true}, err
	}
	return &outcome{state: Running, wanted: true}, nil
}

func (w *work) dropCopy(ctx context.Context) {
	err := w.call(ctx, func(rt run.Runtime) error {
		f, err := run.CopiesOf(rt)
		if err != nil {
			return err
		}
		return f.DropBeside(ctx, w.app, w.d.Placement, w.id)
	})
	if err == nil {
		w.m.clearedOf(w.id)
	} else if !errors.Is(err, errOff) {
		w.m.warn(ctx, "folders of a copy are left beside those of a server app", w.app, err)
	}
}

// expire closes the ways back of updates whose time is over. Their copies end by themselves.
func (m *Manager) expire(ctx context.Context) error {
	due, err := m.o.Store.Q.WaysBackDue(ctx, m.o.Now().Unix())
	if err != nil {
		return err
	}
	return m.closeWays(ctx, due)
}

func (m *Manager) forgetUpdates(ctx context.Context, app string) error {
	all, err := m.o.Store.Q.WaysBackOf(ctx, thingPrefix+app)
	if err != nil {
		return err
	}
	return m.closeWays(ctx, all)
}

func (m *Manager) closeWays(ctx context.Context, rows []db.WaysBack) error {
	for _, r := range rows {
		if r.Kind != WayUpdate {
			continue
		}
		if _, err := m.o.Store.Q.WayBackDelete(ctx, r.Job); err != nil {
			return err
		}
	}
	return nil
}
