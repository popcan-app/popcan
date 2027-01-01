package serverapps

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (m *Manager) Apply(ctx context.Context, app string, in ServerAppApply, by By) (ServerAppApplied, error) {
	return m.apply(ctx, app, in, by, false)
}

func (m *Manager) apply(ctx context.Context, app string, in ServerAppApply, by By, empty bool) (ServerAppApplied, error) {
	if !by.Owner && (in.Yes || in.Again || in.Machine != "" || len(in.Secrets) > 0 || len(in.Storage) > 0) {
		return ServerAppApplied{}, ErrYes
	}
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerAppApplied{}, err
	}
	removed := State(r.State) == Removed
	switch {
	case removed && !in.Again:
		return ServerAppApplied{}, ErrTaken
	case !removed && in.Again:
		return ServerAppApplied{}, ErrState
	case r.newest == nil || r.newest.Hash != in.Plan:
		return ServerAppApplied{}, ErrChanged
	}
	last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+app))
	if err != nil {
		return ServerAppApplied{}, err
	}
	if last != nil && last.Status == string(JobRunning) {
		return ServerAppApplied{}, ErrBusy
	}
	if len(in.Storage) > 0 {
		hash, changed, err := m.placed(ctx, r, in.Storage, in.Yes, by)
		if err != nil {
			return ServerAppApplied{}, err
		}
		if changed {
			// Who chooses a place for the files has said yes to it.
			in.Plan, in.Yes = hash, true
			if r, err = m.find(ctx, app); err != nil {
				return ServerAppApplied{}, err
			}
			if r.newest == nil || r.newest.Hash != hash {
				return ServerAppApplied{}, ErrChanged
			}
		}
	}
	p := r.newest.plan
	if len(spec.PartsLacking(p)) > 0 {
		return ServerAppApplied{}, ErrParts
	}
	if r.Plan == in.Plan && !removed {
		return m.mended(ctx, r, p, in.Secrets, by)
	}
	rows, err := m.o.Store.Q.ServerAppSecrets(ctx, app)
	if err != nil {
		return ServerAppApplied{}, err
	}
	kept := len(rows)
	if (in.Machine != "" || in.Seat != "") && !r.isNew() {
		return ServerAppApplied{}, ErrState
	}
	at, err := m.chosen(ctx, r, p, in.Machine)
	if err != nil {
		return ServerAppApplied{}, err
	}
	if err := m.takesSeat(ctx, machineOf(at), in.Seat); err != nil {
		return ServerAppApplied{}, err
	}
	lacks, err := m.lacks(ctx, app, p, in.Secrets)
	if err != nil {
		return ServerAppApplied{}, err
	}
	given, err := m.secretsOf(ctx, app, p)
	if err != nil {
		return ServerAppApplied{}, err
	}
	kind := Change
	switch {
	case r.isNew():
		kind = Install
	case m.o.Copier != nil && OtherImages(r.runs.plan, p):
		kind = Update
	}
	if err := m.allowed(ctx, r, p, kind, in.Again); err != nil {
		return ServerAppApplied{}, err
	}
	if kind != Install || removed && !empty {
		if err := m.present(ctx, r); err != nil {
			return ServerAppApplied{}, err
		}
	}
	yes := needsYes(r, p)
	switch {
	case !by.Owner && (kind == Update || by.Setup && kind == Install || by.Key == popcanBy.Key || !r.isNew() && spec.Switches(r.runs.plan, p) || yes || lacks || len(held(r, given)) > 0):
		return m.ask(ctx, r, in.Seat, by)
	case yes && !in.Yes:
		return ServerAppApplied{}, ErrYes
	case lacks:
		return ServerAppApplied{}, ErrValue
	case lacksStorage(p):
		return ServerAppApplied{}, ErrStorage
	}
	if err := m.take(ctx, p, in.Secrets); err != nil {
		return ServerAppApplied{}, err
	}
	j, err := m.write(ctx, app, kind, by, func(q *db.Queries, now db.ServerApp) (jobData, error) {
		if now.Plan != r.Plan || now.Placement != r.Placement || (State(now.State) == Removed) != removed {
			return jobData{}, ErrChanged
		}
		if kind == Change && isBroken(now) {
			return jobData{}, ErrState
		}
		if !by.Owner {
			rows, err := q.ServerAppSecrets(ctx, app)
			if err != nil {
				return jobData{}, err
			}
			if len(rows) != kept {
				return jobData{}, ErrChanged
			}
		}
		to := now.Machine
		if kind == Install {
			free, err := m.free(ctx, q, now)
			if err != nil {
				return jobData{}, err
			}
			if to, err = m.settleAt(ctx, q, now, at); err != nil {
				return jobData{}, err
			}
			if err := seatAt(ctx, q, now, in.Seat, free, empty); err != nil {
				return jobData{}, err
			}
		}
		if far, err := m.elsewhere(ctx, q, p, to); err != nil || len(far) > 0 {
			return jobData{}, firstOf(err, ErrFit)
		}
		at := m.o.Now().Unix()
		if n, err := q.ServerAppPlanApprove(ctx, db.ServerAppPlanApproveParams{ApprovedAt: at, ApprovedBy: by.Key, App: app, Hash: in.Plan}); err != nil || n == 0 {
			return jobData{}, firstOf(err, ErrChanged)
		}
		if err := givePorts(ctx, q, app, p); err != nil {
			return jobData{}, err
		}
		d := jobData{Plan: in.Plan, Old: now.Plan, Placement: now.Placement, Wanted: now.Wanted == 1, Was: State(now.State), Storage: in.Storage}
		if kind == Update {
			d.Copy, d.Update = &copyData{Made: ids.New("bk_")}, &updateData{Broken: isBroken(now)}
		}
		if kind != Install {
			return d, nil
		}
		d.Left = d.Was == Removed && to == r.Machine && now.Placement > 0 && r.mayHaveData() && !empty
		if d.Was == Draft || d.Was == Removed || d.Placement == 0 {
			if d.Placement, err = q.ServerAppPlacementNext(ctx, app); err != nil {
				return d, err
			}
			if _, err := q.ServerAppPlacementSet(ctx, db.ServerAppPlacementSetParams{Placement: d.Placement, ID: app}); err != nil {
				return d, err
			}
		}
		if _, err := q.ServerAppWantedSet(ctx, db.ServerAppWantedSetParams{Wanted: 1, ID: app}); err != nil {
			return d, err
		}
		_, err := q.ServerAppStateSet(ctx, db.ServerAppStateSetParams{State: string(Installing), Now: at, ID: app})
		return d, err
	})
	if err != nil {
		return ServerAppApplied{}, err
	}
	if by.Owner {
		m.o.Decided(ctx, app)
		m.setupSaid(ctx, app)
	}
	return ServerAppApplied{Job: &j}, nil
}

