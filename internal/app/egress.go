package app

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/popcan-app/popcan/internal/blocklist"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/egress"
	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/wireguard"
)

const (
	egressRebind   = 30 * time.Second
	blocklistEvery = 24 * time.Hour
	blocklistFetch = 2 * time.Minute
)

var blocklistSources = []blocklist.Source{
	{ID: "ads", URL: "https://raw.githubusercontent.com/StevenBlack/hosts/master/hosts"},
	{ID: "malware", URL: "https://urlhaus.abuse.ch/downloads/hostfile/"},
	{ID: "adult", URL: "https://raw.githubusercontent.com/StevenBlack/hosts/master/alternates/porn-only/hosts"},
}

type EgressDeps struct {
	Tokens exits.Tokens
	Meter  exits.Meter
	OnList func(id string, l blocklist.List, err error)

	sources []blocklist.Source
	client  *http.Client
	addr    egress.AddrSource
	port    int
}

type Egress struct {
	Pool       exits.Pool
	Server     *egress.Server
	Addr       egress.AddrSource
	Blocklists blocklist.Dir
}

func (a *App) wireEgress(ctx context.Context, d EgressDeps) *Egress {
	pool := wireguard.New(wireguard.Options{Log: a.Log})
	a.closers = append(a.closers, pool.Close)
	srv := egress.New(egress.Options{Pool: pool, Tokens: d.Tokens, Meter: d.Meter, Log: a.Log, Port: d.port})
	a.closers = append(a.closers, srv.Close)
	src := d.addr
	if src == nil {
		src = a.egressAddrSource(ctx)
	}
	a.background(ctx, func(ctx context.Context) { srv.Run(ctx, src, egressRebind) })

	dir := blocklist.Dir{Path: filepath.Join(a.Config.DataDir, "blocklists")}
	sources, client := d.sources, d.client
	if sources == nil {
		sources = blocklistSources
	}
	if client == nil {
		client = &http.Client{Timeout: blocklistFetch}
	}
	f := &blocklist.Fetcher{Client: client, Sources: sources}
	a.background(ctx, func(ctx context.Context) {
		f.Run(ctx, blocklistEvery, func(id string, l blocklist.List, err error) {
			if err == nil {
				err = dir.Save(id, l)
			}
			if err != nil {
				a.Log.Warn("block list fetch failed", "list", id, "err", err)
			}
			if d.OnList != nil {
				d.OnList(id, l, err)
			}
		})
	})
	return &Egress{Pool: pool, Server: srv, Addr: src, Blocklists: dir}
}

func (a *App) egressAddrSource(ctx context.Context) egress.AddrSource {
	if a.Settings.Get(ctx, "devices.provider") == "fake" {
		return fake.New(time.Now)
	}
	self := ""
	if _, err := os.Stat("/.dockerenv"); err == nil {
		self, _ = os.Hostname()
	}
	return docker.New(func(ctx context.Context) docker.Config {
		return docker.Config{
			Socket:  a.Settings.Get(ctx, "docker.socket"),
			Network: a.Settings.Get(ctx, "devices.network"),
			Uplink:  a.Settings.Get(ctx, "devices.uplinkNetwork"),
			Self:    self,
			Log:     a.Log,
		}
	}, time.Now)
}
