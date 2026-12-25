package app

import (
	"context"
	"net/http"
	"sync"

	"github.com/popcan-app/popcan/internal/api"
)

// earlier is the panel's address from before the last change. It goes on working until the owner has opened the new one
// signed in, so that a wrong address locks nobody out.
type earlier struct {
	mu          sync.Mutex
	now, before string
}

func (e *earlier) address() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.before
}

func (e *earlier) load(now, before string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now, e.before = now, before
}

func (e *earlier) forget() { e.load("", "") }

// change answers what to keep once the address is another one. An address that was never opened takes nothing's place.
func (e *earlier) change(to string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	from := e.now
	e.now = to
	switch name := api.NameOf(to); {
	case name == "" || name == api.NameOf(e.before):
		e.before = ""
	case e.before == "" && name != api.NameOf(from):
		e.before = from
	}
	return e.before
}

func (a *App) wireEarlier(ctx context.Context) {
	before, _ := a.Store.Q.AddressBeforeGet(ctx)
	a.earlier.load(a.origin(ctx), before)
	a.Settings.Subscribe(func(key, value string) {
		if key == "server.origin" {
			a.keepEarlier(context.WithoutCancel(ctx), a.earlier.change(value))
		}
	})
}

func (a *App) keepEarlier(ctx context.Context, before string) {
	err := a.Store.Q.AddressBeforeDrop(ctx)
	if before != "" {
		err = a.Store.Q.AddressBeforePut(ctx, before)
	}
	if err != nil {
		a.Log.Warn("the earlier address of the panel was not stored", "err", err)
	}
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
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/session" && a.earlier.address() != "" {
			if now := a.origin(r.Context()); api.HostName(r.Host) == api.NameOf(now) && a.API.KnowsOwner(r) {
				a.earlier.load(now, "")
				a.keepEarlier(r.Context(), "")
			}
		}
		next.ServeHTTP(w, r)
	})
}
