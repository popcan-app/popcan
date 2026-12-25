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
	forget := func(what string, f func(context.Context, int) error) {
		if err := f(ctx, user); err != nil {
			a.Log.Warn("what was chosen for a removed profile is still kept", "what", what, "err", err)
		}
	}
	if a.perms != nil {
		forget("permissions", a.perms.Forget)
	}
	if a.Surfaces.Inbox != nil {
		forget("mutes", a.Surfaces.Inbox.UnmuteCopies)
	}
	if a.Slots != nil {
		a.Slots.Keep(func(_ string, in int) bool { return in != user })
	}
	if a.Apps != nil {
		forget("agent rules", a.Apps.Forget)
	}
	if a.Network != nil {
		forget("network rules", a.Network.ForgetProfile)
	}
	if a.Agents.Tasks != nil {
		forget("tasks", a.Agents.Tasks.ForgetProfile)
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
