package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/capacity"
)

// hostProbe tells what the host has; tests put a fixed host here.
var hostProbe capacity.Probe = capacity.OS{}

// wireCapacity decides how many jobs run at once from the host, its pressure and the owner's choice (DECISIONS 196).
func (a *App) wireCapacity(ctx context.Context) {
	a.Capacity = capacity.New(capacity.Options{Probe: hostProbe, Phone: a.phoneMiB})
	a.Capacity.Set(a.Settings.Get(ctx, capacity.Setting))
	a.Settings.Subscribe(func(key, value string) {
		if key == capacity.Setting {
			a.Capacity.Set(value)
		}
	})
	capacity.Register(a.API, a.Capacity)
	a.background(ctx, a.Capacity.Run)
}

func (a *App) phoneMiB(ctx context.Context) int {
	if a.Fleet == nil {
		return 0
	}
	d, err := a.Fleet.Get(ctx)
	if err != nil {
		return 0
	}
	return d.Resources.MemoryMiB
}
