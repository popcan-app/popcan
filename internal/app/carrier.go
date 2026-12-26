package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

// carrier copies the data of an app or of the phone between two machines. Without one a move fails as not built.
func (a *App) carrier() carry.Opener {
	if a.machines.service == nil {
		return nil
	}
	return a.machines.service.Carrier(func(ctx context.Context) (run.Runtime, error) {
		if a.serverSide.ground == nil {
			return nil, serverapps.ErrUnavailable
		}
		return a.serverSide.ground.runtimes.Apps(ctx, "")
	})
}
