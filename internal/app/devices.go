package app

import (
	"context"
	"io"
	"path/filepath"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/api/filesapi"
	"github.com/popcan-app/popcan/internal/appinstall"
	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/browsers"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/permpolicy"
	"github.com/popcan-app/popcan/internal/savedfiles"
	"github.com/popcan-app/popcan/internal/shell"
)

type closer interface{ Close() error }

type phoneForwarding struct{ in *inbox.Service }

func (p phoneForwarding) DeviceForwarding(ctx context.Context) bool { return p.in.Forwarding(ctx) }
func (p phoneForwarding) SetDeviceForwarding(ctx context.Context, on bool) error {
	return p.in.SetForwarding(ctx, on)
}

func (a *App) wireDevices(ctx context.Context) error {
	now := time.Now
	var p devices.Provider
	switch a.Settings.Get(ctx, "devices.provider") {
	case "fake":
		fp := fake.New(now)
		fp.SetCA(a.deviceCA)
		p, a.fakePhone = fp, fp
		if a.machines.around != nil {
			p = a.machines.around(fp)
		}
	default:
		engine, dir := a.engineConfig(), phoneDir(a.Config)
		dp := docker.New(func(ctx context.Context) docker.Config {
			c := a.phoneNetworks(ctx, engine(ctx))
			c.Image = a.Settings.Get(ctx, "devices.image")
			c.SidecarImage = a.Settings.Get(ctx, "devices.sidecarImage")
			c.CA = a.deviceCA
			c.Dir = dir
			return c
		}, now)
		p, a.images, a.coolDown = dp, dp, dp.CoolDown
		if a.own == nil {
			a.own = dp
		}
		a.background(ctx, dp.WatchTrials)
		a.background(ctx, dp.WatchSwap)
	}
	if c, ok := p.(closer); ok {
		a.closers = append(a.closers, c.Close)
	}
	if err := a.wireMachines(ctx, p); err != nil {
		return err
	}
	placed := remote.NewPlaced(a.machines.service.Place)
	a.machines.phone = placed
	m := fleet.New(fleet.Options{
		Provider: placed, Queries: a.Store.Q, Now: now, Log: a.Log, Free: placed.Free, Line: a.machines.service.PhoneLine, GaveUp: a.phoneGaveUp, Updated: a.phoneUpdated,
		Restored: a.phoneRestored, Coming: a.phoneComing, Orders: filepath.Join(a.Config.DataDir, "phone.update"),
		Flush: func(context.Context) error { return a.Store.Flush() }, Swapped: a.countSwap,
	})
	a.closers = append(a.closers, m.Close)
	if _, err := m.EnsurePhone(ctx); err != nil {
		return err
	}
	a.Fleet = m
	a.phoneOf.Store(m)
	if err := a.wirePhoneMove(ctx); err != nil {
		return err
	}
	a.Apps = apppolicy.New(a.Store.Q, now)
	a.Apps.OnChange(func(ctx context.Context) {
		if a.Surfaces.Asks != nil {
			a.Surfaces.Asks.Follow(context.WithoutCancel(ctx))
		}
	})
	listed := installedPackages(m)
	updates := appupdates.New(a.Store.Q, nil, now, func(ctx context.Context) ([]deviceapi.Package, error) {
		out, err := listed(ctx)
		if pr := a.presence.Load(); pr != nil {
			pr.refresh(ctx)
		}
		return out, err
	})
	appupdates.Register(a.API, updates)
	windows := browsers.New(browsers.Options{Fleet: m, Now: now, Log: a.Log})
	a.closers = append(a.closers, windows.Close)
	a.readDeclared(ctx)
	perms := permpolicy.New(permpolicy.Options{Fleet: fleet.Watched{Manager: m}, Settings: a.Settings, Store: a.Store.Q, Now: now, Log: a.Log, Denied: a.declaredDenied, Copies: a.copies})
	a.perms = perms
	a.Settings.Subscribe(perms.Setting)
	a.background(ctx, func(ctx context.Context) { perms.Run(ctx, permpolicy.DefaultEvery) })
	if err := a.wireServices(ctx, m, now); err != nil {
		return err
	}
	if err := a.wireWorkspaces(ctx, m, updates, perms); err != nil {
		return err
	}
	guard := bundledGuard{a.Services, a.GoogleAccounts, m}
	used := func(display int) {
		if a.Slots != nil {
			a.Slots.Touched(display)
		}
	}
	o := devicesapi.Options{Used: used, Launched: a.ownerOpened, Touch: func(ctx context.Context, display int, text bool) error {
		a.drives.noteToken(ctx, display)
		used(display)
		return guard.touch(ctx, display, text)
	}, Copied: a.copiedApp, Switched: func(ctx context.Context) { _ = a.Workspaces.Refresh(ctx) }, Log: a.Log, Secrets: a.Surfaces.Secrets, Policy: a.Apps, Browsers: windows, Permissions: perms, Uninstalled: func(ctx context.Context, pkg string) {
		if pr := a.presence.Load(); pr != nil {
			pr.removed(ctx, pkg)
		}
		a.Workspaces.Removed(ctx, pkg)
		a.PlayUpdates.Done(pkg)
	}}
	o.FrameRates = a.frameRates
	o.LogRead = a.countLogRead
	if a.Surfaces.Inbox != nil {
		o.Forwarding = phoneForwarding{a.Surfaces.Inbox}
		o.AppForwarding = a.Surfaces.Inbox
	}
	a.a11yOptions(&o)
	a.repairOptions(&o)
	a.wireHelp(ctx, devicesapi.Register(a.API, m, o))
	a.wireA11ySync(ctx, m)
	a.wireDiskUse(m)
	a.appUpdates = updates
	a.background(ctx, func(ctx context.Context) { checkWhenUp(ctx, m.Ready, updates.Check, time.After) })
	a.Saved = savedfiles.New(a.Store, time.Now)
	a.background(ctx, a.hearFiles)
	a.Files = filesapi.Register(a.API, m, filesapi.Options{Log: a.Log, Saved: a.Saved, ServerApps: fileTakers{a}, Inspect: func(ctx context.Context, name string, size int64, body io.Reader) (appinstall.AppFile, error) {
		return a.Installs.Inspect(ctx, name, size, "", body)
	}})
	a.Shell.Add(count("apps", "devices.read", func(context.Context) int { return a.newVersions() }))
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) {
		s.Running = m.Running()
		if d, err := m.Seen(ctx); err == nil {
			s.Phone = phoneState(d)
			if d.Away != nil {
				s.PhoneAway = d.Away.Code
			}
		}
	}))
	a.Surfaces.Own.SetPhone(phoneCopies{m: m, ready: snapshotReadyWait})
	a.resumeRestore(ctx)
	a.background(ctx, m.Run)
	return nil
}

const phoneUpPoll = 30 * time.Second

// checkWhenUp checks once, as soon as the phone answers and its apps can be read.
func checkWhenUp(ctx context.Context, ready func() bool, check func(context.Context) error, after func(time.Duration) <-chan time.Time) {
	for {
		if ready() && check(ctx) == nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-after(phoneUpPoll):
		}
	}
}

func installedPackages(m *fleet.Manager) appupdates.Installed {
	return func(ctx context.Context) ([]deviceapi.Package, error) {
		var ps []deviceapi.Package
		err := m.Do(ctx, func(c *deviceapi.Client) error {
			var err error
			ps, err = c.Packages(ctx, true)
			return err
		})
		return ps, err
	}
}

func (a *App) frameRates(ctx context.Context) devicesapi.FrameRates {
	n := func(k string) int {
		v, _ := strconv.Atoi(a.Settings.Get(ctx, k))
		return v
	}
	return devicesapi.FrameRates{Viewer: n("screen.viewerFps"), Agent: n("screen.agentFps")}
}
