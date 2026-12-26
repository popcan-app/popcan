package app

import (
	"cmp"
	"context"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/publish"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/settings"
)

const pagesHeaderBytes = 32 << 10

func (a *App) pagesOrigin(ctx context.Context) string {
	if set := a.Settings.Get(ctx, "server.pagesOrigin"); set != "" {
		return set
	}
	return a.pagesHere(ctx)
}

func (a *App) wireReach() {
	a.reach = reach.New(func(ctx context.Context, kind string) string {
		if app, ok := strings.CutPrefix(kind, reach.OneApp); ok {
			return a.appAddress(ctx, app)
		}
		if kind == reach.Pages {
			return a.Settings.Get(ctx, "server.pagesOrigin")
		}
		return a.origin(ctx)
	}, time.Now)
	a.here.file = cmp.Or(a.here.file, config.AddressFile)
	a.reach.Keep(a.Store.Q)
	a.reach.SetBefore(a.earlier.address)
	a.reach.SetPlace(a.place)
	reach.Register(a.API, a.reach)
	a.published = publish.New(publish.Deps{
		Q: a.Store.Q, Store: a.Store, Pages: publicpage.New(publicpage.Options{Q: a.Store.Q}),
		Origin: func(ctx context.Context) string { return strings.TrimSuffix(a.pagesOrigin(ctx), "/") }, Now: time.Now,
		Sends:    func(ctx context.Context) bool { return a.agentPolicy(ctx).Send == agentpolicy.Limit },
		Bookings: bookingPages{a}, Desk: pageDesk{a},
	})
	publish.Register(a.API, a.published)
	a.Settings.Restrict(a.apart)
}

// apart keeps git over SSH off the port for pages, and published pages under a host of their own, also apart from the one the owner is using right now,
// where the panel would no longer answer.
func (a *App) apart(ctx context.Context, key, value string) error {
	if key == "git.port" {
		at, _ := a.Config.PagesListen()
		if _, port, _ := net.SplitHostPort(at); port == value || a.portOfApps(ctx, value) {
			return settings.ErrInvalid
		}
		return nil
	}
	name := api.NameOf(value)
	if value == "" || name == "" {
		return nil
	}
	switch key {
	case "server.origin":
		if name == api.NameOf(a.pagesOrigin(ctx)) {
			return settings.ErrInvalid
		}
	case "server.pagesOrigin":
		if name == api.NameOf(a.origin(ctx)) || name == api.HostName(api.RequestFrom(ctx).Host) {
			return settings.ErrInvalid
		}
	}
	return nil
}

// proxies may name visitors: one on this host, and the one the owner set.
func (a *App) proxies() func(context.Context, netip.Addr) bool {
	host := hostProxy(os.ReadFile, os.Stat)
	return func(ctx context.Context, peer netip.Addr) bool {
		set, err := netip.ParseAddr(a.Settings.Get(ctx, "server.proxy"))
		return err == nil && set.Unmap() == peer || host(peer)
	}
}

// PagesHandler serves the port for published pages, which knows no session and none of the panel's routes.
func (a *App) PagesHandler() http.Handler {
	return a.tunnel.HTTPS(api.Forwarded(a.proxies(), a.pagesOrigin, a.reach.PagesHandler(a.published.Handler())))
}

// servePages leaves the panel up when its port is taken: the check names that.
func (a *App) servePages(ctx context.Context) {
	at, err := a.Config.PagesListen()
	if err != nil {
		a.Log.Warn("no port for published pages beside the panel's")
		return
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", at)
	if err != nil {
		a.Log.Warn("the port for published pages did not open", "addr", at, "error", err)
		return
	}
	a.Log.Info("published pages", "addr", ln.Addr().String())
	srv := &http.Server{Handler: a.PagesHandler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: pagesHeaderBytes}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	_ = srv.Serve(ln)
}
