package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/capacity"
)

const phoneReadWait = 2 * time.Second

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
	m := a.phoneOf.Load()
	if m == nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, phoneReadWait)
	defer cancel()
	return m.MemoryMiB(ctx)
}
