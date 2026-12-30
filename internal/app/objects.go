package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectsapi"
	"github.com/popcan-app/popcan/internal/shell"
)

// wireObjects joins storages, buckets and moves. The parts are put in here once they are built.
func (a *App) wireObjects() {
	objectsapi.Register(a.API, objects.Services{}, a.serverAppsOn, a.recentOwner)
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) {
		s.Storage = objects.Built && a.serverAppsOn(ctx)
	}))
}
