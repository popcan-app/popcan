package serverapps

import (
	"context"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// AccountsOf says how people get an account in an app: Way is empty where it gives them none, and On is false while nobody new gets one.
type AccountsOf struct {
	Way spec.SignInWay
	On  bool
}

func (m *Manager) AccountsIn(ctx context.Context, app string) (AccountsOf, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return AccountsOf{}, err
	}
	return m.accountsOf(ctx, r)
}

func (m *Manager) accountsOf(ctx context.Context, r record) (AccountsOf, error) {
	if r.runs == nil || r.runs.plan.OneSignIn == nil {
		return AccountsOf{}, nil
	}
	out := AccountsOf{Way: r.runs.plan.OneSignIn.Way}
	row, err := some(m.o.Store.Q.ServerAppSignInGet(ctx, r.ID))
	if err != nil || row == nil {
		return out, err
	}
	if out.Way == spec.WayOIDC {
		out.On = row.Open == 1 && r.Machine == ""
	} else {
		out.On = OneSignInState(row.State) == OneSignInOn
	}
	return out, nil
}
