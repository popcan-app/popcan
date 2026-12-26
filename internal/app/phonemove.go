package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
)

func (a *App) wirePhoneMove(ctx context.Context) {
	m := fleet.NewMover(fleet.MoverOptions{
		Fleet: a.Fleet, Store: a.Store, Ground: a.machines.service, Carry: a.carrier(), On: a.machinesOn, Now: time.Now, Log: a.Log,
	})
	machines.RegisterMoves(a.API, m, a.machinesOn, a.recentOwner)
	a.background(ctx, m.Run)
}
