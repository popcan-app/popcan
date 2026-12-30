package serverapps

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// ServerAppKnown is a first sign-in that is the same for everybody who installs the app.
type ServerAppKnown struct {
	Login    string `json:"login" doc:"Empty when the app asks for a password alone"`
	Password string `json:"password"`
}

// ErrKnown is a login everybody knows, which is no login of the owner.
var ErrKnown = errors.New("serverapps: everybody knows this password")

// known is nil once the password was changed.
func knownOf(row db.ServerApp, p spec.Plan) *shelf.Known {
	if row.KnownChangedAt > 0 {
		return nil
	}
	return shelf.KnownOf(p)
}

func knownFor(k *shelf.Known) *ServerAppKnown {
	if k == nil {
		return nil
	}
	return &ServerAppKnown{k.Login, k.Password}
}

// behindDoor is the page of an app that lets nobody in without Popcan's sign-in, whatever its plan says.
func behindDoor(w *spec.Web) *spec.Web {
	if w == nil {
		return nil
	}
	out := *w
	out.SignIn, out.Open, out.Outside = spec.SignInPopcan, nil, false
	return &out
}

func opensToAll(w *spec.Web) bool {
	return w != nil && (w.Outside || w.SignIn == spec.SignInApp || len(w.Open) > 0)
}

func knownLine(w spec.Web) spec.Line {
	return spec.Line{Answer: spec.Refused, Code: spec.KnownPassword, File: compose.File, Line: 1, Column: 1, Service: w.Service}
}

func (m *Manager) knownChanged(ctx context.Context, app string) error {
	_, err := m.o.Store.Q.ServerAppKnownChangedSet(context.WithoutCancel(ctx), db.ServerAppKnownChangedSetParams{KnownChangedAt: m.o.Now().Unix(), ID: app})
	return err
}
