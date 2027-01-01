package serverapps

import (
	"context"
	"slices"
	"sync"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

// FakeArranger does nothing in an app and writes the state it is told to.
type FakeArranger struct {
	mu     sync.Mutex
	Is     ServerAppOneSignIn
	Asks   bool
	Bad    error
	In     func(v Visit) (Entry, error)
	copies []int64
	jobs   int
	fresh  []bool
}

func (f *FakeArranger) Set(change func(f *FakeArranger)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

// Jobs is how many arrangements began.
func (f *FakeArranger) Jobs() int { f.mu.Lock(); defer f.mu.Unlock(); return f.jobs }

// Fresh says of each arrangement whether the app had only been installed.
func (f *FakeArranger) Fresh() []bool { f.mu.Lock(); defer f.mu.Unlock(); return slices.Clone(f.fresh) }

// Restored is from when the data was that came back.
func (f *FakeArranger) Restored() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.copies)
}

func (f *FakeArranger) part() part {
	return part{perform: func(ctx context.Context, w *work) error {
		f.mu.Lock()
		is, bad := f.Is, f.Bad
		if w.step == StepAccount {
			f.jobs++
			f.fresh = append(f.fresh, w.d.Old == "")
		}
		f.mu.Unlock()
		if err := w.m.at(ctx, w.step, "during"); err != nil {
			return err
		}
		if w.step != StepSettings {
			return nil
		}
		q, now := w.m.o.Store.Q, w.m.o.Now().Unix()
		if is.State == OneSignInOn {
			at, err := w.m.addressOf(ctx, w.app)
			if err != nil {
				return err
			}
			if err := q.ServerAppSignInShut(ctx, db.ServerAppSignInShutParams{App: w.app, Now: now}); err != nil {
				return err
			}
			if _, err := q.ServerAppSignInOpen(ctx, db.ServerAppSignInOpenParams{App: w.app, Address: at, Now: now}); err != nil {
				return err
			}
			return bad
		}
		if is.State != "" {
			if err := q.ServerAppSignInState(ctx, db.ServerAppSignInStateParams{App: w.app, State: string(is.State), Code: is.Code, Now: now}); err != nil {
				return err
			}
		}
		return bad
	}}
}

func (f *FakeArranger) open(_ context.Context, _ string, v Visit) (Entry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.In == nil {
		return Entry{}, ErrNoSignIn
	}
	return f.In(v)
}

func (f *FakeArranger) restored(_ context.Context, _ string, copied int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.copies = append(f.copies, copied)
	return nil
}

func (f *FakeArranger) place(context.Context, string) (oidc.Place, error) {
	return oidc.Place{}, oidc.ErrOff
}

func (f *FakeArranger) state(context.Context, string) (*ServerAppOneSignIn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Is.Way == "" && len(f.Is.Settings) == 0 {
		return nil, nil
	}
	is := f.Is
	return &is, nil
}

func (f *FakeArranger) asksPopcan(context.Context, string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Asks, nil
}

func (m *Manager) ArrangedBy(f *FakeArranger) { m.arranger = f }

func (m *Manager) FollowArrangements(ctx context.Context) { m.followArrangements(ctx) }

func (m *Manager) Works() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.working) > 0
}

func (m *Manager) OrderArrange(ctx context.Context, app string, anew bool, by By) (ServerJob, error) {
	return m.orderArrange(ctx, app, anew, by)
}

func (m *Manager) WithSignIn(s run.Slot, machine string) run.Slot {
	m.withSignIn(&s, machine)
	return s
}

func (m *Manager) WithWays(ctx context.Context, s run.Slot, machine string) (run.Slot, error) {
	err := m.withWays(ctx, &s, machine)
	return s, err
}

var ProvedArranged = provedArranged
