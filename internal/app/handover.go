package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/handover"
	"github.com/popcan-app/popcan/internal/machines/role"
)

func (a *App) wireMain() {
	m := handover.New(handover.Options{
		Store: a.Store, Ground: a.machines.service, Data: a.Config.DataDir, Dir: machineDir(a.Config), Restart: a.restart, On: a.machinesOn, Now: time.Now, Log: a.Log,
	})
	a.machines.main = m
	machines.RegisterMain(a.API, m, a.machines.service, a.machinesOn, a.recentOwner)
}

// Aside runs a server that is not the main one and opens no database. It answers false on one that is, without doing
// anything. A role that cannot be read ends the server: it might be another one's.
func Aside(_ context.Context, cfg config.Config, _ *slog.Logger) (bool, error) {
	r, err := role.Read(machineDir(cfg))
	if err != nil {
		return true, err
	}
	if r.Orders() {
		return false, nil
	}
	return true, fmt.Errorf("this server has the role %q: %w", r.State, machines.ErrNotBuilt)
}
