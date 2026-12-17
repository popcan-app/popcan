package app

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/googleaccounts"
)

const (
	ownersAccounts = "Google services of the phone are the owner's alone"
	ownerSigningIn = "the owner is signing in to Google on the phone; try again in a few minutes"
	ownerAdds      = "only the owner adds a Google account: in the panel, Apps, The phone, Google and Popcan Store; press back to leave this screen"
	ownersStore    = "Popcan Store is the owner's own app; find, install and update apps with store_search, store_details, store_install and store_updates"

	loginWindow = deviceapi.PackageGoogleServices + "/org.microg.gms.auth.login."
	storeWindow = deviceapi.PackageStore + "/"
	storeLogin  = deviceapi.PackageStore + "/app.popcan.store.auth."

	googleSigner = "f0fd6c5b410f25cb25c3b53346c8972fae30f8ee7411df910480ad6b2d60db83"
	popcanSigner = "4871ef537b081d9d6eae6aec353d7eac91df3a75c8485b3a3b6ffa49ce06c334"
)

// signInOperations reach the focused window of any display or put an app on one, so they wait for the owner's sign-in.
var signInOperations = []string{"devices-ui-tree", "devices-ui-find", "devices-ui-act", "devices-input-text", "devices-apps-launch", "devices-notifications-open", "devices-notifications-action"}

// inputOperations type or touch; true means whatever display has the focus.
var inputOperations = map[string]bool{"devices-input-tap": false, "devices-input-swipe": false, "devices-input-key": false, "devices-input-text": true, "devices-ui-act": true}

func (a *App) wireServices(ctx context.Context, m *fleet.Manager, now func() time.Time) error {
	a.Agreements = agreements.New(agreements.Options{Store: a.Store, Now: now})
	if err := a.Agreements.KeepSaved(ctx, filepath.Join(a.Config.DataDir, backup.KeptAnswers)); err != nil {
		return err
	}
	a.Services = agreements.NewKeeper(a.Agreements, agreements.KeeperOptions{Phone: m, Now: now, Log: a.Log, Changed: func() {
		if a.Play != nil {
			a.Play.Reset()
		}
		if a.Workspaces != nil {
			a.Workspaces.Changed()
		}
	}})
	agreements.Register(a.API, a.Services)
	a.GoogleAccounts = googleaccounts.New(googleaccounts.Options{Phone: m, Now: now, Log: a.Log, Allowed: func(ctx context.Context) error {
		return a.Services.Running(ctx, agreements.MicroG)
	}, Store: func(ctx context.Context) error { return a.Services.Running(ctx, agreements.Store) }, Chosen: a.storeChanged})
	googleaccounts.Register(a.API, a.GoogleAccounts)
	a.closers = append(a.closers, a.GoogleAccounts.Close)
	guard := bundledGuard{a.Services, a.GoogleAccounts, m}
	a.API.Protect(guard.operation)
	return nil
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
	phone    *fleet.Manager
}

// login refuses to touch Popcan Store and microG's own sign-in wherever they are shown: the owner, an app or Android's
// settings can open them on any display.
func (g bundledGuard) login(ctx context.Context, display int, all bool) error {
	if g.phone == nil {
		return nil
	}
	var tasks []deviceapi.Task
	// A phone that does not answer here does not take the touch either.
	_ = g.phone.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		tasks, err = c.Tasks(ctx, nil)
		return err
	})
	seen := map[int]bool{}
	for _, t := range tasks {
		if seen[t.Display] {
			continue
		}
		seen[t.Display] = true
		if (all || t.Display == display) && strings.HasPrefix(t.Top, loginWindow) {
			return fmt.Errorf("%w: %s", agenttools.ErrDenied, ownerAdds)
		}
		if t.Display == display && strings.HasPrefix(t.Top, storeWindow) || all && strings.HasPrefix(t.Top, storeLogin) {
			return fmt.Errorf("%w: %s", agenttools.ErrDenied, ownersStore)
		}
	}
	return nil
}

// touch is asked before every input of an open stream.
func (g bundledGuard) touch(ctx context.Context, display int, text bool) error {
	if p, ok := api.PrincipalFrom(ctx); ok && p.Kind == "owner" {
		return nil
	}
	if err := g.display(display, text); err != nil {
		return err
	}
	return g.login(ctx, display, text)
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
	case id == agreements.Store:
		return ownersStore
	}
	return ownersAccounts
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
	return g.signingIn() && (p.Display == nil || g.accounts.Private(*p.Display) || p.Package == deviceapi.PackageGoogleServices || p.Package == deviceapi.PackageStore)
}

func (g bundledGuard) operation(ctx context.Context, operation string, param func(string) string) (int, string) {
	if d, err := strconv.Atoi(param("display")); err == nil && g.accounts.Private(d) {
		return http.StatusConflict, ownerSigningIn
	}
	if slices.Contains(signInOperations, operation) && g.accounts.Open() {
		return http.StatusConflict, ownerSigningIn
	}
	if all, ok := inputOperations[operation]; ok {
		d, _ := strconv.Atoi(param("display"))
		if err := g.login(ctx, d, all); err != nil {
			return http.StatusForbidden, strings.TrimPrefix(err.Error(), agenttools.ErrDenied.Error()+": ")
		}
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
