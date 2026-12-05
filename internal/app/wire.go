package app

import "context"

func (a *App) wire(ctx context.Context) error {
	if err := a.wireSurfaces(ctx); err != nil {
		return err
	}
	return a.wireDevices(ctx)
}
