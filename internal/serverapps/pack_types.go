package serverapps

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

// PackApp is the server app of a pack.
type PackApp struct {
	Pack, Source, SourceName string
	Version                  int
	App                      shelf.App
	Test                     shelf.Test
	// Trusted is a pack Popcan checked. Only such an app has the mark, and only such a one updates by itself.
	Trusted bool
	// More says that the version changes something beside the server app, so it never comes by itself.
	More bool
	// Beside says that the pack has more than the server app and is not added yet: installing the app alone would lose that.
	Beside bool
	// SeenAt is when this server saw the version first, 0 for one that came with Popcan.
	SeenAt int64
}

// PackFiles is the compose file of a pack and what lies beside it, by the names below files/.
type PackFiles struct {
	Compose string
	Own     map[string][]byte
}

func (f PackFiles) is(o ServerAppFiles) bool {
	if f.Compose != o.Compose {
		return false
	}
	for name, b := range f.Own {
		if x, ok := o.Own[name]; !ok || x.Sum != packfile.OwnFile(b).Sum {
			return false
		}
	}
	return true
}

func (p PackApp) files() PackFiles { return PackFiles{p.App.Compose, p.App.Files} }

// OwnOf are the files of a pack as an app keeps them. One it has already stays as it is kept.
func OwnOf(files map[string][]byte, have map[string]OwnFile) map[string]OwnFile {
	out := make(map[string]OwnFile, len(files))
	for name, b := range files {
		x := newOwn(b, packfile.OwnFile(b).Run)
		if is, ok := have[name]; ok && is.Sum == x.Sum {
			x = is
		}
		out[name] = x
	}
	return out
}

// Packs are asked often and answer from memory. An app has the name of its pack.
type Packs interface {
	// Apps are the newest of each, installed or not, one for each name. An installed app stays in it when its source is gone.
	Apps(ctx context.Context) []PackApp
	// Base are the untouched files of the installed version.
	Base(ctx context.Context, app string) (f PackFiles, ok bool)
	// Merged is the new file with the owner's edits, and all files beside it; not ok on a conflict.
	Merged(ctx context.Context, app string) (f PackFiles, ok bool)
	// Updated says which version runs now. It is called again with the same one, with an earlier one after going back, and with
	// 0 for an app that is gone or has a file of its own.
	Updated(ctx context.Context, app string, version int) error
}

const CodePack = "pack"

// ErrPack is an app whose pack brings more than the app.
var ErrPack = errors.New("serverapps: this pack brings more than its app, so it is added as a whole on the page of the pack")

// ErrNotAlone is an app Popcan cannot set up without an agent.
var ErrNotAlone = errors.New("serverapps: this app cannot be set up without an agent")

// BeginPack sets the app of a pack up and never calls a model, also when something fails. The plan it answers waits for the
// owner's yes, as that of BeginSetup does.
func (m *Manager) BeginPack(ctx context.Context, app string, by By) (ServerAppSetup, error) {
	if !by.Owner {
		return ServerAppSetup{}, ErrYes
	}
	if _, ok := m.packOf(ctx, app); !ok {
		return ServerAppSetup{}, ErrNotFound
	}
	return m.beginSetup(ctx, app, ServerAppSetupStart{}, true)
}
