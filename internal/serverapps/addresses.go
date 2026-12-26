package serverapps

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

// givePort gives an app the smallest port that no other app has. When none is left it opens by its name alone.
func givePort(ctx context.Context, q *db.Queries, app string) error {
	rows, err := q.ServerAppList(ctx)
	if err != nil {
		return err
	}
	for port := int64(config.FirstAppPort); port <= config.LastAppPort; port++ {
		if !slices.ContainsFunc(rows, func(r db.ServerApp) bool { return r.Port == port }) {
			_, err := q.ServerAppPortSet(ctx, db.ServerAppPortSetParams{Port: port, ID: app})
			return err
		}
	}
	return nil
}

// addresses are the new addresses of apps that hold their own. Manager.mu guards seen, tried and told.
type addresses struct {
	// seen are those of the last look: an app is restarted for an address that stays. tried is what each was restarted for.
	seen, tried map[string]string
	// told is when the owner last heard of it.
	told int64
	// round is held while the apps are gone through.
	round sync.Mutex
}

// followAddresses restarts the apps whose containers hold an address that is no longer theirs, one after another. After
// the last one the owner hears which they were. ended says that such a restart is just over.
func (m *Manager) followAddresses(ctx context.Context, ended bool) {
	if ctx.Err() != nil || !m.o.On(ctx) {
		return
	}
	m.moves.round.Lock()
	defer m.moves.round.Unlock()
	rows, err := m.o.Store.Q.ServerAppList(ctx)
	if err != nil {
		m.warn(ctx, "the server apps were not read", "", err)
		return
	}
	jobs, err := m.o.Store.Q.ServerJobsRunning(ctx)
	if err != nil {
		m.warn(ctx, "the jobs of the server apps were not read", "", err)
		return
	}
	if slices.ContainsFunc(jobs, func(j db.ServerJob) bool { return decodeJob(j.Data).Moved }) {
		return
	}
	for _, row := range rows {
		if !m.outdated(ctx, row, ended) {
			continue
		}
		switch err := m.restartMoved(ctx, row.ID); {
		case err == nil:
			return
		case !errors.Is(err, ErrBusy) && !errors.Is(err, ErrState):
			m.warn(ctx, "a server app was not restarted with its new address", row.ID, err)
		}
	}
	if ended {
		m.tellMoved(ctx, rows)
	}
}

// outdated is true once for each new address, when two looks saw it or another app was just restarted for one.
func (m *Manager) outdated(ctx context.Context, row db.ServerApp, sure bool) bool {
	if row.Wanted != 1 || row.Plan == "" || !slices.Contains([]State{Running, Starting, Failing}, State(row.State)) {
		return false
	}
	// One that waits for its machine is started by that first. A restart would fail, and for want of memory end the waiting.
	if slices.Contains([]string{CodeMemory, CodeEngine, CodeDisk}, row.Code) {
		return false
	}
	r, err := m.record(ctx, row)
	if err != nil || r.runs == nil || r.runs.plan.Web == nil || !r.runs.plan.HoldsAddress() {
		return false
	}
	at := m.o.Opens(ctx, row.ID, *r.runs.plan.Web)
	m.mu.Lock()
	defer m.mu.Unlock()
	stays := sure || m.moves.seen[row.ID] == at
	m.moves.seen[row.ID] = at
	return stays && at != "" && at != row.Address && m.moves.tried[row.ID] != at && m.away[row.Machine] == nil
}

func (m *Manager) restartMoved(ctx context.Context, app string) error {
	_, err := m.write(ctx, app, Restart, By{Key: byItself, Owner: true}, func(_ *db.Queries, now db.ServerApp) (jobData, error) {
		// The owner may have stopped it since.
		if now.Wanted != 1 || !slices.Contains([]State{Running, Starting, Failing}, State(now.State)) {
			return jobData{}, ErrState
		}
		return jobData{Plan: now.Plan, Placement: now.Placement, Wanted: true, Was: State(now.State), Moved: true}, nil
	})
	if err == nil {
		m.mu.Lock()
		m.moves.tried[app] = m.moves.seen[app]
		m.mu.Unlock()
	}
	return err
}

// tellMoved names the apps of the restarts that are over. It reads them from their jobs, since the server may have stopped
// between two of them.
func (m *Manager) tellMoved(ctx context.Context, rows []db.ServerApp) {
	now := m.o.Now().Unix()
	m.mu.Lock()
	since := max(m.moves.told, now-int64(patience.Seconds())*int64(len(rows)+1))
	m.mu.Unlock()
	n := Notice{Kind: NoticeMoved}
	for _, r := range rows {
		last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+r.ID))
		if err != nil {
			m.warn(ctx, "a job of a server app was not read", r.ID, err)
			continue
		}
		if last != nil && last.Status == string(JobDone) && last.EndedAt > since && decodeJob(last.Data).Moved {
			n.Apps = append(n.Apps, r.Title)
		}
	}
	if len(n.Apps) == 0 {
		return
	}
	m.mu.Lock()
	m.moves.told = now
	m.mu.Unlock()
	m.o.Tell(ctx, n)
}

// refusal is an engine that refuses to run anything, from the first time until an app is well there again.
type refusal struct{ restarted bool }

// engineAt tells the owner once of an engine that refuses, and orders one restart when that ends nothing that runs.
func (m *Manager) engineAt(ctx context.Context, machine string, rows []db.ServerApp, all []run.AppState) {
	refuses, runs, known := false, false, false
	for _, r := range rows {
		known = known || r.Code == CodeEngine
	}
	for _, a := range all {
		refuses = refuses || a.Why == run.WhyEngine
		runs = runs || slices.ContainsFunc(a.Services, func(s run.ServiceState) bool { return s.State == run.Healthy || s.State == run.Starting })
		if a.State == run.Healthy {
			m.mu.Lock()
			delete(m.engines, machine)
			m.mu.Unlock()
		}
	}
	if !refuses {
		return
	}
	jobs, err := m.o.Store.Q.ServerJobsRunning(ctx)
	if err != nil {
		m.warn(ctx, "the jobs of the server apps were not read", "", err)
		return
	}
	runs = runs || slices.ContainsFunc(jobs, func(j db.ServerJob) bool { return decodeJob(j.Data).Machine == machine })
	m.mu.Lock()
	e := m.engines[machine]
	first := e == nil
	if first {
		e = &refusal{}
		m.engines[machine] = e
	}
	again := !runs && !e.restarted && m.o.EngineAgain != nil
	e.restarted = e.restarted || again
	m.mu.Unlock()
	if again {
		m.o.Log.Warn("the engine for server apps refuses to run anything and is restarted", "machine", machine)
		if err := m.o.EngineAgain(ctx, machine); err != nil {
			m.warn(ctx, "the engine for server apps was not restarted", "", err)
		}
	}
	if first && !known {
		m.o.Tell(ctx, Notice{Kind: NoticeEngine, Machine: machine})
	}
}
