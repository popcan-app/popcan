package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/webcontent"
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
	a.wireBridge(ctx)
	if err := a.wireSlots(ctx); err != nil {
		return err
	}
	a.wireWork(ctx)
	dev := agentDevices{m: a.Fleet, slots: a.Slots, works: a.Works, policy: a.Apps, record: func(wk, kind string, data any) {
		_ = a.Traces.Add(context.WithoutCancel(ctx), wk, kind, data, nil)
	}}
	a.Agents.Devices = dev
	if a.Surfaces.Wallet != nil && a.Fleet != nil {
		a.Surfaces.Wallet.SetLauncher(walletLauncher{m: a.Fleet})
	}
	a.Agents.WebContent = leasedWeb{inner: webcontent.New(a.Fleet), dev: dev}
	a.Agents.Logs = leasedLogs{inner: agentLogs{m: a.Fleet}, dev: dev}
	if err := a.wireAgent(ctx); err != nil {
		return err
	}
	return a.wireServerLate(ctx)
}
