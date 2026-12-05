package app

import "context"

func (a *App) wire(ctx context.Context) error {
	if err := a.wireSurfaces(ctx); err != nil {
		return err
	}
	if err := a.wireDevices(ctx); err != nil {
		return err
	}
	a.wireBridge(ctx)
	if err := a.wireSlots(ctx); err != nil {
		return err
	}
	a.Agents.Devices = agentDevices{m: a.Fleet, slots: a.Slots}
	return a.wireAgent(ctx)
}
