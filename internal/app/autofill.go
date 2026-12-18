package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/autofill"
)

func (a *App) wireAutofill(ctx context.Context) {
	if a.Fleet == nil || a.Surfaces.Stash == nil {
		return
	}
	e := autofill.New(autofill.Options{Stash: a.Surfaces.Stash, Fleet: a.Fleet, Log: a.Log})
	a.background(ctx, e.Run)
}
