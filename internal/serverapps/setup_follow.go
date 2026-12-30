package serverapps

import (
	"context"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/store/db"
)

// setupNews is what happened to an app that its agent does not know: a word for it, or comes while it still happens.
type setupNews struct {
	word      SetupWord
	code, job string
	comes     bool
}

func (m *Manager) setupNews(ctx context.Context, row db.ServerAppSetup) (setupNews, error) {
	n, err := m.jobNews(ctx, row)
	if err == nil && n.word == "" && !n.comes && row.Refused == 1 {
		n = setupNews{word: SayRefused}
	}
	return n, err
}

func (m *Manager) jobNews(ctx context.Context, row db.ServerAppSetup) (setupNews, error) {
	last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+row.App))
	if err != nil || last == nil || last.ID == row.ToldJob {
		return setupNews{}, err
	}
	n := setupNews{job: last.ID, code: last.Code}
	kind, over := JobKind(last.Kind), last.Status != string(JobRunning)
	switch {
	case slices.Contains([]JobKind{Install, Change, Update}, kind):
		if last.Actor != ownersKey && !decodeJob(last.Data).Setup {
			// An update that comes by itself, or another agent, wakes no setup.
			return setupNews{}, nil
		}
		n.word = SayFailed
		if last.Status == string(JobDone) {
			n.word = SayRuns
		}
	case kind == Copy:
		if d := decodeJob(last.Data); d.Copy == nil || !d.Copy.Setup {
			return setupNews{}, nil
		}
		m.mu.Lock()
		over = over && !m.trialled[last.ID]
		m.mu.Unlock()
		n.word = SayFailed
		if last.Status == string(JobDone) {
			n.word = SayCopied
		}
	case kind == Remove:
		// A plan of an app that never ran is refused by removing it.
		at, err := some(m.o.Store.Q.ServerAppGet(ctx, row.App))
		if err != nil || over && at != nil {
			return setupNews{}, err
		}
		n.word = SayRefused
	default:
		return setupNews{}, nil
	}
	if !over {
		return setupNews{comes: true}, nil
	}
	return n, nil
}

func (m *Manager) trialling(job string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.trialled[job] = true
}

func (m *Manager) trialOver(job string) {
	m.mu.Lock()
	delete(m.trialled, job)
	m.mu.Unlock()
	m.SetupRests()
}

// SetupHeard notes that the owner said something, so the setup may go on by itself for a while again.
func (m *Manager) SetupHeard(ctx context.Context, app string) error {
	_, err := m.o.Store.Q.ServerAppSetupHeard(ctx, app)
	return err
}

// SetupWrote hears what the owner wrote in a chat of a setup. After its report the setup goes on in that chat.
func (m *Manager) SetupWrote(ctx context.Context, app, chat string) error {
	x, err := m.setupOf(ctx, app)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	n, err := m.o.Store.Q.ServerAppSetupAgain(ctx, db.ServerAppSetupAgainParams{Kind: string(x.kind()), Chat: chat, App: app})
	if err != nil {
		return err
	}
	if n > 0 {
		m.ring()
		return m.setupKnows(ctx, app)
	}
	return m.SetupHeard(ctx, app)
}

// SetupRests says that the chat of a setup came to rest, or that something else happened it may have to hear.
func (m *Manager) SetupRests() {
	select {
	case m.setups <- struct{}{}:
	default:
	}
}

func (m *Manager) keepSetups(ctx context.Context) {
	for {
		m.followSetups(ctx)
		wait, done := context.WithTimeout(ctx, lookEvery)
		select {
		case <-m.setups:
		case <-wait.Done():
		}
		done()
		if ctx.Err() != nil {
			return
		}
	}
}

