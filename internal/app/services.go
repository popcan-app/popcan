package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/googleaccounts"
)

const (
	ownersAccounts = "Google services of the phone are the owner's alone"
	ownerSigningIn = "the owner is signing in to Google on the phone; try again in a few minutes"
	storeOff       = "Popcan Store is off: the owner has not agreed to it"

	googleSigner = "f0fd6c5b410f25cb25c3b53346c8972fae30f8ee7411df910480ad6b2d60db83"
	popcanSigner = "4871ef537b081d9d6eae6aec353d7eac91df3a75c8485b3a3b6ffa49ce06c334"
)

// signInOperations reach the focused window of any display or put an app on one, so they wait for the owner's sign-in.
var signInOperations = []string{"devices-ui-tree", "devices-ui-find", "devices-ui-act", "devices-input-text", "devices-apps-launch", "devices-notifications-open", "devices-notifications-action"}

func (a *App) wireServices(ctx context.Context, m *fleet.Manager, now func() time.Time) {
	a.Agreements = agreements.New(agreements.Options{Store: a.Store, Now: now})
	a.Services = agreements.NewKeeper(a.Agreements, agreements.KeeperOptions{Phone: m, Now: now, Log: a.Log, Changed: func() {
		if a.Workspaces != nil {
			a.Workspaces.Changed()
		}
	}})
	agreements.Register(a.API, a.Services)
	a.GoogleAccounts = googleaccounts.New(googleaccounts.Options{Phone: m, Now: now, Log: a.Log, Allowed: func(ctx context.Context) error {
		return a.Services.Running(ctx, agreements.MicroG)
	}})
	googleaccounts.Register(a.API, a.GoogleAccounts)
	a.closers = append(a.closers, a.GoogleAccounts.Close)
	guard := bundledGuard{a.Services, a.GoogleAccounts}
	a.API.Protect(guard.operation)
}

func (a *App) startServices(ctx context.Context) {
	a.background(ctx, func(ctx context.Context) { a.Services.Run(ctx, agreements.DefaultEvery) })
	a.background(ctx, func(ctx context.Context) { a.GoogleAccounts.Run(ctx, googleaccounts.DefaultEvery) })
}

// bundledGuard keeps everyone but the owner's own session away from microG, from a service without the owner's word and from
// the display the owner signs in on.
type bundledGuard struct {
	keeper   *agreements.Keeper
	accounts *googleaccounts.Service
}

func (g bundledGuard) refusal(ctx context.Context, target string) string {
	if g.keeper == nil {
		return ""
	}
	pkg, _, ok := deviceapi.ParseAppTarget(target)
	if !ok {
		return ""
	}
	id, ok := g.keeper.Owns(pkg)
	switch {
	case !ok:
		return ""
	case id == agreements.MicroG:
		return ownersAccounts
	case g.keeper.Allowed(ctx, id) != nil:
		return storeOff
	}
	return ""
}

func (g bundledGuard) app(ctx context.Context, target string) error {
	if why := g.refusal(ctx, target); why != "" {
		return fmt.Errorf("%w: %s", agenttools.ErrDenied, why)
	}
	return nil
}

func (g bundledGuard) display(display int, keyboard bool) error {
	if g.accounts != nil && (g.accounts.Private(display) || keyboard && g.accounts.Open()) {
		return fmt.Errorf("%w: %s", agenttools.ErrUnavailable, ownerSigningIn)
	}
	return nil
}

func (g bundledGuard) signingIn() bool { return g.accounts != nil && g.accounts.Open() }

// page says whether a page may be the owner's sign-in. One without a display counts as such while a sign-in is open.
func (g bundledGuard) page(p agenttools.WebPage) bool {
	return g.signingIn() && (p.Display == nil || g.accounts.Private(*p.Display) || p.Package == deviceapi.PackageGoogleServices)
}

func (g bundledGuard) operation(ctx context.Context, operation string, param func(string) string) (int, string) {
	if d, err := strconv.Atoi(param("display")); err == nil && g.accounts.Private(d) {
		return http.StatusConflict, ownerSigningIn
	}
	if slices.Contains(signInOperations, operation) && g.accounts.Open() {
		return http.StatusConflict, ownerSigningIn
	}
	if pkg := param("package"); pkg != "" {
		return http.StatusForbidden, g.refusal(ctx, pkg)
	}
	return 0, ""
}

func spoofs(pkg string) bool {
	return pkg == deviceapi.PackageGoogleServices || pkg == deviceapi.PackagePlayStandIn
}

// realSigners names who signed a microG that an older image shows with Google's certificate, so a skill bound to it stays
// bound when the image changes.
func realSigners(pkg string, reported []string, overridden bool) []string {
	if !spoofs(pkg) || !overridden || !slices.Contains(reported, googleSigner) {
		return reported
	}
	var out []string
	for _, s := range reported {
		if s == googleSigner {
			s = popcanSigner
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
