package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
)

// movedUp is how long the phone may take to be there after a move before its apps are compiled anew.
const movedUp = 10 * time.Minute

// wirePhoneMove comes before the phone is started: a move that was cut off after it stopped the phone holds it.
func (a *App) wirePhoneMove(ctx context.Context) error {
	m := fleet.NewMover(fleet.MoverOptions{
		Fleet: a.Fleet, Store: a.Store, Ground: a.machines.service, Carry: a.carrier(), Swaps: phoneSwaps{a}, On: a.machinesOn, Now: time.Now, Log: a.Log,
		Moved: func(ctx context.Context, crossed bool) { a.phoneMoved(ctx, crossed) },
	})
	if err := m.Hold(ctx); err != nil {
		return err
	}
	machines.RegisterMoves(a.API, m, a.machinesOn, a.recentOwner)
	a.background(ctx, m.Run)
	return nil
}

func (a *App) phoneMoved(ctx context.Context, crossed bool) {
	if ap := a.netApply.Load(); ap != nil {
		ap.Kick()
	}
	if !crossed || a.Fleet.Off(ctx) {
		return
	}
	// What this misses the nightly upkeep makes up for.
	if err := a.Fleet.WaitReady(ctx, movedUp); err != nil {
		a.Log.Warn("the apps of the phone are not compiled for its new processor yet", "error", err)
		return
	}
	if err := a.Fleet.Do(ctx, func(c *deviceapi.Client) error { return c.Dexopt(ctx) }); err != nil {
		a.Log.Warn("the apps of the phone are not compiled for its new processor yet", "error", err)
	}
}
