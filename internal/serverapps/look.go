package serverapps

import (
	"context"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

// look writes down how the apps are and tells the owner what changed for the worse. It starts and stops nothing.
func (m *Manager) look(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	if !m.o.On(ctx) {
		m.mu.Lock()
		clear(m.away)
		m.mu.Unlock()
		return
	}
	rows, err := m.o.Store.Q.ServerAppList(ctx)
	if err != nil {
		m.warn(ctx, "the server apps were not read", "", err)
		return
	}
	apps := map[string][]db.ServerApp{}
	for _, r := range rows {
		if s := State(r.State); s != Draft && s != Removed && r.Placement > 0 {
			apps[r.Machine] = append(apps[r.Machine], r)
		}
	}
	for machine, rows := range apps {
		began := m.o.Now().Unix()
		var all []run.AppState
		rt, err := m.o.Runtimes.Apps(ctx, machine)
		if err == nil {
			all, err = rt.State(ctx)
		}
		if ctx.Err() != nil || !m.o.On(ctx) {
			return
		}
		if m.answered(ctx, machine, err); err != nil {
			continue
		}
		for _, r := range rows {
			if err := m.note(ctx, r.ID, pick(all, r.ID), began); err != nil {
				m.warn(ctx, "the state of a server app was not kept", r.ID, err)
			}
		}
		// An update of Popcan leaves its old image behind, whatever the apps do.
		if now := m.o.Now(); now.Sub(m.swept[machine]) >= sweepEvery {
			m.swept[machine] = now
			m.tidy(ctx, machine)
		}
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
	changed := err == nil && a != nil || err != nil && (a == nil || now.Sub(a.since) < awayShown+lookEvery)
	m.mu.Unlock()
	if kind != "" {
		m.o.Tell(ctx, Notice{Kind: kind})
	}
	if changed {
		m.ring()
	}
}

// seen is what an app is by what its machine says. ok is false when that says nothing new.
func seen(r db.ServerApp, st *run.AppState) (state State, code string, ok bool) {
	wanted := r.Wanted == 1
	switch {
	case st == nil && wanted:
		return Failing, CodeGone, true
	case st == nil:
		return Stopped, "", true
	case st.Placement != r.Placement:
		return Failing, CodePlacement, true
	case st.State == run.Healthy:
		switch {
		case st.Plan != r.Plan:
			code = CodeOtherPlan
		case slices.ContainsFunc(st.Services, func(s run.ServiceState) bool { return s.Memory }):
			code = CodeLimit
		}
		return Running, code, true
	case st.State == run.Starting:
		return "", "", false
	case !wanted && st.State != run.Failing:
		if State(r.State) == Stopped {
			code = r.Code
		}
		return Stopped, code, true
	}
	switch err := why(st); {
	case errors.Is(err, errDisk):
		code = CodeDisk
	case errors.Is(err, errMemory):
		code = CodeMemory
	case errors.Is(err, errLimit):
		code = CodeLimit
	case errors.Is(err, errEnded), st.State == run.Prepared:
		code = CodeEnded
	default:
		code = CodeUnhealthy
	}
	return Failing, code, true
}

// note leaves out an app a job worked on since the machine was asked: what it said then may be over.
func (m *Manager) note(ctx context.Context, app string, st *run.AppState, asked int64) error {
	var was, is db.ServerApp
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
		if row.Plan == "" && st != nil && st.State == run.Healthy && st.Placement == row.Placement {
			if err := m.late(ctx, q, *row, st.Plan); err != nil {
				return err
			}
			if is, err = q.ServerAppGet(ctx, app); err != nil {
				return err
			}
		}
		state, code, ok := seen(is, st)
		if !ok || State(is.State) == state && is.Code == code {
			return nil
		}
		is.State, is.Code = string(state), code
		_, err = q.ServerAppStateSet(ctx, db.ServerAppStateSetParams{State: is.State, Code: code, Now: m.o.Now().Unix(), ID: app})
		return err
	})
	if err != nil || is.ID == "" {
		return err
	}
	if was != is {
		m.ring()
	}
	m.tellTrouble(ctx, was, is)
	return nil
}

// late is an app that became healthy after its installation had given up waiting.
func (m *Manager) late(ctx context.Context, q *db.Queries, r db.ServerApp, hash string) error {
	row, err := some(q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: r.ID, Hash: hash}))
	if err != nil || row == nil {
		return err
	}
	k, err := opened(row)
	if err != nil {
		return err
	}
	_, err = q.ServerAppPlanSwitch(ctx, db.ServerAppPlanSwitchParams{Plan: hash, Title: k.plan.Title, ID: r.ID})
	return err
}

// tellTrouble waits before it speaks of an app that does not answer its check, which may be over in a moment.
func (m *Manager) tellTrouble(ctx context.Context, was, is db.ServerApp) {
	changed := was.Code != is.Code && is.Code != ""
	m.mu.Lock()
	switch {
	case is.Code != CodeUnhealthy:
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
	if changed {
		m.o.Tell(ctx, Notice{App: is.ID, Title: is.Title, Kind: NoticeTrouble, Code: is.Code})
	}
}