// mended gives an app back the passwords that are gone from the Stash and starts it with them.
func (m *Manager) mended(ctx context.Context, r record, p spec.Plan, given map[string]string, by By) (ServerAppApplied, error) {
	secrets, err := m.secretsOf(ctx, r.ID, p)
	if err != nil {
		return ServerAppApplied{}, err
	}
	for name := range given {
		if !slices.ContainsFunc(secrets, func(s ServerAppSecret) bool { return s.Name == name && !s.Given }) {
			return ServerAppApplied{}, ErrState
		}
	}
	lacks, err := m.lacks(ctx, r.ID, p, given)
	switch {
	case err != nil:
		return ServerAppApplied{}, err
	case len(given) == 0:
		return ServerAppApplied{}, ErrState
	case lacks:
		return ServerAppApplied{}, ErrValue
	}
	if err := m.take(ctx, p, given); err != nil {
		return ServerAppApplied{}, err
	}
	again := m.Restart
	if State(r.State) == Stopped {
		again = m.Start
	}
	j, err := again(ctx, r.ID, by)
	return ServerAppApplied{Job: &j}, err
}

// ask keeps the disk an agent named for the owner, who sees it as the suggestion.
func (m *Manager) ask(ctx context.Context, r record, seat string, by By) (ServerAppApplied, error) {
	if seat != "" && State(r.State) == Draft {
		if _, err := m.o.Store.Q.ServerAppSeatSet(ctx, db.ServerAppSeatSetParams{Seat: seat, ID: r.ID}); err != nil {
			return ServerAppApplied{}, err
		}
	}
	n, err := m.o.Store.Q.ServerAppPlanAsk(ctx, db.ServerAppPlanAskParams{AskedAt: m.o.Now().Unix(), AskedBy: by.Key, App: r.ID, Hash: r.newest.Hash})
	if err != nil || n == 0 {
		return ServerAppApplied{}, firstOf(err, ErrChanged)
	}
	if !r.asks() {
		m.o.Tell(ctx, Notice{App: r.ID, Title: r.newest.plan.Title, Kind: NoticeAsks, By: by.Label})
	}
	m.ring()
	return ServerAppApplied{Asks: true}, nil
}

