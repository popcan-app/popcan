package app

import (
	"context"
	"net"
	"slices"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/appdataapi"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
)

type appDataFleet struct {
	m  *fleet.Manager
	as func(ctx context.Context, c *deviceapi.Client) (*deviceapi.Client, error)
}

func (f appDataFleet) Phone(ctx context.Context) (fleet.Device, error) {
	return f.m.Get(ctx)
}

func (f appDataFleet) Do(ctx context.Context, fn func(*deviceapi.Client) error) error {
	return f.m.Do(ctx, func(c *deviceapi.Client) error {
		c, err := f.as(ctx, c)
		if err != nil {
			return err
		}
		return fn(c)
	})
}

func (f appDataFleet) Socket(ctx context.Context, name string) (net.Conn, error) {
	return f.m.Socket(ctx, name)
}

func (a *App) wireAppData() {
	appdataapi.Register(a.API, appDataFleet{m: a.Fleet, as: a.phoneAs}, appdataapi.Options{Log: a.Log, May: func(ctx context.Context, pkg string) error {
		if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" && slices.Contains(a.keptApps(ctx), pkg) {
			return agenttools.ErrKept
		}
		return nil
	}})
}
