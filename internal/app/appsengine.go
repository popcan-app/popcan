package app

import (
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sync"

	"github.com/popcan-app/popcan/internal/calls"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/run/podman"
	"github.com/popcan-app/popcan/internal/textcap"
)

// appsEngine is the engine for server apps on this machine. Until the part is on for the first time there is none.
type appsEngine struct {
	a      *App
	events chan podman.Event
	mu     sync.Mutex
	rt     *podman.Runtime
}

func (e *appsEngine) runtime() *podman.Runtime {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.rt
}

func (e *appsEngine) Apps(_ context.Context, machine string) (run.Runtime, error) {
	if rt := e.runtime(); rt != nil && machine == "" {
		return rt, nil
	}
	return nil, serverapps.ErrUnavailable
}

func (e *appsEngine) room(ctx context.Context, machine string) serverapps.ServerAppRoom {
	rt := e.runtime()
	if rt == nil || machine != "" {
		return serverapps.ServerAppRoom{}
	}
	memory, disk := rt.Room(ctx)
	return serverapps.ServerAppRoom{Memory: memory, Disk: disk}
}

func (e *appsEngine) Dial(ctx context.Context, app, service string, port int) (net.Conn, error) {
	rt := e.runtime()
	if rt == nil || !rt.Here() {
		return nil, appdoor.ErrAway
	}
	return rt.Dial(ctx, app, service, port)
}

// run asks root for the engine while the part is on. When the server ends the apps go on.
func (e *appsEngine) run(ctx context.Context) {
	if _, err := os.Stat(filepath.Join(wishesDir(e.a.Config), "apps")); err == nil && !e.a.serverAppsOn(context.WithoutCancel(ctx)) {
		e.wish(false)
	}
	e.a.whileServerApps(ctx, func(ctx context.Context) {
		e.wish(true)
		e.serve(ctx)
		<-ctx.Done()
		if !e.a.serverAppsOn(context.WithoutCancel(ctx)) {
			e.wish(false)
		}
	})
}

func (e *appsEngine) wish(on bool) {
	w := wire.Wants{Apps: on}
	if at, err := netip.ParseAddr(e.a.Settings.Get(context.Background(), calls.KeyPublic)); err == nil {
		w.Public = []netip.Addr{at}
	}
	if err := helper.Wish(wishesDir(e.a.Config), w); err != nil {
		e.a.Log.Error("the machine was not told about the engine for server apps", "err", err)
	}
}

func (e *appsEngine) serve(ctx context.Context) {
	rt := e.runtime()
	if rt == nil {
		c := e.a.engineConfig()(ctx)
		var err error
		rt, err = podman.New(podman.Config{
			Dir: machineDir(e.a.Config), Image: podman.Own(engine.New(c.Socket), c.Self), Log: e.a.Log,
			Said: func(v podman.Event) {
				select {
				case e.events <- v:
				default:
				}
			},
		})
		if err != nil {
			e.a.Log.Error("the engine for server apps cannot be used", "err", err)
			return
		}
		e.mu.Lock()
		e.rt = rt
		e.mu.Unlock()
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		rt.Run(ctx)
	}()
	for {
		select {
		case <-ended:
			return
		case v := <-e.events:
			e.tell(ctx, v)
		}
	}
}

// tell is about the disk alone: what else ends an app the service finds by itself.
func (e *appsEngine) tell(ctx context.Context, v podman.Event) {
	m := inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Server apps", SenderKey: "server-apps:disk"}
	switch v.Code {
	case podman.DiskLow:
		m.Title = "The disk for your server apps is getting full"
		m.Body = "No app can be installed or changed until there is room. If it gets worse, Popcan stops the app that grows most."
	case podman.DiskFull:
		m.Title = "Server app " + textcap.Quote(v.App, 80) + " was stopped because the disk is full"
		m.Body = "It had grown most. Make room, then start it again."
	default:
		return
	}
	if _, err := e.a.Surfaces.Inbox.Post(ctx, m); err != nil {
		e.a.Log.Warn("the owner was not told about the disk", "err", err)
	}
}
