package app

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/api/peersapi"
	"github.com/popcan-app/popcan/internal/link/iroh"
	"github.com/popcan-app/popcan/internal/peers"
)

func (a *App) wireLink(ctx context.Context) error {
	p, err := peers.New(ctx, a.Store.Q, peers.Options{
		Name:    func(ctx context.Context) string { return a.Settings.Get(ctx, "server.name") },
		Listen:  func(ctx context.Context) string { return a.Settings.Get(ctx, "link.joinListen") },
		Address: func(ctx context.Context) []netip.AddrPort { return joinHints(a.Settings.Get(ctx, "link.joinAddress")) },
		Log:     a.Log,
	})
	if err != nil {
		return err
	}
	a.Peers = p
	peersapi.Register(a.API, p)
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				p.Sweep()
			case <-stop:
				return
			}
		}
	}()
	a.closers = append(a.closers, func() error { close(stop); return p.Close() })
	return nil
}

func (a *App) wireRelay() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	l, err := iroh.New(iroh.Options{
		Dir:    filepath.Join(a.Config.DataDir, "link"),
		Binary: filepath.Join(filepath.Dir(exe), "popcan-link"),
		Key:    a.Peers.EndpointKey(),
		Portal: a.Surfaces.Link,
		Log:    a.Log,
	})
	if err != nil {
		return err
	}
	a.Iroh = l
	a.Settings.Subscribe(func(key, _ string) {
		if key == "link.enabled" || key == "link.relay" {
			a.Surfaces.Link.Kick()
		}
	})
	return nil
}

func joinHints(v string) []netip.AddrPort {
	var out []netip.AddrPort
	for f := range strings.SplitSeq(v, ",") {
		ap, err := netip.ParseAddrPort(strings.TrimSpace(f))
		if err == nil && ap.Port() != 0 && ap.Addr().IsGlobalUnicast() && !ap.Addr().Is4In6() && ap.Addr().Zone() == "" && len(out) < 4 {
			out = append(out, ap)
		}
	}
	return out
}
