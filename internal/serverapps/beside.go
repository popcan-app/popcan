package serverapps

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

// besideWait is how long the folders of a trial may take to go.
const besideWait = time.Minute

// trial is a copy that is put back beside its app, only to see whether it works.
type trial struct {
	stop context.CancelFunc
	over chan struct{}
}

// lies notes that this job may leave folders beside those of the app.
func (w *work) lies(ctx context.Context) error {
	if slices.Contains(w.d.Beside, w.id) {
		return nil
	}
	w.d.Beside = append(w.d.Beside, w.id)
	return w.save(ctx)
}

func (m *Manager) clearedOf(job string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cleared[job] = true
}

// beside are the jobs up to this one that may have folders beside those of their app.
func (m *Manager) beside(j db.ServerJob) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.DeleteFunc(decodeJob(j.Data).Beside, func(id string) bool { return m.cleared[id] })
}

// clearBeside drops what jobs left beside the folders of their app. What lies beside an app that is broken or was
// removed with its data kept stays until it is well again: it may be the better half.
func (m *Manager) clearBeside(ctx context.Context, now time.Time) {
	rows, err := m.o.Store.Q.ServerAppList(ctx)
	if err != nil {
		m.warn(ctx, "the server apps were not read", "", err)
		return
	}
	for _, r := range rows {
		last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+r.ID))
		if err != nil || last == nil || last.Status == string(JobRunning) || isBroken(r) || State(r.State) == Removed {
			continue
		}
		for _, job := range m.beside(*last) {
			m.mu.Lock()
			busy := m.trials[r.ID] != nil || m.working[last.ID]
			m.mu.Unlock()
			if at, ok := m.left.tried[job]; busy || ok && now.Sub(at) < cleanEvery {
				continue
			}
			m.left.tried[job] = now
			if err := m.dropBeside(ctx, r.Machine, r.ID, r.Placement, job); err != nil && !outOfReach(err) {
				m.warn(ctx, "folders of a copy are left beside those of a server app", r.ID, err)
			}
		}
	}
}

func (m *Manager) dropBeside(ctx context.Context, machine, app string, placement int64, job string) error {
	ctx, stop := context.WithTimeout(ctx, cleanWithin)
	defer stop()
	rt, err := m.o.Runtimes.Apps(ctx, machine)
	if err != nil {
		return err
	}
	if err := m.dropBucketsOf(ctx, job); err != nil {
		return err
	}
	f, err := run.CopiesOf(rt)
	if err == nil {
		err = f.DropBeside(ctx, app, placement, job)
	}
	if err == nil || errors.Is(err, run.ErrNotFound) || errors.Is(err, errors.ErrUnsupported) {
		m.clearedOf(job)
		return nil
	}
	return err
}

// try puts the copy a job chose back beside the app, its databases into a container of their own without a network, and
// drops it again. The job is over, so nothing waits for it, and the next job of the app ends it.
func (m *Manager) try(ctx context.Context, w *work) {
	t, ok := m.o.Copier.(Trier)
	if !ok || w.kind != Copy || w.d.Copy == nil || w.d.Copy.Try == "" || ctx.Err() != nil {
		return
	}
	inner, stop := context.WithCancel(ctx)
	x := &trial{stop: stop, over: make(chan struct{})}
	m.mu.Lock()
	taken := m.trials[w.app] != nil
	if !taken {
		m.trials[w.app] = x
		delete(m.cleared, w.id)
	}
	m.mu.Unlock()
	if taken {
		stop()
		return
	}
	defer func() {
		stop()
		m.mu.Lock()
		delete(m.trials, w.app)
		m.mu.Unlock()
		close(x.over)
		m.clean()
	}()
	// A job that began before the trial was known does not end it.
	last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+w.app))
	if err != nil || last == nil || last.ID != w.id || last.Status == string(JobRunning) {
		return
	}
	rt, err := m.o.Runtimes.Apps(inner, w.d.Machine)
	if err == nil {
		err = t.Try(inner, rt, w.app, w.d.Placement, w.id, w.d.Copy.Try)
	}
	cut := inner.Err() != nil
	if ctx.Err() == nil {
		away, done := context.WithTimeout(ctx, besideWait)
		if left := m.dropBeside(away, w.d.Machine, w.app, w.d.Placement, w.id); left != nil {
			m.warn(ctx, "what a trial brought stays beside the app for now", w.app, left)
		}
		done()
	}
	if cut || outOfReach(err) {
		return
	}
	if err := t.Tried(ctx, w.app, w.d.Copy.Try, err); err != nil {
		m.warn(ctx, "how the trial of a copy ended was not kept", w.app, err)
	}
}

// endTrial cuts a trial of the app and waits until what it brought is gone.
func (m *Manager) endTrial(ctx context.Context, app string) error {
	m.mu.Lock()
	x := m.trials[app]
	m.mu.Unlock()
	if x == nil {
		return nil
	}
	x.stop()
	select {
	case <-x.over:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
