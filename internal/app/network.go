package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/api/netapi"
	"github.com/popcan-app/popcan/internal/api/trafficapi"
	"github.com/popcan-app/popcan/internal/network"
)

func (a *App) wireNetwork(ctx context.Context) error {
	n, err := network.New(ctx, a.Store.Q, time.Now)
	if err != nil {
		return err
	}
	a.Network = n
	n.SetDefault(a.Settings.Bool(ctx, "network.mitm"))
	a.Settings.Subscribe(func(key, value string) {
		if key == "network.mitm" {
			n.SetDefault(value == "true")
		}
	})
	trafficapi.Register(a.API, n)
	netapi.Register(a.API, n)
	return nil
}

func (a *App) deviceCA(ctx context.Context, device string) []byte {
	if a.Network == nil || !a.Settings.Bool(ctx, "network.mitm") {
		return nil
	}
	cert, _, err := a.Network.CAPEM(ctx, device)
	if err != nil {
		return nil
	}
	return cert
}
