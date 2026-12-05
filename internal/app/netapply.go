package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"time"

	"github.com/popcan-app/popcan/internal/api/netapi"
	"github.com/popcan-app/popcan/internal/blocklist"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/network"
)

type sidecarSource interface {
	NetClient(ctx context.Context, device string) (netplan.Client, error)
}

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
		for _, a := range list {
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
			p, err := ip.Unmap().Prefix(ones)
			if err != nil || ip.Unmap().IsLoopback() || !p.Contains(ea.Unmap()) {
				continue
			}
			out = append(out, p)
		}
		return out
	}
}

func (a *App) wireNetApply(ctx context.Context) {
	if a.Network == nil || a.Fleet == nil {
		return
	}
	n := a.Network
	n.SetZone(a.Settings.Location)
	eg := a.wireEgress(ctx, EgressDeps{Tokens: n, Meter: n, OnList: func(id string, l blocklist.List, err error) {
		if err != nil {
			_ = n.BlocklistFailed(context.WithoutCancel(ctx), id, "fetch")
			return
		}
		_ = n.RecordBlocklist(context.WithoutCancel(ctx), id, l.SHA256, int64(len(l.Domains)))
	}})
	ap := netapply.New(a.netApplyOptions(n, eg))
	a.Settings.Subscribe(func(key, _ string) {
		if key == "server.timeZone" {
			n.ZoneChanged()
			ap.Kick("")
		}
	})
	netapi.RegisterApply(a.API, n, ap)
	a.background(ctx, ap.Run)
}

func (a *App) netApplyOptions(n *network.Service, eg *Egress) netapply.Options {
	o := netapply.Options{
		Network:    n,
		Fleet:      a.Fleet,
		Log:        a.Log,
		Now:        time.Now,
		Pool:       eg.Pool,
		Egress:     eg.Addr.EgressAddr,
		Guard:      localGuard(net.InterfaceAddrs, eg.Addr.EgressAddr),
		Blocklists: savedLists{dir: eg.Blocklists},
		Location: func(ctx context.Context) string {
			if l := a.Settings.Location(ctx).String(); l != "Local" {
				return l
			}
			return "UTC"
		},
	}
	if s, ok := any(a.Fleet).(sidecarSource); ok {
		o.Sidecar = s.NetClient
	}
	return o
}
