package app

import (
	"context"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

// tellsCopies says whether the phone tells whose copy of an app posted a notification. While it does not answer, what it
// said last counts.
func (a *App) tellsCopies(ctx context.Context) bool {
	if a.Fleet == nil {
		return false
	}
	if d, err := a.Fleet.Get(ctx); err == nil && d.Connected {
		a.copiesTold.Store(slices.Contains(d.Features, deviceapi.FeatureNotificationUsers))
	}
	return a.copiesTold.Load()
}

// ownCopy is the app a run in a profile means when it names one without a profile: the copy it works in.
func (a *App) ownCopy(ctx context.Context, app string, profile int) string {
	if app == "" || profile <= 0 || strings.Contains(app, "@") || !a.tellsCopies(ctx) {
		return app
	}
	return deviceapi.FormatAppTarget(app, profile)
}

// forgetProfile drops what was chosen for the copies in a removed profile, whose number the phone may use again.
func (a *App) forgetProfile(ctx context.Context, user int) {
	if a.perms != nil {
		if err := a.perms.Forget(ctx, user); err != nil {
			a.Log.Warn("the choices for a removed profile are still kept", "err", err)
		}
	}
	if a.Surfaces.Inbox != nil {
		if err := a.Surfaces.Inbox.UnmuteCopies(ctx, user); err != nil {
			a.Log.Warn("the muted apps of a removed profile are still kept", "err", err)
		}
	}
}

func (a *App) copies(ctx context.Context) []string {
	faces, err := a.Store.Q.AppFaceList(ctx)
	if err != nil {
		a.Log.Warn("the copies of apps could not be read", "err", err)
		return nil
	}
	var out []string
	for _, f := range faces {
		if f.User > 0 {
			out = append(out, f.App)
		}
	}
	return out
}
