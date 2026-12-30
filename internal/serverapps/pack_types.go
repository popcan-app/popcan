package serverapps

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

type PackApp struct {
	Pack, Source, SourceName string
	Version                  int
	App                      shelf.App
	Test                     shelf.Test
	Trusted                  bool
	SeenAt                   int64
}

type Packs interface {
	// Apps are the newest of each, installed or not.
	Apps(ctx context.Context) []PackApp
	// Base is the untouched file of the installed version.
	Base(ctx context.Context, app string) (compose string, ok bool)
	// Merged is the new file with the owner's edits; not ok on a conflict.
	Merged(ctx context.Context, app string) (compose string, ok bool)
	Updated(ctx context.Context, app string, version int) error
}

func (m *Manager) BeginPack(ctx context.Context, app string, by By) (ServerAppSetup, error) {
	return ServerAppSetup{}, errors.ErrUnsupported
}
