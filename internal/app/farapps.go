package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"

	"github.com/popcan-app/popcan/internal/config"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/run/podman"
)

// helperApps runs server apps on a machine that helps. Its engine comes when the main machine wants it. A machine that
// cannot have them still serves the phone.
func helperApps(cfg config.Config, log *slog.Logger) (helper.Apps, error) {
	self := ""
	if inContainer(os.Stat) {
		self, _ = os.Hostname()
	}
	rt, err := podman.New(podman.Config{Dir: machineDir(cfg), Image: podman.Own(engine.New(engine.DefaultSocket), self), Log: log, Restic: resticBy, Disks: disksForApps(nil)})
	if err != nil {
		log.Error("this machine runs no server apps", "err", err)
		return nil, err
	}
	return rt, nil
}

func (a *App) appMachines(ctx context.Context) ([]machines.AppMachine, error) {
	if a.machines.service == nil {
		return nil, nil
	}
	return a.machines.service.AppMachines(ctx)
}

func (a *App) farReady(ctx context.Context, machine string) error {
	if a.machines.service == nil {
		return nil
	}
	err := a.machines.service.AppsReady(ctx, machine)
	if errors.Is(err, machines.ErrNotFound) {
		return serverapps.ErrLost
	}
	return err
}

func (a *App) farApps(ctx context.Context, machine string) (run.Runtime, error) {
	if a.machines.service == nil {
		return nil, serverapps.ErrUnavailable
	}
	rt, err := a.machines.service.Apps(ctx, machine)
	switch {
	case errors.Is(err, machines.ErrNotFound):
		return nil, serverapps.ErrLost
	case errors.Is(err, wire.ErrAway):
		return nil, serverapps.ErrUnavailable
	case err != nil:
		return nil, err
	}
	return rt, nil
}

func (a *App) farRoom(ctx context.Context, machine string) serverapps.ServerAppRoom {
	if a.machines.service == nil {
		return serverapps.ServerAppRoom{}
	}
	r, err := a.machines.service.AppsRoom(ctx, machine)
	if err != nil {
		return serverapps.ServerAppRoom{}
	}
	return serverapps.ServerAppRoom{Memory: r.Memory, Disk: r.Disk}
}

func (a *App) dialFarApp(ctx context.Context, machine string, to wire.AppPort) (net.Conn, error) {
	if a.machines.service == nil {
		return nil, appdoor.ErrAway
	}
	c, err := a.machines.service.DialApp(ctx, machine, to)
	if errors.Is(err, wire.ErrAway) || errors.Is(err, machines.ErrNotFound) {
		return nil, appdoor.ErrAway
	}
	return c, err
}
