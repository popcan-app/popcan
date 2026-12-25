package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/passkeys"
)

func (a *App) wirePasskeys(ctx context.Context) {
	if a.Fleet == nil || a.Surfaces.Stash == nil || a.Surfaces.Asks == nil {
		return
	}
	e := passkeys.New(passkeys.Options{
		Stash: a.Surfaces.Stash, Fleet: a.Fleet, Asks: a.Surfaces.Asks, Profile: a.profileName, Log: a.Log,
	})
	a.Surfaces.Stash.OnPasskeyChange(e.Kick)
	a.background(ctx, e.Run)
}
