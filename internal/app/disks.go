package app

import (
	"os"

	"github.com/popcan-app/popcan/internal/disks"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func (a *App) wireDisks() {
	a.Disks = disks.New(disks.Options{
		Store: a.Store, Log: a.Log,
		Here:     func() *wire.Disks { return disks.Read(os.ReadFile) },
		TellHere: func(w wire.DiskWish) error { return helper.WishDisks(wishesDir(a.Config), w) },
	})
	disks.Register(a.API, a.Disks, a.recentOwner)
}
