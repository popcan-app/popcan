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
	return a.wireSlots(ctx)
}
