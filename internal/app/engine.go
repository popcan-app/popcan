package app

import (
	"context"
	"os"

	"github.com/popcan-app/popcan/internal/devices/docker"
)

// engineConfig is how a part of the server reaches the engine of this machine, and the container the server runs in.
func (a *App) engineConfig() func(context.Context) docker.Config {
	self := ""
	if inContainer(os.Stat) {
		self, _ = os.Hostname()
	}
	return func(ctx context.Context) docker.Config {
		return docker.Config{Socket: a.Settings.Get(ctx, "docker.socket"), Self: self, Log: a.Log, Find: a.find}
	}
}

func (a *App) phoneNetworks(ctx context.Context, c docker.Config) docker.Config {
	c.Network = a.Settings.Get(ctx, "devices.network")
	c.Uplink = a.Settings.Get(ctx, "devices.uplinkNetwork")
	return c
}
