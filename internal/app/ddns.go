package app

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/ddns"
	"github.com/popcan-app/popcan/internal/link"
)

func (a *App) wireDDNS(keeper *link.Keeper, window func(context.Context) time.Duration) {
	a.DDNS = ddns.New(ddns.Options{
		Q:    a.Store.Q,
		Root: link.RootKey(),
		Key:  keeper.DNSKey,
		Config: func(ctx context.Context) ddns.Config {
			ctx = context.WithoutCancel(ctx)
			return ddns.Config{
				Enabled:   a.Settings.Bool(ctx, "link.enabled"),
				DDNS:      a.Settings.Bool(ctx, "link.ddns"),
				Portal:    a.Settings.Get(ctx, "link.portal"),
				Mode:      a.Settings.Get(ctx, "link.ddnsMode"),
				Name:      a.Settings.Get(ctx, "link.ddnsName"),
				Listen:    strings.TrimSpace(a.Settings.Get(ctx, "link.ddnsListen")),
				Addresses: a.Settings.Get(ctx, "link.ddnsAddresses"),
				ACME:      a.Settings.Get(ctx, "link.ddnsAcme"),
			}
		},
		SetName: func(ctx context.Context, name string) error { return a.Settings.Set(ctx, "link.ddnsName", name) },
		Dir:     filepath.Join(a.Config.DataDir, "ddns"),
		Log:     a.Log,
	})
	ddns.Register(a.API, a.DDNS, ddns.Auth{SignIns: a.Auth, Window: window})
	a.Settings.Subscribe(func(key, _ string) {
		if key == "link.enabled" || key == "link.portal" || strings.HasPrefix(key, "link.ddns") {
			a.DDNS.Kick()
		}
	})
}
