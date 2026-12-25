package app

import (
	"context"
	"net"
	"net/netip"
	"os"
	"time"

	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/tunnel"
)

func (a *App) wireTunnel(ctx context.Context) error {
	owner, err := a.engineOwner(ctx)
	if err != nil {
		return err
	}
	var rt tunnel.Runtime
	if a.Settings.Get(ctx, "devices.provider") != "fake" {
		self := ""
		if inContainer(os.Stat) {
			self, _ = os.Hostname()
		}
		rt = docker.NewTunnel(owner, tunnel.Image, func(ctx context.Context) docker.Config {
			return docker.Config{Socket: a.Settings.Get(ctx, "docker.socket"), SidecarImage: a.Settings.Get(ctx, "devices.sidecarImage"), Self: self, Log: a.Log}
		})
	}
	pages, err := a.Config.PagesListen()
	if err != nil {
		pages = ""
	}
	a.tunnel = tunnel.New(tunnel.Deps{
		Q: a.Store.Q, Secrets: stash.New(a.Surfaces.Stash), Settings: a.Settings, Runtime: rt,
		Panel: ownPort(a.Config.Listen), Pages: ownPort(pages), Now: time.Now, Log: a.Log,
	})
	tunnel.Register(a.API, a.tunnel, a.recentOwner)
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
