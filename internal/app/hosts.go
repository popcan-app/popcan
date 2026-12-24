package app

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/numbers"
)

func (a *App) origin(ctx context.Context) string { return a.Settings.Get(ctx, "server.origin") }

func machinePath(path string) bool {
	return strings.HasPrefix(path, numbers.HookPath) || strings.HasPrefix(path, mail.HookPath)
}

// ownName takes any name until there is an owner: the setup link's token is all that opens anything then. A TLS
// connection comes from the listener of DDNS, which takes its own name alone.
func (a *App) ownName(r *http.Request, name string) bool {
	ctx := r.Context()
	if r.TLS != nil || name != "" && name == api.NameOf(a.origin(ctx)) {
		return true
	}
	if st := a.DDNS.Status(ctx); st.On && st.Host != "" && name == st.Host {
		return true
	}
	st, err := a.Auth.State(ctx)
	return err == nil && !st.HasOwner
}

// pagesName is never a name of the panel, so a proxy that sends it to the panel's port shows nobody the panel there.
func (a *App) pagesName(r *http.Request, name string) bool {
	ctx := r.Context()
	if name == "" || name != api.NameOf(a.pagesOrigin(ctx)) || name == api.NameOf(a.origin(ctx)) {
		return false
	}
	return a.DDNS.Status(ctx).Host != name
}

// setUpAt keeps the name the owner opened the setup link under as the public address, when there is none yet.
func (a *App) setUpAt(ctx context.Context, r api.Request) api.Request {
	u, err := url.Parse(r.Page)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || a.origin(ctx) != "" {
		return r
	}
	name := api.HostName(u.Host)
	if name != api.HostName(r.Host) || api.LocalName(name) {
		return r
	}
	if st := a.DDNS.Status(ctx); st.On && name == st.Host {
		return r
	}
	origin := u.Scheme + "://" + u.Host
	if err := a.Settings.Set(ctx, "server.origin", origin); err != nil {
		a.Log.Warn("the public address was not kept", "error", err)
		return r
	}
	r.Secure = r.Secure || api.HTTPSAt(origin, r.Host)
	return r
}
