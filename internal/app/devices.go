package app

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/browsers"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/extras"

	"github.com/popcan-app/popcan/internal/apppolicy"

	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/api/filesapi"
	"github.com/popcan-app/popcan/internal/api/trafficapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/permpolicy"
	"github.com/popcan-app/popcan/internal/sharedfiles"
	"github.com/popcan-app/popcan/internal/shell"
)

type closer interface{ Close() error }

func (a *App) wireDevices(ctx context.Context) error {
	now := time.Now
	var p devices.Provider
	switch a.Settings.Get(ctx, "devices.provider") {
	case "fake":
		fp := fake.New(now)
		fp.SetCA(a.deviceCA)
		p = fp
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
				CA:           a.deviceCA,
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
	listed := installedPackages(m)
	updates := appupdates.New(a.Store.Q, nil, now, func(ctx context.Context) (map[string][]deviceapi.Package, error) {
		out, err := listed(ctx)
		if p := a.presence.Load(); p != nil {
			p.refreshAll(ctx)
		}
		return out, err
	})
	m.OnDelete(func(ctx context.Context, id string) {
		if p := a.presence.Load(); p != nil {
			p.forget(ctx, id)
		}
	})
	appupdates.Register(a.API, updates)
	windows := browsers.New(browsers.Options{Fleet: m, Now: now, Log: a.Log})
	a.closers = append(a.closers, windows.Close)
	perms := permpolicy.New(permpolicy.Options{Fleet: m, Settings: a.Settings, Store: a.Store.Q, Now: now, Log: a.Log})
	a.Settings.Subscribe(perms.Setting)
	a.background(ctx, func(ctx context.Context) { perms.Run(ctx, permpolicy.DefaultEvery) })
	services := extras.New(extras.Options{Fleet: m, Repos: updates, Queries: a.Store.Q, Audit: a.Audit, Now: now, Log: a.Log, BeforeUpdate: a.backupBeforeUpdate})
	a.closers = append(a.closers, services.Close)
	m.OnDelete(func(ctx context.Context, id string) { _ = services.Forget(ctx, id) })
	extras.Register(a.API, services)
	extras.Register(a.Node.API, services)
	a.background(ctx, services.Run)
	o := devicesapi.Options{Log: a.Log, Policy: a.Apps, Updates: updates, BeforeUpdate: a.backupBeforeUpdate, Browsers: windows, Extras: services, Permissions: perms, Uninstalled: func(ctx context.Context, device, pkg string) {
		if p := a.presence.Load(); p != nil {
			p.removed(ctx, device, pkg)
		}
	}}
	if a.Surfaces.Inbox != nil {
		o.Forwarding = a.Surfaces.Inbox
		o.AppForwarding = a.Surfaces.Inbox
	}
	devicesapi.Register(a.API, m, o)
	devicesapi.Register(a.Node.API, m, o)
	a.background(ctx, func(ctx context.Context) { updates.Run(ctx, appUpdatesEvery) })
	shared := sharedfiles.New(sharedfiles.Options{Dir: filepath.Join(a.Config.DataDir, "shared")})
	a.closers = append(a.closers, shared.Close)
	filesapi.Register(a.API, m, filesapi.Options{Log: a.Log, Shared: shared})
	filesapi.Register(a.Node.API, m, filesapi.Options{Log: a.Log, Shared: shared})
	if a.Network != nil {
		trafficapi.Register(a.Node.API, a.Network)
	}
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) {
		total, running := m.Counts(ctx)
		s.Devices, s.Running = total, running
		s.Counts["devices"] = total
	}))
	a.background(ctx, m.Run)
	return nil
}

const appUpdatesEvery = 6 * time.Hour

func installedPackages(m *fleet.Manager) appupdates.Installed {
	return func(ctx context.Context) (map[string][]deviceapi.Package, error) {
		list, err := m.List(ctx)
		if err != nil {
			return nil, err
		}
		out := map[string][]deviceapi.Package{}
		for _, d := range list {
			if !d.Connected {
				continue
			}
			_ = m.Do(ctx, d.ID, func(c *deviceapi.Client) error {
				ps, err := c.Packages(ctx, true)
				if err == nil {
					out[d.ID] = ps
				}
				return err
			})
		}
		return out, nil
	}
}
