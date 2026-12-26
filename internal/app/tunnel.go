package app

import (
	"context"
	"net"
	"net/netip"
	"time"

	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/tunnel"
)

func (a *App) wireTunnel(ctx context.Context) error {
	if err := a.newTunnel(ctx); err != nil {
		return err
	}
	tunnel.Register(a.API, a.tunnel, a.recentOwner, a.serverAppsOn)
	return nil
}

func (a *App) newTunnel(ctx context.Context) error {
	owner, err := a.engineOwner(ctx)
	if err != nil {
		return err
	}
	var rt tunnel.Runtime
	if a.Settings.Get(ctx, "devices.provider") != "fake" {
		engine := a.engineConfig()
		rt = docker.NewTunnel(owner, tunnel.Image, func(ctx context.Context) docker.Config {
			c := engine(ctx)
			c.SidecarImage = a.Settings.Get(ctx, "devices.sidecarImage")
			return c
		})
	}
	pages, err := a.Config.PagesListen()
	if err != nil {
		pages = ""
	}
	apps, err := a.Config.AppsListen()
	if err != nil {
		apps = ""
	}
	a.tunnel = tunnel.New(tunnel.Deps{
		Q: a.Store.Q, Secrets: stash.New(a.Surfaces.Stash), Settings: a.Settings, Runtime: rt,
		Panel: ownPort(a.Config.Listen), Pages: ownPort(pages), Apps: ownPort(apps), Names: a.appLabels, AppsOn: a.serverAppsOn, Now: time.Now, Log: a.Log,
	})
	return nil
}

// ownPort is where this process reaches a port it listens on: on the loopback, so that the port believes the tunnel's
// word about its visitors, unless the port is open on one other address alone.
func ownPort(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return ""
	}
	if ip, err := netip.ParseAddr(host); err != nil && host == "" || err == nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}
