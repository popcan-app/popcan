package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/api/netapi"
	"github.com/popcan-app/popcan/internal/blocklist"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

type savedLists struct{ dir blocklist.Dir }

func (s savedLists) Open(_ context.Context, ref netplan.BlocklistRef) (io.ReadCloser, error) {
	l, err := s.dir.Load(ref.ID)
	if err != nil {
		return nil, err
	}
	if l.SHA256 != ref.SHA256 {
		return nil, errors.New("block list changed")
	}
	return io.NopCloser(bytes.NewReader(l.Encode())), nil
}

type ifaceAddrs func() ([]net.Addr, error)

func localGuard(addrs ifaceAddrs, egress func(context.Context) (netip.Addr, error)) func(context.Context) []netip.Prefix {
	return func(ctx context.Context) []netip.Prefix {
		ea, err := egress(ctx)
		if err != nil || !ea.IsValid() {
			return nil
		}
		list, err := addrs()
		if err != nil {
			return nil
		}
		out := []netip.Prefix{}
		for _, p := range ipNets(list) {
			if !p.Addr().IsLoopback() && p.Contains(ea.Unmap()) {
				out = append(out, p.Masked())
			}
		}
		return out
	}
}

type hostIfaces func() ([]routing.Iface, error)

func systemIfaces() ([]routing.Iface, error) {
	list, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]routing.Iface, 0, len(list))
	for _, in := range list {
		addrs, err := in.Addrs()
		if err != nil {
			continue
		}
		out = append(out, routing.Iface{Name: in.Name, Up: in.Flags&net.FlagUp != 0, Loopback: in.Flags&net.FlagLoopback != 0, Prefixes: ipNets(addrs)})
	}
	return out, nil
}

func ipNets(addrs []net.Addr) []netip.Prefix {
	out := []netip.Prefix{}
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		ones, bits := n.Mask.Size()
		if !ok || bits == 0 {
			continue
		}
		if ip.Is4In6() && bits == 128 {
			ones -= 96
		}
		if p, err := ip.Unmap().Prefix(ones); err == nil {
			out = append(out, p)
		}
	}
	return out
}

const maxAddressFile = 16 << 10

// ownAddresses are the public addresses of the machine, which its root writes down: a container does not see them.
func ownAddresses(file string) func() []netip.Prefix {
	return func() []netip.Prefix {
		f, err := os.Open(file) //nolint:gosec // a constant, or a file of a test
		if err != nil {
			return nil
		}
		defer func() { _ = f.Close() }()
		b, _ := io.ReadAll(io.LimitReader(f, maxAddressFile))
		list := []netip.Addr{}
		for w := range strings.FieldsSeq(string(b)) {
			if a, err := netip.ParseAddr(w); err == nil {
				list = append(list, a)
			}
		}
		return routing.PublicOwn(list)
	}
}

// hostLAN is what auto closes: every private network, since a container cannot tell which are around it, and the machine's own public addresses.
func hostLAN(container bool, ifaces hostIfaces, guard func(context.Context) []netip.Prefix, own func() []netip.Prefix) func(context.Context) []netip.Prefix {
	if container {
		return func(context.Context) []netip.Prefix { return append(routing.PrivateLAN(), own()...) }
	}
	return func(ctx context.Context) []netip.Prefix {
		list, err := ifaces()
		if err != nil {
			return []netip.Prefix{}
		}
		return routing.DetectLAN(list, guard(ctx))
	}
}

func inContainer(stat func(string) (os.FileInfo, error)) bool {
	for _, f := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := stat(f); err == nil {
			return true
		}
	}
	return false
}

func watchLAN(lan func(context.Context) []netip.Prefix, kick func(), every time.Duration) func(context.Context) {
	return func(ctx context.Context) {
		last := lan(ctx)
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			if now := lan(ctx); !slices.Equal(now, last) {
				last = now
				kick()
			}
		}
	}
}

func recordBlocklist(ctx context.Context, n *network.Service) func(string, blocklist.List, error) {
	ctx = context.WithoutCancel(ctx)
	return func(id string, l blocklist.List, err error) {
		if err != nil {
			_ = n.BlocklistFailed(ctx, id, "fetch")
			return
		}
		_ = n.RecordBlocklist(ctx, id, l.SHA256, int64(len(l.Domains)))
	}
}

func (a *App) wireNetApply(ctx context.Context) {
	if a.Network == nil || a.Fleet == nil {
		return
	}
	n := a.Network
	n.SetZone(a.Settings.Location)
	n.SetMachines(a.machines.lines)
	eg := a.wireEgress(ctx, EgressDeps{Tokens: n, Meter: n, OnList: recordBlocklist(ctx, n)})
	opts := a.netApplyOptions(n, eg)
	n.SetReplaySender(replaySender(a.Fleet.NetClient))
	ap := netapply.New(opts)
	a.netApply.Store(ap)
	a.background(ctx, func(ctx context.Context) { ap.WatchChoices(ctx, declaredPoll) })
	a.Settings.Subscribe(func(key, _ string) {
		if key == "server.timeZone" {
			n.ZoneChanged()
			ap.Kick()
		}
	})
	netapi.RegisterApply(a.API, n, ap)
	a.background(ctx, ap.Run)
	a.background(ctx, watchLAN(opts.LAN, ap.Kick, time.Minute))
}

func (a *App) netApplyOptions(n *network.Service, eg *Egress) netapply.Options {
	guard := localGuard(net.InterfaceAddrs, eg.Addr.EgressAddr)
	container := inContainer(os.Stat)
	var workOf func(pkg string) string
	if a.Works != nil {
		workOf = a.Works.HolderOf
	}
	return netapply.Options{
		WorkOf:   workOf,
		Declared: a.declaredNetworks,
		Profiles: func() {
			select {
			case a.otherProfiles <- struct{}{}:
			default:
			}
		},
		Network:   n,
		Fleet:     fleet.Watched{Manager: a.Fleet},
		Sidecar:   a.Fleet.NetClient,
		Log:       a.Log,
		Now:       time.Now,
		Scan:      a.netScan,
		Pool:      eg.Pool,
		Egress:    eg.Addr.EgressAddr,
		Guard:     guard,
		LAN:       hostLAN(container, systemIfaces, guard, ownAddresses(config.AddressesFile)),
		Machines:  a.machines.lines,
		Container: container,
		SpeedTest: func(ctx context.Context) (string, string) {
			return a.Settings.Get(ctx, "network.speedTestDownload"), a.Settings.Get(ctx, "network.speedTestUpload")
		},
		Blocklists: savedLists{dir: eg.Blocklists},
		Location: func(ctx context.Context) string {
			if l := a.Settings.Location(ctx).String(); l != "Local" {
				return l
			}
			return "UTC"
		},
	}
}

type netReplayer interface {
	NetReplay(ctx context.Context, r traffic.ReplayRequest) (traffic.Flow, error)
}

func replaySender(client func(ctx context.Context) (netplan.Client, error)) network.ReplaySender {
	return func(ctx context.Context, r traffic.ReplayRequest) (traffic.Flow, error) {
		c, err := client(ctx)
		if err != nil {
			return traffic.Flow{}, traffic.ErrReplayOff
		}
		rp, ok := c.(netReplayer)
		if !ok {
			return traffic.Flow{}, traffic.ErrReplayOff
		}
		return rp.NetReplay(ctx, r)
	}
}
