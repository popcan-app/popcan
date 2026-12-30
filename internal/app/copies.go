package app

import (
	"context"
	"slices"
	"strings"
	"time"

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

const profilesAgain = 30 * time.Second

// watchProfiles looks at the phone's profiles when its network has other ones than before.
func (a *App) watchProfiles(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.otherProfiles:
		}
		for a.Workspaces.Refresh(ctx) != nil {
			select {
			case <-ctx.Done():
				return
			case <-a.otherProfiles:
			case <-time.After(profilesAgain):
			}
		}
	}
}

// lookedAtProfiles hears which profiles the phone has. One that was there before and was not removed through Popcan is
// forgotten too.
func (a *App) lookedAtProfiles(ctx context.Context, users []int) {
	if !slices.Contains(users, 0) {
		return
	}
	ctx = context.WithoutCancel(ctx)
	seen, err := a.Store.Q.PhoneProfiles(ctx)
	if err != nil {
		a.Log.Warn("the profiles of the phone could not be compared", "err", err)
		return
	}
	for _, u := range seen {
		if !slices.Contains(users, int(u)) {
			a.forgetProfile(ctx, int(u))
		}
	}
	for _, u := range users {
		if u > 0 && !slices.Contains(seen, int64(u)) {
			if err := a.Store.Q.PhoneProfileAdd(ctx, int64(u)); err != nil {
				a.Log.Warn("a profile of the phone could not be noted", "err", err)
			}
		}
	}
}

// forgetProfile drops what was chosen for the copies in a removed profile, whose number the phone may use again. What
// could not be dropped is tried again at the next look at the profiles.
func (a *App) forgetProfile(ctx context.Context, user int) {
	whole := true
	forget := func(what string, f func(context.Context, int) error) {
		if err := f(ctx, user); err != nil {
			whole = false
			a.Log.Warn("what was chosen for a removed profile is still kept", "what", what, "err", err)
		}
	}
	if a.perms != nil {
		forget("permissions", a.perms.Forget)
	}
	if a.Saved != nil {
		forget("saved files", a.Saved.ForgetProfile)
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
	if a.Surfaces.Stash != nil {
		forget("logins", a.Surfaces.Stash.ForgetProfile)
	}
	if a.Surfaces.SignIn != nil {
		forget("sign-ins", a.Surfaces.SignIn.ForgetProfile)
	}
	if whole {
		forget("profile", func(ctx context.Context, user int) error { return a.Store.Q.PhoneProfileDrop(ctx, int64(user)) })
	} else {
		forget("profile", func(ctx context.Context, user int) error { return a.Store.Q.PhoneProfileAdd(ctx, int64(user)) })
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
