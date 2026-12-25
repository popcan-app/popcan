package app

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
)

const servicesTick = 10 * time.Minute

func (a *App) syncServices(ctx context.Context) {
	if err := a.Agents.Services.Sync(ctx); err != nil && ctx.Err() == nil {
		a.Log.Warn("services made from code are not all up to date", "err", err)
	}
}

// keepServices waits until the skills are read, then looks for daily checks that are due.
func (a *App) keepServices(ctx context.Context) {
	if a.skillsRead != nil {
		select {
		case <-ctx.Done():
			return
		case <-a.skillsRead:
		}
	}
	a.syncServices(ctx)
	t := time.NewTicker(servicesTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if a.Upkeep != nil && a.Upkeep.Holding() {
				continue
			}
			if err := a.Agents.Services.CheckDue(ctx); err != nil && ctx.Err() == nil {
				a.Log.Warn("the daily check of services failed", "err", err)
			}
		}
	}
}

func (a *App) skillKey(ctx context.Context, slug string, sl declare.DeclaredSlot, profile int) (skills.OpenedKey, error) {
	made, err := a.Surfaces.Stash.EnsureSlot(ctx, sl, profile, slug)
	if err != nil {
		return skills.OpenedKey{}, scriptErr("Stash did not answer for the slot " + sl.Key)
	}
	v, err := a.Surfaces.SignIn.Key(ctx, signin.Slot{Key: made.Key, Profile: made.Profile}, sl.Fields[0])
	switch {
	case errors.Is(err, signin.ErrNoKey):
		return skills.OpenedKey{}, skills.ErrNoKeyValue
	case err != nil:
		return skills.OpenedKey{}, scriptErr("Stash did not answer for the slot " + sl.Key)
	}
	return skills.OpenedKey{Value: v, Hide: a.Surfaces.Secrets.Text}, nil
}
