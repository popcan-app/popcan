package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/applive"
	"github.com/popcan-app/popcan/internal/webcontent"
	"github.com/popcan-app/popcan/internal/work"
)

func (a *App) wire(ctx context.Context) error {
	a.wireServer(ctx)
	if err := a.wireSurfaces(ctx); err != nil {
		return err
	}
	if err := a.wireDevices(ctx); err != nil {
		return err
	}
	a.wireAppData()
	a.wireContactsSync(ctx)
	a.wireCalendarSync(ctx)
	a.wirePasskeys(ctx)
	a.wireAlerts()
	a.wireBridge(ctx)
	if err := a.wireSlots(ctx); err != nil {
		return err
	}
	a.wireAutofill(ctx)
	a.wireWork(ctx)
	a.startSignals(ctx)
	dev := agentDevices{m: a.Fleet, times: a.settle, slots: a.Slots, works: a.Works, policy: a.Apps, record: func(wk, kind string, data any) {
		_ = a.Traces.Add(context.WithoutCancel(ctx), wk, kind, data, nil)
	}}
	dev.sessions = a.Sessions
	dev.enter, dev.bundled = a.enterApp, bundledGuard{a.Services, a.GoogleAccounts, a.Fleet}
	dev.opening = a.openingApp
	dev.used, dev.updating = a.usedApps, a.Installs.Installing
	dev.mask, dev.drove = a.Surfaces.Secrets, a.drives.noteWork
	dev.starts = &a.starts
	if a.a11y != nil {
		dev.kept = a.a11y.kept
	}
	dev.agentData = func(ctx context.Context) bool { return a.Settings.Bool(ctx, "privacy.agentData") }
	if a.Signals != nil {
		dev.typed = a.Signals.Typed
		dev.visited = func(ctx context.Context, host string) {
			if w, ok := work.From(ctx); ok {
				a.Signals.Visits(ctx, w.ID, host)
			}
		}
	}
	if a.Network != nil {
		dev.ring = a.Network.Ring
	}
	dev.log = a.Log
	web := webcontent.New(dev.phone())
	dev.front = web.Front
	a.Agents.Devices = dev
	a.Surfaces.SignIn.SetPhone(signInPhone{dev})
	if a.Surfaces.Wallet != nil && a.Fleet != nil {
		a.Surfaces.Wallet.SetLauncher(walletLauncher{m: a.Fleet, opened: a.ownerOpened})
	}
	a.Agents.WebContent = leasedWeb{inner: web, dev: dev, asks: &a.browserAsks}
	a.Agents.Logs = leasedLogs{inner: agentLogs{m: dev.phone()}, dev: dev}
	live := applive.New(liveData{dev: dev}, applive.Options{})
	a.Agents.Live = live
	a.Agents.AppData = newAppData(live, true, func(ctx context.Context) bool { return a.Settings.Bool(ctx, "privacy.agentData") })
	a.Agents.SkillAppData = newAppData(live, false, nil)
	for _, d := range []agenttools.AppData{a.Agents.AppData, a.Agents.SkillAppData} {
		d.(*appData).secrets = a.Surfaces.Secrets
	}
	if err := a.wireAgent(ctx); err != nil {
		return err
	}
	a.wireSetup()
	a.startWorkspaces(ctx)
	a.startServices(ctx)
	a.startHousekeeping(ctx)
	return a.wireServerLate(ctx)
}
