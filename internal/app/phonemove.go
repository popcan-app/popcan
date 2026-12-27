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
	a.machines.crossed = make(chan struct{}, 1)
	by := a.machines.carry
	if by == nil {
		by = a.carrier()
	}
	m := fleet.NewMover(fleet.MoverOptions{
		Fleet: a.Fleet, Store: a.Store, Ground: a.machines.service, Carry: by, Swaps: phoneSwaps{a}, On: a.machinesOn, Now: time.Now, Log: a.Log,
		LineSpeed: a.machines.service.LineSpeed, Highest: a.machines.service.PhoneHighest, Trial: a.machines.trial,
		Moved: func(_ context.Context, crossed bool) {
			if ap := a.netApply.Load(); ap != nil {
				ap.Kick()
			}
			if crossed {
				select {
				case a.machines.crossed <- struct{}{}:
				default:
				}
			}
		},
	})
	if err := m.Hold(ctx); err != nil {
		return err
	}
	machines.RegisterMoves(a.API, m, a.machinesOn, a.recentOwner)
	a.machines.move = m
	a.wireMain()
	return nil
}

func (a *App) compileCrossed(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.machines.crossed:
			a.compileApps(ctx)
		}
	}
}

// compileApps is done once after a change of the processor. What it misses the nightly upkeep makes up for.
func (a *App) compileApps(ctx context.Context) {
	if a.Fleet.Off(ctx) {
		return
	}
	if err := a.Fleet.WaitReady(ctx, movedUp); err != nil {
		a.Log.Warn("the apps of the phone are not compiled for its new processor yet", "error", err)
		return
	}
	if err := a.Fleet.Do(ctx, func(c *deviceapi.Client) error { return c.Dexopt(ctx) }); err != nil {
		a.Log.Warn("the apps of the phone are not compiled for its new processor yet", "error", err)
	}
}