func firstOf(err, other error) error {
	if err != nil {
		return err
	}
	return other
}

// write puts a job down in one step with what allow says about the app as it is then.
func (m *Manager) write(ctx context.Context, app string, kind JobKind, by By, allow func(q *db.Queries, now db.ServerApp) (jobData, error)) (ServerJob, error) {
	if m.held(ctx, app) {
		return ServerJob{}, ErrState
	}
	var row db.ServerJob
	err := m.o.Store.Tx(ctx, func(q *db.Queries) (err error) {
		row, err = m.writeIn(ctx, q, app, kind, by, allow)
		return err
	})
	if err != nil {
		return ServerJob{}, err
	}
	m.kick()
	return m.job(row), nil
}

func (m *Manager) writeIn(ctx context.Context, q *db.Queries, app string, kind JobKind, by By, allow func(q *db.Queries, now db.ServerApp) (jobData, error)) (db.ServerJob, error) {
	var none db.ServerJob
	now, err := found(q.ServerAppGet(ctx, app))
	if err != nil {
		return none, err
	}
	if err := machines.MainBusy(ctx, q); err != nil {
		return none, err
	}
	last, err := some(q.ServerJobLast(ctx, thingPrefix+app))
	if err != nil {
		return none, err
	}
	if last != nil && last.Status == string(JobRunning) {
		return none, ErrBusy
	}
	d, err := allow(q, now)
	if err != nil {
		return none, err
	}
	if now, err = q.ServerAppGet(ctx, app); err != nil {
		return none, err
	}
	if last != nil {
		d.Beside = m.beside(*last)
	}
	d.Machine, d.Seat = now.Machine, now.Seat
	if d.Copy != nil && d.Copy.Again {
		d.Machine, d.Seat = d.Copy.At, d.Copy.Seat
	}
	if !by.Owner {
		d.By = by.Label
		d.Agent, d.Setup = true, by.Setup
	}
	id := newJobID()
	if err := q.ServerJobCreate(ctx, db.ServerJobCreateParams{
		ID: id, Thing: thingPrefix + app, Kind: string(kind), Step: string(Steps[kind][0]), Data: d.encode(), Actor: by.Key, StartedAt: m.o.Now().Unix(),
	}); err != nil {
		return none, err
	}
	return q.ServerJobGet(ctx, id)
}

