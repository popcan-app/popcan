package serverapps_test

import (
	"context"
	"fmt"
	"sync"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

// firstSource is the name of the source the packs of the binary are from.
const firstSource = "community"

// keptFiles are the files of the versions that ran, by app. They outlive a restart.
type keptFiles struct {
	mu  sync.Mutex
	at  map[string]map[int]string
	now map[string]int
}

// firstPacks are the packs that came with Popcan, for a server without the sources of packs.
type firstPacks struct {
	kept  *keptFiles
	store *store.Store
	files serverapps.Files
	apps  []serverapps.PackApp
}

var _ serverapps.Packs = (*firstPacks)(nil)

func newFirstPacks(r *rig, apps []shelf.Packed) *firstPacks {
	out := &firstPacks{store: r.st, files: r.files, kept: &r.kept}
	for _, x := range apps {
		out.apps = append(out.apps, serverapps.PackApp{Pack: x.App.Name, Source: firstSource, SourceName: "Community", Version: x.Version, App: x.App, Test: x.Test, Trusted: true})
	}
	return out
}

func (p *firstPacks) Apps(context.Context) []serverapps.PackApp { return p.apps }

func (p *firstPacks) Base(_ context.Context, app string) (string, bool) {
	k := p.kept
	k.mu.Lock()
	defer k.mu.Unlock()
	text, ok := k.at[app][k.now[app]]
	return text, ok
}

func (p *firstPacks) newest(app string) (serverapps.PackApp, bool) {
	for _, x := range p.apps {
		if x.App.Name == app {
			return x, true
		}
	}
	return serverapps.PackApp{}, false
}

func (p *firstPacks) Merged(ctx context.Context, app string) (string, bool) {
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

func (p *firstPacks) mine(ctx context.Context, app string) (string, error) {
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

func (p *firstPacks) Updated(ctx context.Context, app string, version int) error {
	k := p.kept
	k.mu.Lock()
	defer k.mu.Unlock()
	if version == 0 {
		delete(k.at, app)
		delete(k.now, app)
		return nil
	}
	if k.at == nil {
		k.at, k.now = map[string]map[int]string{}, map[string]int{}
	}
	if _, ok := k.at[app][version]; !ok {
		// Popcan may have a newer version since the owner said yes. What runs is the file of this one then.
		text, err := p.mine(ctx, app)
		if x, ok := p.newest(app); ok && x.Version == version {
			text, err = x.App.Compose, nil
		}
		if err != nil {
			return fmt.Errorf("the file of version %d of a pack was not kept: %w", version, err)
		}
		if k.at[app] == nil {
			k.at[app] = map[int]string{}
		}
		k.at[app][version] = text
	}
	k.now[app] = version
	return nil
}
