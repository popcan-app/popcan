package serverapps

import (
	"context"
	"database/sql"
	"errors"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/store/db"
)

// arranger sets up the sign-in with Popcan and the first settings of apps, and knows how far that is.
type arranger interface {
	// part is the job Arrange with its four steps, for partOf.
	part() part
	// open is an opening by a sign-in with Popcan. ErrNoSignIn: use the recipe.
	open(ctx context.Context, app string, v Visit) (Entry, error)
	// restored forgets what is younger than the copy that was put back.
	restored(ctx context.Context, app string, copied int64) error
	// place answers oidc.Apps from the kept state. Without an Address SignInOf adds it.
	place(ctx context.Context, app string) (oidc.Place, error)
	// state is what the panel shows, nil for an app with neither.
	state(ctx context.Context, app string) (*ServerAppOneSignIn, error)
	// asksPopcan says that people of the app may depend on the sign-in with Popcan, so it is not moved.
	asksPopcan(ctx context.Context, app string) (bool, error)
}

// unarranged is a Popcan that sets up nothing in apps.
type unarranged struct{}

var _ arranger = unarranged{}

func (unarranged) part() part {
	return part{perform: func(context.Context, *work) error { return ErrNotBuilt }}
}

func (unarranged) open(context.Context, string, Visit) (Entry, error) { return Entry{}, ErrNoSignIn }

func (unarranged) restored(context.Context, string, int64) error { return nil }

func (unarranged) place(context.Context, string) (oidc.Place, error) {
	return oidc.Place{}, oidc.ErrOff
}

func (unarranged) state(context.Context, string) (*ServerAppOneSignIn, error) { return nil, nil }

func (unarranged) asksPopcan(context.Context, string) (bool, error) { return false, nil }

var _ oidc.Apps = (*Manager)(nil)

func (m *Manager) SignInOf(ctx context.Context, app string) (oidc.Place, error) {
	p, err := m.arranger.place(ctx, app)
	if err == nil && p.Address == "" {
		p.Address, err = m.addressOf(ctx, app)
	}
	return p, err
}

// Seen keeps where the owner opened an app. The door calls it only for a valid session of the owner.
func (m *Manager) Seen(ctx context.Context, app, address string) error {
	return m.o.Store.Q.ServerAppSignInSeen(ctx, db.ServerAppSignInSeenParams{App: app, Address: address, Now: m.o.Now().Unix()})
}

// addressOf is where an app opens, also while nobody asks: then it is where the owner opened it last. Empty is not known.
func (m *Manager) addressOf(ctx context.Context, app string) (string, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return "", err
	}
	if r.runs == nil || r.runs.plan.Web == nil {
		return "", ErrNotFound
	}
	if at := m.o.Opens(ctx, app, *r.runs.plan.Web); at != "" {
		return at, nil
	}
	row, err := m.o.Store.Q.ServerAppSignInGet(ctx, app)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return row.Seen, err
}
