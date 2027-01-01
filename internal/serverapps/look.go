package serverapps

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// look writes down how the apps are and tells the owner what changed for the worse. It starts and stops nothing. The
// answer says that an app or a machine is on its way, so that the next look should come soon.
func (m *Manager) look(ctx context.Context) (soon bool) {
	if ctx.Err() != nil {
		return false
	}
	if !m.o.On(ctx) {
		m.mu.Lock()
		clear(m.away)
		clear(m.engines)
		for app := range m.troubled {
			// The time until the owner hears of it begins anew with the engine.
			m.troubled[app] = m.o.Now()
		}
		m.looked, m.began = false, m.o.Now()
		m.mu.Unlock()
		return false
	}
	rows, err := m.o.Store.Q.ServerAppList(ctx)
	if err != nil {
		m.warn(ctx, "the server apps were not read", "", err)
		return false
	}
	apps := map[string][]db.ServerApp{}
	for _, r := range rows {
		if s := State(r.State); s != Draft && s != Removed && r.Placement > 0 {
			apps[r.Machine] = append(apps[r.Machine], r)
		}
	}
	var wg sync.WaitGroup
	var hurry atomic.Bool
	for machine, rows := range apps {
		wg.Go(func() {
			if m.lookAt(ctx, machine, rows) {
				hurry.Store(true)
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil || !m.o.On(ctx) {
		return false
	}
	m.mu.Lock()
	first := !m.looked
	m.looked = true
	m.mu.Unlock()
	if first {
		m.ring()
	}
	return hurry.Load()
}

func (m *Manager) lookAt(ctx context.Context, machine string, rows []db.ServerApp) (soon bool) {
	began := m.o.Now().Unix()
	asked := ctx
	if machine != "" {
		// Another machine must not hold back the look at this one.
		var stop context.CancelFunc
		asked, stop = context.WithTimeout(ctx, lookEvery)
		defer stop()
	}
	var all []run.AppState
	rt, err := m.o.Runtimes.Apps(asked, machine)
	if err == nil {
		all, err = rt.State(asked)
		all, err = m.standing(asked, all, err)
	}
	if ctx.Err() != nil || !m.o.On(ctx) {
		return false
	}
	if errors.Is(err, ErrLost) {
		for _, r := range rows {
			if err := m.markLost(ctx, r); err != nil {
				m.warn(ctx, "the state of a server app was not kept", r.ID, err)
			}
		}
		return false
	}
	if m.answered(ctx, machine, err); err != nil {
		return m.absent(machine) < tellAfter
	}
	m.measured(machine, rows, all)
	m.startReturned(ctx, machine, rows, all)
	m.startWaiting(ctx, rows, all)
	short := []Notice{}
	for _, r := range rows {
		state, told, err := m.note(ctx, r.ID, pick(all, r.ID), began)
		if err != nil {
			m.warn(ctx, "the state of a server app was not kept", r.ID, err)
		}
		soon = soon || state == Starting
		switch {
		case told == nil:
		case told.Code == CodeEngine, told.Code == CodeDiskAway:
			// The owner hears of the machine and of the disk.
		case told.Code == CodeMemory:
			short = append(short, *told)
		default:
			if slices.Contains([]string{CodeEnded, CodeLimit, CodePart}, told.Code) {
				told.Log = m.last(asked, machine, r.ID)
			}
			m.o.Tell(ctx, *told)
		}
	}
	if len(short) == 1 {
		m.o.Tell(ctx, short[0])
	} else if len(short) > 1 {
		n := Notice{Kind: NoticeTrouble, Code: CodeMemory}
		for _, x := range short {
			n.Apps = append(n.Apps, x.Title)
		}
		m.o.Tell(ctx, n)
	}
	m.engineAt(ctx, machine, rows, all)
	// An update of Popcan leaves its old image behind, whatever the apps do.
	now := m.o.Now()
	m.mu.Lock()
	due := now.Sub(m.swept[machine]) >= sweepEvery
	if due {
		m.swept[machine] = now
	}
	m.mu.Unlock()
	if due {
		m.tidy(asked, machine)
	}
	return soon
}

// settle makes the plans that a stop of the server between the files and their plan left out. A file that is refused has
// none and is read once more. It answers false when it has to come again.
func (m *Manager) settle(ctx context.Context) bool {
	if !m.o.On(ctx) {
		return false
	}
	trees, err := m.o.Files.Newest(ctx)
	if err != nil {
		m.warn(ctx, "the files of the server apps were not read", "", err)
		return false
	}
	done := true
	for app, tree := range trees {
		row, err := some(m.o.Store.Q.ServerAppGet(ctx, app))
		if err != nil || row != nil && State(row.State) == Removed {
			continue
		}
		newest, err := some(m.o.Store.Q.ServerAppPlanNewest(ctx, app))
		if err != nil || newest != nil && newest.Tree == tree {
			continue
		}
		f, err := m.o.Files.Get(ctx, app, tree)
		if err == nil {
			_, err = m.putDraft(ctx, app, f, By{Key: "owner", Owner: true}, tree)
		}
		if errors.Is(err, ErrUnavailable) || errors.Is(err, run.ErrRegistry) || errors.Is(err, run.ErrRegistryLimit) {
			done = false
		} else if err != nil && !errors.Is(err, ErrChanged) {
			m.warn(ctx, "a file of a server app without a plan got none", app, err)
		}
	}
	return done
}

func (m *Manager) absent(machine string) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a := m.away[machine]; a != nil {
		return m.o.Now().Sub(a.since)
	}
	return 0
}

func (m *Manager) measured(machine string, rows []db.ServerApp, all []run.AppState) {
	m.mu.Lock()
	news := false
	if len(all) > 0 {
		m.shared[machine] = all[0].AllShared
	}
	for _, r := range rows {
		if a := pick(all, r.ID); a != nil {
			news = news || (m.sizes[r.ID].own == 0) != (a.Disk == 0)
			m.sizes[r.ID] = size{own: a.Disk, shared: a.Shared, images: a.Images}
			up := []string{}
			for _, s := range a.Services {
				if s.State == run.Healthy {
					up = append(up, s.Service)
				}
			}
			news = news || !slices.Equal(m.up[r.ID], up)
			m.up[r.ID] = up
		}
	}
	m.mu.Unlock()
	if news {
		m.ring()
	}
}

func (m *Manager) answered(ctx context.Context, machine string, err error) {
	now := m.o.Now()
	m.mu.Lock()
	a, kind := m.away[machine], ""
	switch {
	case err == nil && a != nil:
		delete(m.away, machine)
		if a.told {
			kind = NoticeHere
		}
	case err == nil:
	case a == nil:
		m.away[machine] = &absence{since: now}
	case !a.told && now.Sub(a.since) >= tellAfter:
		a.told, kind = true, NoticeAway
	}
	turned := false
	if a := m.away[machine]; a != nil {
		known := errors.Is(err, wire.ErrAway)
		turned, a.known = known != a.known, known
	}
	changed := turned || err == nil && a != nil || err != nil && (a == nil || now.Sub(a.since) < awayShown+lookEvery)
	m.mu.Unlock()
	if kind != "" {
		m.o.Tell(ctx, Notice{Kind: kind, Machine: machine})
	}
	if changed {
		m.ring()
	}
}

// Returned is told that a machine came back as itself after it had been a server of its own. That stopped its apps, and
// those that should run start again.
func (m *Manager) Returned(machine string) {
	m.mu.Lock()
	m.returned[machine] = true
	m.mu.Unlock()
	m.kick()
}

func (m *Manager) startReturned(ctx context.Context, machine string, rows []db.ServerApp, all []run.AppState) {
	m.mu.Lock()
	back := m.returned[machine]
	m.mu.Unlock()
	if !back {
		return
	}
	again := false
	for _, r := range rows {
		st := pick(all, r.ID)
		if r.Wanted != 1 || st == nil || st.State != run.Stopped || st.Why != "" || st.Before || st.Placement != r.Placement {
			continue
		}
		if _, err := m.Restart(ctx, r.ID, By{Key: "owner", Owner: true}); err != nil {
			again = again || !errors.Is(err, ErrState)
			m.warn(ctx, "a server app on a server that came back did not start", r.ID, err)
		}
	}
	if again {
		return
	}
	m.mu.Lock()
	delete(m.returned, machine)
	m.mu.Unlock()
}

// passing are the troubles of an app that are over when its machine says that it starts.
var passing = []string{CodeMemory, CodeUnhealthy, CodeEngine, CodeHost, CodeDiskAway}

// givenUp is a part of an app that ended and is left off. One that did its work ended with 0.
func givenUp(s run.ServiceState) bool {
	return s.State == run.Failing || s.State == run.Stopped && (s.Exit != 0 || s.Memory)
}

// seen is what an app is by what its machine says. ok is false when that says nothing new.
func seen(r db.ServerApp, st *run.AppState, data bool) (state State, code string, ok bool) {
	wanted := r.Wanted == 1
	switch {
	case st == nil && data && !isBroken(r):
		return map[bool]State{true: Failing, false: Stopped}[wanted], CodeNoData, true
	case st == nil && wanted:
		return Failing, CodeGone, true
	case st == nil:
		if isBroken(r) {
			code = r.Code
		}
		return Stopped, code, true
	case st.Before:
		return Failing, CodeBefore, true
	case st.Placement != r.Placement:
		return Failing, CodePlacement, true
	case st.Why == run.WhyAway && wanted:
		return Failing, CodeDiskAway, true
	case st.Why == run.WhyAway && !isBroken(r):
		return Stopped, CodeDiskAway, true
	case st.Why == run.WhyGone && !isBroken(r):
		return map[bool]State{true: Failing, false: Stopped}[wanted], CodeNoData, true
	case st.State == run.Healthy:
		switch {
		case st.Plan != r.Plan:
			code = CodeOtherPlan
		case slices.ContainsFunc(st.Services, givenUp):
			code = CodePart
		case slices.ContainsFunc(st.Services, func(s run.ServiceState) bool { return s.Memory }):
			code = CodeLimit
		}
		return Running, code, true
	case st.State == run.Starting && wanted && (r.State == string(Running) || r.State == string(Failing) && slices.Contains(passing, r.Code)):
		return Starting, "", true
	case st.State == run.Starting:
		return "", "", false
	case !wanted && st.State != run.Failing:
		if State(r.State) == Stopped && r.Code != CodeNoData && r.Code != CodeDiskAway {
			code = r.Code
		}
		return Stopped, code, true
	case (st.State == run.Stopped || st.State == run.Prepared) && st.Why == "" && r.State == string(Failing) && r.Code != "":
		// Why it does not run is known better from then.
		return "", "", false
	}
	switch err := why(st); {
	case errors.Is(err, errDisk):
		code = CodeDisk
	case errors.Is(err, errMemory):
		code = CodeMemory
	case errors.Is(err, errLimit):
		code = CodeLimit
	case errors.Is(err, errPlan):
		code = CodeUnreadable
	case errors.Is(err, run.ErrEngine):
		code = CodeEngine
	case errors.Is(err, run.ErrHost):
		code = CodeHost
	case errors.Is(err, errEnded), st.State == run.Prepared:
		code = CodeEnded
	default:
		code = CodeUnhealthy
	}
	return Failing, code, true
}

// note leaves out an app a job worked on since the machine was asked: what it said then may be over.
func (m *Manager) note(ctx context.Context, app string, st *run.AppState, asked int64) (State, *Notice, error) {
	var was, is db.ServerApp
	var silent []string
	err := m.o.Store.Tx(ctx, func(q *db.Queries) error {
		row, err := some(q.ServerAppGet(ctx, app))
		if err != nil || row == nil {
			return err
		}
		last, err := some(q.ServerJobLast(ctx, thingPrefix+app))
		if err != nil || last != nil && (last.Status == string(JobRunning) || last.EndedAt >= asked) {
			return err
		}
		if s := State(row.State); s == Draft || s == Removed {
			return nil
		}
		was, is = *row, *row
		if err := followSeat(ctx, q, *row, st); err != nil {
			return err
		}
		if st != nil && st.Host != "" && st.Host != row.InnerHost && st.Placement == row.Placement {
			if _, err := q.ServerAppInnerHostSet(ctx, db.ServerAppInnerHostSetParams{InnerHost: st.Host, ID: app}); err != nil {
				return err
			}
		}
		if row.Plan == "" && st != nil && st.State == run.Healthy && st.Placement == row.Placement {
			if err := m.late(ctx, q, *row, st.Plan); err != nil {
				return err
			}
			if is, err = q.ServerAppGet(ctx, app); err != nil {
				return err
			}
		}
		rec, err := recordOf(ctx, q, is)
		if err != nil {
			return err
		}
		if rec.runs != nil && st != nil {
			silent = silentPages(rec.runs.plan, *st)
		}
		state, code, ok := seen(is, st, rec.mayHaveData())
		if rec.unread {
			if !ok {
				state, code = State(is.State), is.Code
			}
			state, code = rec.told(state, code)
			ok = true
		}
		if !ok || State(is.State) == state && is.Code == code {
			return nil
		}
		is.State, is.Code = string(state), code
		_, err = q.ServerAppStateSet(ctx, db.ServerAppStateSetParams{State: is.State, Code: code, Now: m.o.Now().Unix(), ID: app})
		return err
	})
	if err != nil || is.ID == "" {
		return "", nil, err
	}
	if was != is {
		m.ring()
	}
	n := m.trouble(was, is)
	if n != nil && n.Code == CodeUnhealthy {
		n.Pages = silent
	}
	return State(is.State), n, nil
}

// silentPages are the titles of the pages that are not well, none for an app with one page.
func silentPages(p spec.Plan, st run.AppState) []string {
	out := []string{}
	if len(p.Pages) == 0 {
		return out
	}
	for _, x := range p.Webs() {
		if !slices.ContainsFunc(st.Services, func(s run.ServiceState) bool { return s.Service == x.Service && s.State == run.Healthy }) {
			out = append(out, x.Title)
		}
	}
	return out
}

// late is an app that became healthy after its installation had given up waiting.
func (m *Manager) late(ctx context.Context, q *db.Queries, r db.ServerApp, hash string) error {
	row, err := some(q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: r.ID, Hash: hash}))
	if err != nil || row == nil {
		return err
	}
	k := opened(row)
	if k == nil {
		return nil
	}
	_, err = switchPlan(ctx, q, r.ID, hash, k.plan)
	return err
}

// trouble is what to tell the owner, nil for nothing. It waits before it speaks of a check that is not answered, by the app or
// by a part of it: that may be over in a moment.
func (m *Manager) trouble(was, is db.ServerApp) *Notice {
	// An app that was off before its data was missed came with a backup, and the owner knows of that.
	changed := was.Code != is.Code && is.Code != "" && (is.Code != CodeNoData || State(is.State) != Stopped)
	m.mu.Lock()
	switch {
	case is.Code != CodeUnhealthy && is.Code != CodePart:
		delete(m.troubled, is.ID)
	case changed:
		m.troubled[is.ID] = m.o.Now()
		changed = false
	default:
		since, waits := m.troubled[is.ID]
		if changed = waits && m.o.Now().Sub(since) >= tellAfter; changed {
			delete(m.troubled, is.ID)
		}
	}
	m.mu.Unlock()
	if !changed {
		return nil
	}
	return &Notice{App: is.ID, Title: is.Title, Kind: NoticeTrouble, Code: is.Code}
}
