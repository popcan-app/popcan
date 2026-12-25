package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/machines"
)

// machineSide is the machines beside this one. A service that is nil is off, whatever the setting says.
type machineSide struct {
	service machines.Service
}

func (a *App) wireMachines() {
	on := func(ctx context.Context) bool { return a.Settings.Get(ctx, machines.Setting) == "true" }
	machines.Register(a.API, a.machines.service, on, a.recentOwner)
}
