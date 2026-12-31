package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/serverapps"
)

// packApps is for the server apps, which are there before the packs are.
type packApps struct{ a *App }

func (p packApps) Apps(ctx context.Context) []serverapps.PackApp {
	if s := p.a.packs.Load(); s != nil {
		return s.Apps(ctx)
	}
	return nil
}

func (p packApps) Base(ctx context.Context, app string) (serverapps.PackFiles, bool) {
	if s := p.a.packs.Load(); s != nil {
		return s.Base(ctx, app)
	}
	return serverapps.PackFiles{}, false
}

func (p packApps) Merged(ctx context.Context, app string) (serverapps.PackFiles, bool) {
	if s := p.a.packs.Load(); s != nil {
		return s.Merged(ctx, app)
	}
	return serverapps.PackFiles{}, false
}

func (p packApps) Updated(ctx context.Context, app string, version int) error {
	if s := p.a.packs.Load(); s != nil {
		return s.Updated(ctx, app, version)
	}
	return nil
}