func (m *Manager) followSetups(ctx context.Context) {
	if m.o.Chats == nil || !m.o.On(ctx) {
		return
	}
	rows, err := m.o.Store.Q.ServerAppSetupsOpen(ctx)
	if err != nil {
		m.warn(ctx, "the setups of server apps were not read", "", err)
		return
	}
	for _, row := range rows {
		err := m.followSetup(ctx, row.App)
		_, later := errors.AsType[*SetupError](err)
		if err != nil && !later && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrBusy) {
			m.warn(ctx, "the agent of a setup was not told how it goes on, and is told later", row.App, err)
		}
	}
}

// followSetup tells the agent only while its chat rests. One that was stopped, failed or waits for an answer is left alone.
func (m *Manager) followSetup(ctx context.Context, app string) error {
	leave, err := m.locks.take(ctx, "setup:"+app)
	if err != nil {
		return err
	}
	defer leave()
	row, err := some(m.o.Store.Q.ServerAppSetupGet(ctx, app))
	if err != nil || row == nil || row.EndedAt > 0 {
		return err
	}
	n, err := m.setupNews(ctx, *row)
	if err != nil {
		return err
	}
	if n.word == "" && !n.comes && row.Report != "" {
		return m.restSetup(ctx, *row)
	}
	if n.word == "" || row.Rounds >= MaxRounds {
		return nil
	}
	st, err := m.o.Chats.State(ctx, row.Chat)
	if err != nil || st.State != SetupNone {
		return err
	}
	// A full chat takes no word: the setup rests until the owner goes on with it in a new one.
	if err := m.o.Chats.GoOn(ctx, row.Chat, n.word, n.code, false); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	late := context.WithoutCancel(ctx)
	if n.word == SayRefused {
		_, err = m.o.Store.Q.ServerAppSetupRefused(late, db.ServerAppSetupRefusedParams{App: app})
	}
	if n.job != "" {
		_, told := m.o.Store.Q.ServerAppSetupTold(late, db.ServerAppSetupToldParams{Job: n.job, App: app})
		err = errors.Join(err, told)
	}
	m.ring()
	return err
}

// restSetup ends a setup again that the owner went on with after its report, once its agent has nothing left to do.
func (m *Manager) restSetup(ctx context.Context, row db.ServerAppSetup) error {
	x, err := m.setupOf(ctx, row.App)
	if err != nil {
		return err
	}
	is, err := m.setupState(ctx, x, row.App, &row)
	if err != nil || is.State != SetupDone {
		return err
	}
	if _, err := m.o.Store.Q.ServerAppSetupRest(ctx, db.ServerAppSetupRestParams{Now: is.Ended, App: row.App, Chat: row.Chat}); err != nil {
		return err
	}
	// The owner may have written just now.
	if st, err := m.o.Chats.State(ctx, row.Chat); err != nil || st.State != SetupNone {
		return errors.Join(err, m.SetupWrote(ctx, row.App, row.Chat))
	}
	return nil
}

func (m *Manager) setupRefused(ctx context.Context, app string) {
	if _, err := m.o.Store.Q.ServerAppSetupRefused(ctx, db.ServerAppSetupRefusedParams{Refused: 1, App: app}); err != nil {
		m.warn(ctx, "that the owner refused a plan was not kept for a setup", app, err)
	}
	m.setupSaid(ctx, app)
}

func (m *Manager) setupSaid(ctx context.Context, app string) {
	if err := m.SetupHeard(ctx, app); err != nil {
		m.warn(ctx, "what the owner said was not counted for a setup", app, err)
	}
	m.SetupRests()
}

// forgetSetup leaves the setup of an app that never ran, whose agent still hears that the owner refused it.
func (m *Manager) forgetSetup(ctx context.Context, app string) error {
	q := m.o.Store.Q
	if _, err := q.ServerAppRecipeDelete(ctx, app); err != nil {
		return err
	}
	at, err := some(q.ServerAppGet(ctx, app))
	if err != nil || at == nil || at.Plan == "" {
		return err
	}
	_, err = q.ServerAppSetupDelete(ctx, app)
	return err
}
