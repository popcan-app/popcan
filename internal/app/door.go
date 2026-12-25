package app

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/serverapps"
)

func (a *App) serverAppsOn(ctx context.Context) bool {
	return a.Settings.Get(ctx, serverapps.Setting) == "true"
}

// newDoor is the port for the pages of server apps (serverSide.door); serveApps opens it while the part is on.
func (a *App) newDoor(dialer appdoor.Dialer) *appdoor.Door {
	here, panelHere := &pagesHere{file: a.here.file}, &pagesHere{file: a.here.file}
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
			return host == api.NameOf(a.origin(ctx)) || host == api.NameOf(a.earlier.address()) || host == api.NameOf(a.pagesOrigin(ctx))
		},
	}
	return appdoor.New(appdoor.Options{
		Q: a.Store.Q, Names: known, Apps: known, Rights: known, Dialer: dialer, Panel: panel, On: a.serverAppsOn, Now: time.Now, Log: a.Log,
	})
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
	return api.Forwarded(a.proxies(), func(context.Context) string { return "" }, a.theDoor())
}

// serveApps keeps the port open while server apps are on.
func (a *App) serveApps(ctx context.Context) {
	if a.theDoor() == nil {
		return
	}
	turned := make(chan struct{}, 1)
	a.Settings.Subscribe(func(key, _ string) {
		if key == serverapps.Setting {
			select {
			case turned <- struct{}{}:
			default:
			}
		}
	})
	var stop context.CancelFunc
	var ended chan struct{}
	for {
		switch on := a.serverAppsOn(ctx); {
		case on && stop == nil:
			var open context.Context
			open, stop = context.WithCancel(ctx) //nolint:gosec // called below, when the part is turned off or the server ends
			ended = make(chan struct{})
			go func() {
				defer close(ended)
				a.openAppsPort(open)
			}()
		case !on && stop != nil:
			stop()
			<-ended
			stop = nil
		}
		select {
		case <-ctx.Done():
			if stop != nil {
				stop()
				<-ended
			}
			return
		case <-turned:
		}
	}
}

func (a *App) openAppsPort(ctx context.Context) {
	at, err := a.Config.AppsListen()
	if err != nil {
		a.Log.Warn("no port for server apps beside the panel's")
		return
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", at)
	if err != nil {
		a.Log.Warn("the port for server apps did not open", "addr", at, "error", err)
		return
	}
	a.Log.Info("server apps", "addr", ln.Addr().String())
	if err := appdoor.Serve(ctx, ln, a.AppsHandler()); err != nil {
		a.Log.Warn("the port for server apps ended", "error", err)
	}
}

// portOfApps says whether a port is the one server apps use now.
func (a *App) portOfApps(ctx context.Context, port string) bool {
	at, err := a.Config.AppsListen()
	return err == nil && a.serverAppsOn(ctx) && strings.HasSuffix(at, ":"+port)
}
