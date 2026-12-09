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
	a.Agents.Devices = agentDevices{m: a.Fleet, slots: a.Slots, policy: a.Apps}
	if a.Surfaces.Wallet != nil && a.Fleet != nil {
		a.Surfaces.Wallet.SetLauncher(walletLauncher{m: a.Fleet})
	}
	a.Agents.WebContent = webcontent.New(a.Fleet)
	a.Agents.Logs = agentLogs{m: a.Fleet}
	if err := a.wireAgent(ctx); err != nil {
		return err
	}
	return a.wireServerLate(ctx)
}