// order is a job without a new plan, for an app in one of the states.
func (m *Manager) order(ctx context.Context, app string, kind JobKind, by By, plan, empty bool, states ...State) (ServerJob, error) {
	if plan && !empty {
		if err := m.presentNow(ctx, app); err != nil {
			return ServerJob{}, err
		}
	}
	return m.write(ctx, app, kind, by, func(q *db.Queries, now db.ServerApp) (jobData, error) {
		if !slices.Contains(states, State(now.State)) || plan && now.Plan == "" || kind == Start && isBroken(now) {
			return jobData{}, ErrState
		}
		if plan {
			if r, err := recordOf(ctx, q, now); err != nil || r.unread {
				return jobData{}, firstOf(err, ErrState)
			}
		}
		d := jobData{Plan: now.Plan, Placement: now.Placement, Wanted: now.Wanted == 1, Was: State(now.State), Empty: empty}
		wanted := int64(0)
		if kind == Start || kind == Restart {
			wanted = 1
		}
		if empty && now.Seat != "" {
			var err error
			if d.Placement, err = q.ServerAppPlacementNext(ctx, app); err != nil {
				return d, err
			}
			if _, err := q.ServerAppPlacementSet(ctx, db.ServerAppPlacementSetParams{Placement: d.Placement, ID: app}); err != nil {
				return d, err
			}
			if err := seatAt(ctx, q, now, "", false, true); err != nil {
				return d, err
			}
		}
		_, err := q.ServerAppWantedSet(ctx, db.ServerAppWantedSetParams{Wanted: wanted, ID: app})
		return d, err
	})
}

func (m *Manager) Start(ctx context.Context, app string, by By) (ServerJob, error) {
	return m.order(ctx, app, Start, by, true, false, Stopped, Failing)
}

func (m *Manager) Stop(ctx context.Context, app string, by By) (ServerJob, error) {
	return m.order(ctx, app, Stop, by, false, false, Running, Starting, Failing)
}

func (m *Manager) Restart(ctx context.Context, app string, by By) (ServerJob, error) {
	return m.order(ctx, app, Restart, by, true, false, Running, Starting, Failing)
}

// Remove of an app that never ran takes all of it: it has no data.
func (m *Manager) Remove(ctx context.Context, app string, data bool, by By) (ServerJob, error) {
	return m.takeAway(ctx, app, data, false, by)
}

// RemoveAll takes the data and also what the app has in buckets outside.
func (m *Manager) RemoveAll(ctx context.Context, app string, by By) (ServerJob, error) {
	return m.takeAway(ctx, app, true, true, by)
}

func (m *Manager) takeAway(ctx context.Context, app string, data, buckets bool, by By) (ServerJob, error) {
	if !by.Owner {
		return ServerJob{}, ErrYes
	}
	j, err := m.write(ctx, app, Remove, by, func(q *db.Queries, now db.ServerApp) (jobData, error) {
		was := State(now.State)
		if data && was != Draft {
			if err := seatAway(ctx, q, now.Seat); err != nil {
				return jobData{}, err
			}
		}
		if was == Removed && !data {
			return jobData{}, ErrState
		}
		d := jobData{Plan: now.Plan, Placement: now.Placement, Wanted: now.Wanted == 1, Was: was, Data: data || was == Draft, Buckets: buckets || was == Draft}
		_, err := q.ServerAppWantedSet(ctx, db.ServerAppWantedSetParams{ID: app})
		return d, err
	})
	if err == nil {
		m.o.Decided(ctx, app)
		m.setupSaid(ctx, app)
	}
	return j, err
}

func (m *Manager) StopJob(ctx context.Context, id string) (ServerJob, error) {
	var row db.ServerJob
	err := m.o.Store.Tx(ctx, func(q *db.Queries) error {
		j, err := found(q.ServerJobGet(ctx, id))
		if err != nil {
			return err
		}
		if j.Status != string(JobRunning) || !canStop(JobKind(j.Kind), Step(j.Step)) {
			return ErrState
		}
		if _, err := q.ServerJobStop(ctx, id); err != nil {
			return err
		}
		row, err = q.ServerJobGet(ctx, id)
		return err
	})
	if err != nil {
		return ServerJob{}, err
	}
	m.mu.Lock()
	if stop := m.stops[id]; stop != nil {
		stop()
	}
	m.mu.Unlock()
	m.ring()
	return m.job(row), nil
}

// canStop is true until the truth changes.
func canStop(kind JobKind, step Step) bool {
	if p, ok := partOf(kind); ok {
		return p.canStop != nil && p.canStop(step)
	}
	switch kind {
	case Install, Change:
		return slices.Index(Steps[kind], step) <= slices.Index(Steps[kind], StepSwitch)
	case Start:
		return true
	}
	return false
}
