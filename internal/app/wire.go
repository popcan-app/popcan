package app

import "context"

func (a *App) wire(ctx context.Context) error {
	return a.wireSurfaces(ctx)
}
