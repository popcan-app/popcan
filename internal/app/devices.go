package app

import (
	"context"
	"os"
	"time"

	"github.com/popcan-app/popcan/internal/apppolicy"

	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/api/filesapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/shell"
)

type closer interface{ Close() error }

func (a *App) wireDevices(ctx context.Context) error {
	now := time.Now
	var p devices.Provider
	switch a.Settings.Get(ctx, "devices.provider") {
	case "fake":
		p = fake.New(now)
	default:
		self := ""
		if _, err := os.Stat("/.dockerenv"); err == nil {
			self, _ = os.Hostname()
		}
		p = docker.New(func(ctx context.Context) docker.Config {
			return docker.Config{
				Socket:       a.Settings.Get(ctx, "docker.socket"),
				Image:        a.Settings.Get(ctx, "devices.image"),
				SidecarImage: a.Settings.Get(ctx, "devices.sidecarImage"),
				Network:      a.Settings.Get(ctx, "devices.network"),
				Uplink:       a.Settings.Get(ctx, "devices.uplinkNetwork"),
				Self:         self,
				Log:          a.Log,
			}
		}, now)
	}
	if c, ok := p.(closer); ok {
		a.closers = append(a.closers, c.Close)
	}
	m := fleet.New(fleet.Options{Provider: p, Queries: a.Store.Q, Now: now, Log: a.Log})
	a.closers = append(a.closers, m.Close)
	a.Fleet = m
	a.Apps = apppolicy.New(a.Store.Q, now)
	devicesapi.Register(a.API, m, devicesapi.Options{Log: a.Log, Policy: a.Apps, Forwarding: a.Surfaces.Inbox})
	filesapi.Register(a.API, m, filesapi.Options{Log: a.Log})
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) {
		total, running := m.Counts(ctx)
		s.Devices, s.Running = total, running
		s.Counts["devices"] = total
	}))
	a.background(ctx, m.Run)
	return nil
}
