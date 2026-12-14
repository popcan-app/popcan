package app

import (
	"context"
	"net"

	"github.com/popcan-app/popcan/internal/api/appdataapi"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
)

type appDataFleet struct {
	m *fleet.Manager
}

func (f appDataFleet) Phone(ctx context.Context) (fleet.Device, error) {
	return f.m.Get(ctx)
}

func (f appDataFleet) Do(ctx context.Context, fn func(*deviceapi.Client) error) error {
	return f.m.Do(ctx, fn)
}

func (f appDataFleet) Socket(ctx context.Context, name string) (net.Conn, error) {
	return f.m.Socket(ctx, name)
}

func (a *App) wireAppData() {
	appdataapi.Register(a.API, appDataFleet{m: a.Fleet}, appdataapi.Options{Log: a.Log})
}
