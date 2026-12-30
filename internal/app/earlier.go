package app

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"

	"github.com/popcan-app/popcan/internal/api"
)

// movedFile is the address a backup of another server came in at, until the start that restores it. It is empty for an
// address that only this machine has.
const movedFile = "restore.address"

// earlier is the panel's address from before the last change. It goes on working until the owner has opened the new one
// signed in, so that a wrong address locks nobody out.
type earlier struct {
	mu          sync.Mutex
	now, before string
	// waits is true until the owner has opened now, also when no address works before it.
	waits bool
}

func (e *earlier) address() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.before
}

func (e *earlier) waiting() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.waits
}

func (e *earlier) load(now, before string, waits bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now, e.before, e.waits = now, before, waits
}

func (e *earlier) forget() { e.load("", "", false) }

// change answers what to keep once the address is another one. An address that was never opened takes nothing's place.
func (e *earlier) change(to string) (before string, waits bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	from := e.now
	e.now = to
	switch name := api.NameOf(to); {
	case name == "" || name == api.NameOf(e.before):
		e.before, e.waits = "", false
	case !e.waits && name != api.NameOf(from):
		e.before, e.waits = from, true
	}
	return e.before, e.waits
}

func (a *App) wireEarlier(ctx context.Context) {
	a.arrivedAt(ctx)
	before, err := a.Store.Q.AddressBeforeGet(ctx)
	a.earlier.load(a.origin(ctx), before, err == nil)
	a.Settings.Subscribe(func(key, value string) {
		if key == "server.origin" {
			before, waits := a.earlier.change(value)
			a.keepEarlier(context.WithoutCancel(ctx), before, waits)
		}
	})
}

// keepEarlier stores a row while the address waits to be opened, an empty one when none works before it.
func (a *App) keepEarlier(ctx context.Context, before string, waits bool) {
	err := a.Store.Q.AddressBeforeDrop(ctx)
	if waits {
		err = a.Store.Q.AddressBeforePut(ctx, before)
	}
	if err != nil {
		a.Log.Warn("the earlier address of the panel was not stored", "err", err)
	}
}

func (a *App) opened(ctx context.Context, now string) {
	a.earlier.load(now, "", false)
	a.keepEarlier(ctx, "", false)
}

// byAddress reads the scheme of a request by the address it came to.
func (a *App) byAddress(next http.Handler) http.Handler {
	proxies := a.proxies()
	now := api.Forwarded(proxies, a.origin, a.endEarlier(next))
	before := api.Forwarded(proxies, func(context.Context) string { return a.earlier.address() }, next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if was := a.earlier.address(); was != "" && api.HostName(r.Host) == api.NameOf(was) {
			before.ServeHTTP(w, r)
			return
		}
		now.ServeHTTP(w, r)
	})
}

// endEarlier ends the earlier address once the owner's browser is signed in at the new one.
func (a *App) endEarlier(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/session" && a.earlier.waiting() {
			if now := a.origin(r.Context()); api.HostName(r.Host) == api.NameOf(now) && a.API.KnowsOwner(r) {
				a.opened(r.Context(), now)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// movedTo keeps the address a backup of another server was brought in at. The restored server knows only its old one,
// which still leads to the old server.
func (a *App) movedTo(page string) {
	at := ""
	if u, err := url.Parse(page); err == nil && u.Host != "" && !api.LocalName(api.HostName(u.Host)) {
		at = u.Scheme + "://" + u.Host
	}
	if err := os.WriteFile(filepath.Join(a.Config.DataDir, movedFile), []byte(at), 0o600); err != nil {
		a.Log.Warn("the address of this server was not kept", "err", err)
	}
}

// arrivedAt lets the address a backup came in at work until the owner has opened the one of the backup.
func (a *App) arrivedAt(ctx context.Context) {
	file := filepath.Join(a.Config.DataDir, movedFile)
	b, err := os.ReadFile(file)
	if err != nil {
		return
	}
	st, err := a.Auth.State(ctx)
	if err != nil {
		return
	}
	a.moved = a.restored && st.HasOwner
	at := string(b)
	if at == "" {
		_ = os.Remove(file)
		return
	}
	if st.HasOwner && a.origin(ctx) != "" && api.NameOf(at) != api.NameOf(a.origin(ctx)) {
		a.keepEarlier(ctx, at, true)
	} else if st.HasOwner && a.origin(ctx) == "" {
		if err := a.Settings.Set(ctx, "server.origin", at); err != nil {
			a.Log.Warn("the public address was not kept", "err", err)
			return
		}
	}
	_ = os.Remove(file)
}
