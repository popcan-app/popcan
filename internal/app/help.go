package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/help"
	"github.com/popcan-app/popcan/internal/shell"
)

// wireHelp lets the owner send a sighted helper a one-time link to the phone's screen. The display of a Google sign-in
// stays the owner's alone.
func (a *App) wireHelp(ctx context.Context, screen *devicesapi.Handler) {
	d := help.Deps{Screen: screen, Q: a.Store.Q}
	if a.Audit != nil {
		d.Audit = a.Audit
	}
	if a.GoogleAccounts != nil {
		d.Private = a.GoogleAccounts.Private
	}
	h := help.New(d)
	if err := h.Load(ctx); err != nil {
		a.Log.Warn("help links unavailable", "error", err)
	}
	help.Register(a.API, h)
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) {
		if p, ok := api.PrincipalFrom(ctx); ok && p.Kind == "owner" {
			s.Helper = h.Helping()
		}
	}))
}
