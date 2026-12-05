package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/contacts/devicesync"
)

func (a *App) wireContactsSync(ctx context.Context) {
	e := devicesync.New(devicesync.Options{Contacts: a.Surfaces.Contacts, Fleet: a.Fleet, Log: a.Log})
	a.Surfaces.Contacts.SetSync(e)
	a.background(ctx, e.Run)
}
