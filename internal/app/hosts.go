package app

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/numbers"
)

func (a *App) origin(ctx context.Context) string { return a.Settings.Get(ctx, "server.origin") }

func machinePath(path string) bool {
	return strings.HasPrefix(path, numbers.HookPath) || path == wire.LinkPath || path == wire.RemovedPath || path == wire.NewerPath
}

// ownName takes any name until there is an owner: the setup link's token is all that opens anything then.
func (a *App) ownName(r *http.Request, name string) bool {
	ctx := r.Context()
	if name != "" && (name == api.NameOf(a.origin(ctx)) || name == api.NameOf(a.earlier.address())) {
		return true
	}
	st, err := a.Auth.State(ctx)
	return err == nil && !st.HasOwner
}

// pagesName is never a name of the panel, nor is one of an app, so a proxy that sends one to the panel's port shows nobody the panel there.
func (a *App) pagesName(r *http.Request, name string) bool {
	ctx := r.Context()
	return a.doorName(ctx, name) || name != "" && (name == pagesHereName || name == api.NameOf(a.Settings.Get(ctx, "server.pagesOrigin"))) && name != api.NameOf(a.origin(ctx))
}

// setUpAt keeps the name the owner opened the setup link under as the public address, when there is none yet. A backup of
// another server that still waits would take the place of the new owner.
func (a *App) setUpAt(ctx context.Context, r api.Request) api.Request {
	if a.stopArrival != nil {
		if err := a.stopArrival(context.WithoutCancel(ctx)); err != nil {
			a.Log.Error("a backup of another server was not removed", "err", err)
		}
	}
	_ = os.Remove(filepath.Join(a.Config.DataDir, movedFile))
	a.beginID(context.WithoutCancel(ctx))
	u, err := url.Parse(r.Page)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || a.origin(ctx) != "" {
		return r
	}
	name := api.HostName(u.Host)
	if name != api.HostName(r.Host) || api.LocalName(name) {
		return r
	}
	origin := u.Scheme + "://" + u.Host
	if err := a.Settings.Set(ctx, "server.origin", origin); err != nil {
		a.Log.Warn("the public address was not kept", "error", err)
		return r
	}
	a.opened(ctx, origin)
	r.Secure = r.Secure || api.HTTPSAt(origin, r.Host)
	return r
}
