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
	trafficapi.Register(a.API, n)
	netapi.Register(a.API, n)
	return nil
}
