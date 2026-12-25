package app

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"path/filepath"
	"time"

	"github.com/popcan-app/popcan/internal/blocklist"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/egress"
	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/machine"
	"github.com/popcan-app/popcan/internal/exits/mux"
	"github.com/popcan-app/popcan/internal/exits/openvpn"
	"github.com/popcan-app/popcan/internal/exits/wireguard"
)

const (
	egressRebind   = 30 * time.Second
	blocklistEvery = 7 * 24 * time.Hour
	blocklistRetry = time.Hour
	blocklistPoll  = time.Minute
	blocklistFetch = 2 * time.Minute
)

var errBlocklists = errors.New("app: a block list could not be fetched")

var fakeEgressAddr = netip.MustParseAddr("192.0.2.1")

var blocklistSources = []blocklist.Source{
	{ID: "ads", URL: "https://raw.githubusercontent.com/StevenBlack/hosts/master/hosts"},
	{ID: "malware", URL: "https://malware-filter.gitlab.io/malware-filter/urlhaus-filter-hosts.txt"},
	{ID: "adult", URL: "https://raw.githubusercontent.com/StevenBlack/hosts/master/alternates/porn-only/hosts"},
}

type EgressDeps struct {
	Tokens exits.Tokens
	Meter  exits.Meter
	OnList func(id string, l blocklist.List, err error)

	sources []blocklist.Source
	enabled func(ctx context.Context) []string
	client  *http.Client
	addr    egress.AddrSource
	port    int
}

type fixedAddr netip.Addr

func (f fixedAddr) EgressAddr(context.Context) (netip.Addr, error) { return netip.Addr(f), nil }

type Egress struct {
	Pool       exits.Pool
	Server     *egress.Server
	Addr       egress.AddrSource
	Blocklists blocklist.Dir
}

func (a *App) wireEgress(ctx context.Context, d EgressDeps) *Egress {
	kinds := map[string]exits.Pool{
		exits.KindWireGuard: wireguard.New(wireguard.Options{Log: a.Log}),
		exits.KindOpenVPN:   openvpn.New(openvpn.Options{Log: a.Log}),
	}
	lines := a.machines.lines
	if lines != nil {
		kinds[exits.KindMachine] = machine.New(lines)
	}
	pool := mux.New(kinds)
	a.closers = append(a.closers, pool.Close)
	srv := egress.New(egress.Options{Pool: pool, Tokens: d.Tokens, Meter: d.Meter, Log: a.Log, Port: d.port})
	a.closers = append(a.closers, srv.Close)
	bind, advertise := d.addr, d.addr
	if bind == nil {
		bind, advertise = a.egressAddrSource(ctx)
	}
	a.background(ctx, func(ctx context.Context) { srv.Run(ctx, bind, egressRebind) })
	if lines != nil {
		advertise = egressAt{lines: lines, here: advertise, away: a.machines.phone}
		a.background(ctx, func(ctx context.Context) { serveMachines(ctx, lines, srv) })
	}
	if a.Network != nil {
		a.Network.SetExitValidator(pool)
		recheck := make(chan struct{}, 1)
		a.Network.Watch(func() {
			select {
			case recheck <- struct{}{}:
			default:
			}
		})
		a.background(ctx, func(ctx context.Context) {
			for {
				select {
				case <-ctx.Done():
					return
				case <-recheck:
					srv.Recheck()
				}
			}
		})
	}

	dir := blocklist.Dir{Path: filepath.Join(a.Config.DataDir, "blocklists")}
	sources, client := d.sources, d.client
	if sources == nil {
		sources = blocklistSources
	}
	if client == nil {
		client = &http.Client{Timeout: blocklistFetch}
	}
	enabled := d.enabled
	if enabled == nil {
		enabled = a.enabledBlocklists
	}
	f := &blocklist.Fetcher{Client: client, Sources: sources, Previous: dir.Count}
	save := func(id string, l blocklist.List, err error) {
		if err == nil {
			err = dir.Save(id, l)
		}
		if err != nil {
			a.Log.Warn("block list fetch failed", "list", id, "err", err)
		}
		if d.OnList != nil {
			d.OnList(id, l, err)
		}
	}
	a.refreshBlocklists = func(ctx context.Context) (int, error) {
		n, failed := 0, 0
		f.Refresh(ctx, enabled(ctx), func(id string, l blocklist.List, err error) {
			save(id, l, err)
			if err != nil {
				failed++
			} else {
				n++
			}
		})
		if failed > 0 {
			return n, errBlocklists
		}
		return n, ctx.Err()
	}
	sched := blocklist.Schedule{Every: blocklistEvery, Retry: blocklistRetry, Poll: blocklistPoll, Enabled: enabled, Fetched: dir.Fetched}
	a.background(ctx, func(ctx context.Context) {
		f.Run(ctx, sched, save)
	})
	return &Egress{Pool: pool, Server: srv, Addr: advertise, Blocklists: dir}
}

func (a *App) enabledBlocklists(ctx context.Context) []string {
	if a.Network == nil {
		return nil
	}
	lists, err := a.Network.Blocklists(ctx)
	if err != nil {
		return nil
	}
	var on []string
	for _, l := range lists {
		if l.Enabled {
			on = append(on, l.ID)
		}
	}
	return on
}

func (a *App) egressAddrSource(ctx context.Context) (bind, advertise egress.AddrSource) {
	if a.Settings.Get(ctx, "devices.provider") == "fake" {
		return fake.New(time.Now), fixedAddr(fakeEgressAddr)
	}
	engine := a.engineConfig()
	src := docker.New(func(ctx context.Context) docker.Config { return a.phoneNetworks(ctx, engine(ctx)) }, time.Now)
	return src, src
}
