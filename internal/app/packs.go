package app

import (
	"path/filepath"
	"time"

	"github.com/popcan-app/popcan/internal/packs"
	packsources "github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/secrets/stash"
)

func (a *App) wirePacks() {
	from := packsources.New(packsources.Options{
		Store: a.Store, Secrets: stash.New(a.Surfaces.Stash), Folder: filepath.Join(a.Config.DataDir, "packs"),
		Version: Version, Log: a.Log, Now: time.Now,
	})
	packs.Register(a.API, packs.Unbuilt, from, nil)
	a.packSources = from
}
