package app

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/coldmem"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
)

// ownEvents are what the phone says because of Popcan's own work, also while nobody needs it.
var ownEvents = []string{deviceapi.EventPermissionsReconciled, deviceapi.EventNetUIDs, deviceapi.EventNetHelper}

func (a *App) keepCold(ctx context.Context) {
	if a.coolDown == nil || a.Fleet == nil {
		return
	}
	k := coldmem.New(coldmem.Options{
		Quiet: a.phoneQuiet, Calm: a.phoneCalm, Events: a.phoneSigns, Log: a.Log,
		Pass: func(ctx context.Context, more func() bool) (string, error) {
			if !coldmem.ThisHost().Fits() {
				return coldmem.Unsupported, nil
			}
			return a.coolDown(ctx, fleet.PhoneID, more)
		},
	})
	a.background(ctx, k.Run)
}

// phoneQuiet says that nothing Popcan knows of needs the phone right now, which is up. It asks nobody.
func (a *App) phoneQuiet(ctx context.Context) bool {
	if !a.Fleet.Ready() || a.Fleet.Streaming() || a.Fleet.Used(2*coldmem.Look) || a.phoneInUse() {
		return false
	}
	if a.Upkeep.Open(ctx) || a.Upkeep.Holding() {
		return false
	}
	d, err := a.Fleet.Seen(ctx)
	return err == nil && running(d) && d.Work == nil && d.Download == nil && d.Away == nil && !d.Replacing
}

func (a *App) phoneCalm(ctx context.Context) bool {
	return !a.Fleet.Elsewhere(ctx) && !a.phoneCalling(ctx)
}

func (a *App) phoneSigns(ctx context.Context) (<-chan struct{}, func(), error) {
	events, stop, err := a.Fleet.Subscribe(ctx)
	if err != nil {
		return nil, nil, err
	}
	signs := make(chan struct{})
	go func() {
		defer close(signs)
		for e := range events {
			if !slices.Contains(ownEvents, e.Name) {
				return
			}
		}
	}()
	return signs, stop, nil
}
