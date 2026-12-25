package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/secrets/stash"
)

// newPeople takes what the apps say of themselves, and who ends open connections of a person who may no longer have them.
func (a *App) newPeople(apps people.Apps, ended func(ctx context.Context)) people.Service {
	return people.New(people.Deps{
		Q: a.Store.Q, Store: a.Store, Secrets: stash.NewShown(a.Surfaces.Stash), Apps: apps, TTL: a.Auth.SessionTTL, Ended: ended, Now: time.Now,
	})
}
