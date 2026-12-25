package app

import (
	"context"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/apps"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/catalogue/play"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
)

// storeReady says why Popcan Store may not or cannot be asked now. The owner's word comes first.
func (a *App) storeReady(ctx context.Context) catalogue.Reason {
	if a.Agreements.Allowed(ctx, agreements.Store) != nil {
		return catalogue.ReasonOff
	}
	if !a.Fleet.Running() {
		return catalogue.ReasonPhoneOff
	}
	st, err := a.Services.State(ctx, agreements.Store)
	switch {
	case err != nil, st == agreements.StateFailed:
		return catalogue.ReasonBroken
	case st == agreements.StateOn:
		return ""
	case st == agreements.StateOldImage:
		return catalogue.ReasonUnsupported
	case st == agreements.StateWaiting:
		return catalogue.ReasonPhoneOff
	}
	return catalogue.ReasonLoading
}

// storeChanged is for when the store speaks to Google in another way: what it offered before may not hold.
func (a *App) storeChanged() {
	if a.Play != nil {
		a.Play.Reset()
	}
	if a.PlayUpdates != nil {
		a.PlayUpdates.Wake()
	}
	if a.Workspaces != nil {
		a.Workspaces.Changed()
	}
}

func (a *App) wirePlay(ctx context.Context, m *fleet.Manager) error {
	a.Play = play.New(play.Options{Phone: m, Ready: a.storeReady, Now: time.Now, Log: a.Log, Poll: a.storePoll})
	var err error
	a.PlayUpdates, err = play.NewUpdates(ctx, play.UpdateOptions{
		Source: a.Play, Queries: a.Store.Q, Now: time.Now, Log: a.Log, Quiet: a.Upkeep.Open,
		Installed: func(ctx context.Context) ([]deviceapi.Package, error) {
			var out []deviceapi.Package
			err := m.Do(ctx, func(c *deviceapi.Client) error {
				var err error
				out, err = c.AllPackages(ctx, true)
				return err
			})
			return out, err
		},
		Changed: func() {
			if a.Workspaces != nil {
				a.Workspaces.Changed()
			}
		},
	})
	return err
}

func (a *App) storeCheck(ctx context.Context) (apps.StoreCheck, bool) {
	c, err := a.PlayUpdates.Checked(ctx)
	if err != nil || c.Apps == 0 || a.Agreements.Allowed(ctx, agreements.Store) != nil {
		return apps.StoreCheck{}, false
	}
	return apps.StoreCheck{At: c.At, Reason: c.Reason, Apps: c.Apps}, true
}

// allUpdates are those of the repositories and of Google Play. An app has one origin, so it is in one of them.
type allUpdates struct {
	repos *appupdates.Service
	play  *play.Updates
}

func (u allUpdates) Updates() []appupdates.Update {
	out := u.play.Updates()
	for _, x := range u.repos.Updates() {
		if !slices.ContainsFunc(out, func(y appupdates.Update) bool { return y.Package == x.Package }) {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b appupdates.Update) int { return strings.Compare(a.Package, b.Package) })
	return out
}

func (u allUpdates) Find(pkg string) (appupdates.Update, bool) {
	if x, ok := u.play.Find(pkg); ok {
		return x, true
	}
	return u.repos.Find(pkg)
}

func (u allUpdates) Open(ctx context.Context, pkg string) (appupdates.Update, io.ReadCloser, error) {
	return u.repos.Open(ctx, pkg)
}

func (u allUpdates) Done(pkg string) {
	u.play.Done(pkg)
	u.repos.Done(pkg)
}
