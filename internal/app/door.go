package app

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/config"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func (a *App) serverAppsOn(ctx context.Context) bool {
	return a.Settings.Get(ctx, serverapps.Setting) == "true"
}

// newDoor is the port for the pages of server apps (serverSide.door); serveServerSide opens it while the part is on.
func (a *App) newDoor(dialer appdoor.Dialer) *appdoor.Door {
	here, panelHere, home := &pagesHere{}, &pagesHere{}, &appsHome{a: a}
	panel := func(ctx context.Context) string {
		if set := a.origin(ctx); set != "" {
			return set
		}
		return a.addressHere(ctx, panelHere, "localhost", func() (string, error) { return a.Config.Listen, nil })
	}
	known := &appdoor.Stored{
		Q: a.Store.Q, Now: time.Now,
		Zone: func(ctx context.Context) string {
			if set := a.Settings.Get(ctx, "server.appsOrigin"); set != "" {
				return set
			}
			return a.addressHere(ctx, here, appsHereName, a.Config.AppsListen)
		},
		Taken: func(ctx context.Context, host string) bool {
			return host == api.NameOf(a.origin(ctx)) || host == api.NameOf(a.earlier.address()) || host == api.NameOf(a.pagesOrigin(ctx)) || a.tunnel.NameTaken(ctx, host)
		},
		Leads: a.tunnel.NameLeads,
		Home:  home.now,
		Frames: func(ctx context.Context, app string) bool {
			return a.serverSide.manager != nil && a.serverSide.manager.Frames(ctx, app)
		},
	}
	a.serverSide.names = known
	return appdoor.New(appdoor.Options{
		Q: a.Store.Q, Names: known, Ports: known, Apps: known, Rights: known, Keys: a.serverSide.keys, Dialer: dialer, Panel: panel, PanelPort: home.panelPort, On: a.serverAppsOn, Now: time.Now, Log: a.Log,
		SignIns: appEntries{a}, OneSignIn: a.serverSide.oneSignIn, Places: appSignIn{a}, Seen: a.appSeen,
	})
}

// appSeen keeps where the owner opened an app.
func (a *App) appSeen(ctx context.Context, app, address string) {
	if a.serverSide.manager == nil {
		return
	}
	if err := a.serverSide.manager.Seen(ctx, app, address); err != nil {
		a.Log.Warn("where a server app was opened was not kept", "app", app, "err", err)
	}
}

// appEntries signs people in to apps once there is a manager.
type appEntries struct{ a *App }

func (e appEntries) Enter(ctx context.Context, app string, v serverapps.Visit) (serverapps.Entry, error) {
	if e.a.serverSide.manager == nil {
		return serverapps.Entry{}, serverapps.ErrNoSignIn
	}
	return e.a.serverSide.manager.Enter(ctx, app, v)
}

// appSources is where the pages of server apps open for this request, as a source of a page's policy. A policy has no form
// for an IPv6 address.
func (a *App) appSources(r *http.Request) string {
	ctx := r.Context()
	if a.serverSide.names == nil || !a.serverAppsOn(ctx) {
		return ""
	}
	if zone, err := url.Parse(a.serverSide.names.Zone(ctx)); err == nil && zone.Host != "" {
		return zone.Scheme + "://*." + zone.Host
	}
	if host := api.HostName(r.Host); a.serverSide.names.Home(ctx).On && appdoor.HomeName(host) && !strings.Contains(host, ":") {
		return "http://" + host + ":*"
	}
	return ""
}

// appOpens is where the page of an app opens once a plan with this page runs.
func (a *App) appOpens(ctx context.Context, app string, web spec.Web) string {
	if a.serverSide.names == nil || !a.serverAppsOn(ctx) {
		return ""
	}
	return a.serverSide.names.Opens(ctx, app, web)
}

// appsSecure says whether an app that is installed now opens over https or at localhost.
func (a *App) appsSecure(ctx context.Context) bool {
	if a.serverSide.names == nil {
		return false
	}
	zone := a.serverSide.names.Zone(ctx)
	return strings.HasPrefix(zone, "https://") || strings.HasSuffix(api.NameOf(zone), ".localhost")
}

func (a *App) theDoor() *appdoor.Door {
	d, _ := a.serverSide.door.(*appdoor.Door)
	return d
}

// doorName says whether a host name leads to a server app, and so never to the panel.
func (a *App) doorName(ctx context.Context, name string) bool {
	d := a.theDoor()
	return d != nil && name != "" && a.serverAppsOn(ctx) && d.Named(ctx, name)
}

// AppsHandler serves the port for server apps, which knows none of the panel's routes and not its session.
func (a *App) AppsHandler() http.Handler {
	return a.tunnel.HTTPS(api.Forwarded(a.proxies(), func(context.Context) string { return "" }, a.reach.Door(reach.Apps, a.theDoor())))
}

func (a *App) openAppsPort(ctx context.Context) {
	at, err := a.Config.AppsListen()
	if err != nil {
		a.Log.Warn("no port for server apps beside the panel's")
		return
	}
	ln, ok := a.listenUntil(ctx, at, func(err error) { a.Log.Warn("the port for server apps did not open", "addr", at, "error", err) })
	if !ok {
		return
	}
	a.Log.Info("server apps", "addr", ln.Addr().String())
	if err := appdoor.Serve(ctx, ln, a.AppsHandler()); err != nil {
		a.Log.Warn("the port for server apps ended", "error", err)
	}
}

// listenUntil tries until the port is free, and tells what went wrong the first time.
func (a *App) listenUntil(ctx context.Context, at string, tell func(error)) (net.Listener, bool) {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", at)
	if err != nil {
		tell(err)
	}
	for err != nil {
		if !a.serverSide.again(ctx) {
			return nil, false
		}
		ln, err = (&net.ListenConfig{}).Listen(ctx, "tcp", at)
	}
	return ln, true
}

// openPortsOfApps listens where each app has a port of its own. Whether anything opens there is asked with each request.
func (a *App) openPortsOfApps(ctx context.Context) {
	host, port, err := net.SplitHostPort(a.Config.Listen)
	if err != nil || port == "0" {
		return
	}
	var all sync.WaitGroup
	defer all.Wait()
	var told sync.Once
	for n := config.FirstAppPort; n <= config.LastAppPort; n++ {
		all.Go(func() {
			at := net.JoinHostPort(host, strconv.Itoa(n))
			ln, ok := a.listenUntil(ctx, at, func(err error) {
				told.Do(func() { a.Log.Warn("a port of a server app did not open", "addr", at, "error", err) })
			})
			if ok {
				_ = appdoor.ServePort(ctx, ln, a.reach.Door(reach.Apps, a.theDoor().AtPort(n)))
			}
		})
	}
}

// portOfApps says whether a port is one that server apps use now.
func (a *App) portOfApps(ctx context.Context, port string) bool {
	at, err := a.Config.AppsListen()
	n, _ := strconv.Atoi(port)
	return a.serverAppsOn(ctx) && (err == nil && strings.HasSuffix(at, ":"+port) || n >= config.FirstAppPort && n <= config.LastAppPort)
}
