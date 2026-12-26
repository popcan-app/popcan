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
		Recent: func(ctx context.Context) time.Duration {
			return time.Duration(a.Settings.Int(ctx, "stash.revealMinutes")) * time.Minute
		},
	})
}

// membersComeIn says whether the sign-in page has to offer the way of the people the owner invited.
func (a *App) membersComeIn(ctx context.Context) bool {
	if !a.serverAppsOn(ctx) {
		return false
	}
	keys, err := a.Store.Q.PersonPasskeysAll(ctx)
	return err == nil && len(keys) > 0
}
