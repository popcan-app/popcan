package serverapps_test

import (
	"context"
	"fmt"
	"maps"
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
	at  map[string]map[int]serverapps.PackFiles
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

func (p *firstPacks) Base(_ context.Context, app string) (serverapps.PackFiles, bool) {
	k := p.kept
	k.mu.Lock()
	defer k.mu.Unlock()
	f, ok := k.at[app][k.now[app]]
	return f, ok
}

func (p *firstPacks) newest(app string) (serverapps.PackApp, bool) {
	for _, x := range p.apps {
		if x.App.Name == app {
			return x, true
		}
	}
	return serverapps.PackApp{}, false
}

// Merged joins file by file: one that both sides changed is a conflict.
func (p *firstPacks) Merged(ctx context.Context, app string) (serverapps.PackFiles, bool) {
	x, ok := p.newest(app)
	base, has := p.Base(ctx, app)
	mine, err := p.mine(ctx, app)
	if !ok || !has || err != nil {
		return serverapps.PackFiles{}, false
	}
	all := func(f serverapps.PackFiles) map[string]string {
		out := map[string]string{"": f.Compose}
		for name, b := range f.Own {
			out[name] = string(b)
		}
		return out
	}
	was, have, next := all(base), all(mine), all(serverapps.PackFiles{Compose: x.App.Compose, Own: x.App.Files})
	names := maps.Clone(was)
	maps.Copy(names, have)
	maps.Copy(names, next)
	out := serverapps.PackFiles{Own: map[string][]byte{}}
	for name := range names {
		a, hadA := was[name]
		b, hadB := have[name]
		c, hadC := next[name]
		text, there := c, hadC
		if a == c && hadA == hadC {
			text, there = b, hadB
		} else if (a != b || hadA != hadB) && (b != c || hadB != hadC) {
			return serverapps.PackFiles{}, false
		}
		if name == "" {
			out.Compose = text
		} else if there {
			out.Own[name] = []byte(text)
		}
	}
	return out, true
}

func (p *firstPacks) mine(ctx context.Context, app string) (serverapps.PackFiles, error) {
	row, err := p.store.Q.ServerAppGet(ctx, app)
	if err != nil {
		return serverapps.PackFiles{}, err
	}
	plan, err := p.store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: app, Hash: row.Plan})
	if err != nil {
		return serverapps.PackFiles{}, err
	}
	f, err := p.files.Get(ctx, app, plan.Tree)
	out := serverapps.PackFiles{Compose: f.Compose, Own: map[string][]byte{}}
	for name := range f.Own {
		b, err := p.files.Data(ctx, app, plan.Tree, name)
		if err != nil {
			return out, err
		}
		out.Own[name] = b
	}
	return out, err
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
		k.at, k.now = map[string]map[int]serverapps.PackFiles{}, map[string]int{}
	}
	if _, ok := k.at[app][version]; !ok {
		// Popcan may have a newer version since the owner said yes. What runs is the file of this one then.
		f, err := p.mine(ctx, app)
		if x, ok := p.newest(app); ok && x.Version == version {
			f, err = serverapps.PackFiles{Compose: x.App.Compose, Own: x.App.Files}, nil
		}
		if err != nil {
			return fmt.Errorf("the file of version %d of a pack was not kept: %w", version, err)
		}
		if k.at[app] == nil {
			k.at[app] = map[int]serverapps.PackFiles{}
		}
		k.at[app][version] = f
	}
	k.now[app] = version
	return nil
}
