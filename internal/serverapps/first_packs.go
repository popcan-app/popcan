package serverapps

import (
	"context"
	"fmt"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

// firstSource is the name of the source the packs of the binary are from.
const firstSource = "community"

// FirstPacks are the packs that came with Popcan, for a server that reads no source. It keeps the files of the versions that
// ran, so that a new Popcan knows what the owner changed.
type FirstPacks struct {
	store *store.Store
	files Files
	apps  []PackApp
}

var _ Packs = (*FirstPacks)(nil)

func NewFirstPacks(s *store.Store, files Files, apps []shelf.Packed) *FirstPacks {
	out := &FirstPacks{store: s, files: files}
	for _, x := range apps {
		out.apps = append(out.apps, PackApp{Pack: x.App.Name, Source: firstSource, SourceName: "Community", Version: x.Version, App: x.App, Test: x.Test, Trusted: true})
	}
	return out
}

func (p *FirstPacks) Apps(context.Context) []PackApp { return p.apps }

func (p *FirstPacks) Base(ctx context.Context, app string) (string, bool) {
	base, err := p.store.Q.ServerAppBase(ctx, app)
	return base, err == nil
}

func (p *FirstPacks) newest(app string) (PackApp, bool) {
	for _, x := range p.apps {
		if x.App.Name == app {
			return x, true
		}
	}
	return PackApp{}, false
}

func (p *FirstPacks) Merged(ctx context.Context, app string) (string, bool) {
	x, ok := p.newest(app)
	base, has := p.Base(ctx, app)
	if !ok || !has {
		return "", false
	}
	mine, err := p.mine(ctx, app)
	switch {
	case err != nil:
		return "", false
	case mine == base, mine == x.App.Compose:
		return x.App.Compose, true
	case x.App.Compose == base:
		return mine, true
	}
	return "", false
}

func (p *FirstPacks) mine(ctx context.Context, app string) (string, error) {
	row, err := p.store.Q.ServerAppGet(ctx, app)
	if err != nil {
		return "", err
	}
	plan, err := p.store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: app, Hash: row.Plan})
	if err != nil {
		return "", err
	}
	f, err := p.files.Get(ctx, app, plan.Tree)
	return f.Compose, err
}

func (p *FirstPacks) Updated(ctx context.Context, app string, version int) error {
	if version == 0 {
		return p.store.Q.ServerAppBasesForget(ctx, app)
	}
	at := db.ServerAppBaseAtParams{App: app, Version: int64(version)}
	if _, err := found(p.store.Q.ServerAppBaseAt(ctx, at)); err != nil {
		// Popcan may have a newer version since the owner said yes. What runs is the file of this one then.
		text, err := p.mine(ctx, app)
		if x, ok := p.newest(app); ok && x.Version == version {
			text, err = x.App.Compose, nil
		}
		if err != nil {
			return fmt.Errorf("serverapps: the file of version %d of a pack was not kept: %w", version, err)
		}
		if err := p.store.Q.ServerAppBasePut(ctx, db.ServerAppBasePutParams{App: app, Version: int64(version), Compose: text}); err != nil {
			return err
		}
	}
	return p.store.Q.ServerAppBaseNow(ctx, db.ServerAppBaseNowParams{App: app, Version: int64(version)})
}
