package app

import (
	"context"
	"crypto/ed25519"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/relay"

	"github.com/popcan-app/popcan/internal/api/peersapi"
	"github.com/popcan-app/popcan/internal/link/iroh"
	"github.com/popcan-app/popcan/internal/mesh"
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
	a.Node = mesh.NewNode(mesh.NodeOptions{
		Roster:    a.roster,
		Rotations: p,
		Listen:    func(mains []relay.EndpointID) (net.Listener, error) { return a.Iroh.Listen(iroh.ALPNMesh, mains...) },
		DialMain: func(ctx context.Context, main mesh.Peer) (net.Conn, error) {
			return p.DialMesh(ctx, main.Address, ed25519.PublicKey(main.Key[:]))
		},
		Log: a.Log,
	})
	peersapi.Register(a.API, p, peersapi.Auth{Rotator: rotator{a}, SignIns: a.Auth, Window: func(ctx context.Context) time.Duration {
		return time.Duration(a.Settings.Int(ctx, "stash.revealMinutes")) * time.Minute
	}})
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

func (a *App) wireRelay(ctx context.Context, change func(*iroh.Options)) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	opt := iroh.Options{
		Dir:    filepath.Join(a.Config.DataDir, "link"),
		Binary: filepath.Join(filepath.Dir(exe), "popcan-link"),
		Key:    a.Peers.EndpointKey(),
		Portal: a.Surfaces.Link,
		Log:    a.Log,
	}
	if change != nil {
		change(&opt)
	}
	l, err := iroh.New(opt)
	if err != nil {
		return err
	}
	a.Iroh = l
	a.Settings.Subscribe(func(key, _ string) {
		if key == "link.enabled" || key == "link.relay" || key == "link.ddns" {
			a.Surfaces.Link.Kick()
		}
	})
	a.Peers.SetRelay(joinRelay{l: l, on: a.Surfaces.Link.RelayOn})
	a.Hub = mesh.NewHub(a.API, mesh.HubOptions{
		Roster:    a.roster,
		Rotations: a.Peers,
		On:        a.Surfaces.Link.RelayOn,
		Dial: func(ctx context.Context, key relay.EndpointID) (net.Conn, error) {
			return l.DialPeer(ctx, key, iroh.ALPNMesh)
		},
	})
	a.closers = append(a.closers, a.Node.Close, a.Hub.Close)
	a.Peers.SetMesh(func(c net.Conn, key ed25519.PublicKey) bool { return a.Hub.Offer(c, relay.EndpointID(key)) })
	a.Peers.OnChange(func() { a.syncMesh(context.Background()) })
	a.Peers.OnRekey(a.rekeyed)
	a.syncMesh(ctx)
	return nil
}

func (a *App) syncMesh(ctx context.Context) {
	a.Node.Sync(ctx)
	a.Hub.Sync(ctx)
	a.Peers.Serve(ctx)
}

func (a *App) roster(ctx context.Context) ([]mesh.Peer, error) {
	list, err := a.Peers.Servers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]mesh.Peer, 0, len(list))
	for _, s := range list {
		key, err := id.DecodeID(s.ID)
		if err != nil {
			continue
		}
		out = append(out, mesh.Peer{ID: s.ID, Key: relay.EndpointID(key), Name: s.Name, Main: s.Role == peers.RoleMain, Address: s.Address})
	}
	return out, nil
}

type joinRelay struct {
	l  *iroh.Link
	on func(context.Context) bool
}

func (r joinRelay) On(ctx context.Context) bool { return r.on(ctx) }

func (r joinRelay) Home(context.Context) string {
	st, _ := r.l.Status()
	return st.Relay
}

func (r joinRelay) Dial(ctx context.Context, main ed25519.PublicKey, url string) (net.Conn, error) {
	c, err := r.l.Dial(ctx, relay.EndpointID(main), iroh.ALPNJoin, iroh.Route{Relay: url})
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (r joinRelay) Listen() (net.Listener, error) {
	ln, err := r.l.Listen(iroh.ALPNJoin)
	if err != nil {
		return nil, err
	}
	return ln, nil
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
