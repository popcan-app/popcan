package app

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

type presence struct {
	a   *App
	q   *db.Queries
	sk  *skills.Service
	now func() time.Time
	mu  sync.Mutex
	// looking keeps an older answer of the phone from being recorded after a newer one.
	looking sync.Mutex
}

func (p *presence) list(ctx context.Context) ([]deviceapi.Package, error) {
	var ps []deviceapi.Package
	err := p.a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		ps, err = c.Packages(ctx, false)
		return err
	})
	return ps, err
}

func (p *presence) refresh(ctx context.Context) {
	p.looking.Lock()
	defer p.looking.Unlock()
	ps, err := p.list(ctx)
	if err != nil || len(ps) == 0 {
		return
	}
	p.record(ctx, ps)
	p.a.keepFrozen(ctx)
}

// keepFrozen forgets the frozen apps that were removed.
func (a *App) keepFrozen(ctx context.Context) {
	if a.Slots == nil || !a.Slots.Resting() {
		return
	}
	var ps []deviceapi.Package
	err := a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		ps, err = c.AllPackages(ctx, false)
		return err
	})
	if err == nil && len(ps) > 0 {
		a.Slots.Keep(onPhone(ps))
	}
}

// onPhone answers from the apps of every profile. A copy counts as there on a phone that tells none.
func onPhone(ps []deviceapi.Package) func(pkg string, user int) bool {
	users, tells := make(map[string][]int, len(ps)), false
	for _, p := range ps {
		users[p.Package] = p.Users
		tells = tells || p.Users != nil
	}
	return func(pkg string, user int) bool {
		in, ok := users[pkg]
		return ok && (in == nil || slices.Contains(in, user)) || !tells && user > 0
	}
}

func (p *presence) record(ctx context.Context, ps []deviceapi.Package) {
	type update struct {
		pk   deviceapi.Package
		name string
		code int64
	}
	var updated []update
	p.mu.Lock()
	at := p.now().UnixNano()
	for _, pk := range ps {
		if was, err := p.q.DevicePackageVersion(ctx, db.DevicePackageVersionParams{Device: fleet.PhoneID, Package: pk.Package}); err == nil && was.VersionCode != 0 && was.VersionCode != pk.VersionCode {
			updated = append(updated, update{pk, was.VersionName, was.VersionCode})
		}
		signers := pk.Signers
		if signers == nil {
			signers = []string{}
		}
		list, _ := json.Marshal(signers)
		enabled := int64(0)
		if pk.Enabled {
			enabled = 1
		}
		_ = p.q.PutDevicePackage(ctx, db.PutDevicePackageParams{Device: fleet.PhoneID, Package: pk.Package, Signers: string(list), Enabled: enabled, SeenAt: at, VersionCode: pk.VersionCode, VersionName: pk.VersionName})
	}
	_ = p.q.PruneDevicePackages(ctx, db.PruneDevicePackagesParams{Device: fleet.PhoneID, SeenAt: at})
	p.mu.Unlock()
	for _, u := range updated {
		p.a.hookUpdated(ctx, u.pk, u.name, u.code)
	}
	p.reconcile(ctx)
}

func (p *presence) removed(ctx context.Context, pkg string) {
	p.mu.Lock()
	_ = p.q.DeleteDevicePackage(ctx, db.DeleteDevicePackageParams{Device: fleet.PhoneID, Package: pkg})
	p.mu.Unlock()
	p.refresh(ctx)
	p.reconcile(ctx)
}

func (p *presence) reconcile(ctx context.Context) {
	if err := p.sk.Reconcile(ctx); err != nil && p.a.Log != nil {
		p.a.Log.Warn("skills presence reconcile failed")
	}
}

func (p *presence) event(ctx context.Context, ev deviceapi.Event) {
	switch ev.Name {
	case "packages.installed", "packages.removed", "packages.added", deviceapi.EventServicesChanged, deviceapi.EventDeviceReady:
		p.refresh(ctx)
		if p.a.Workspaces != nil {
			_ = p.a.Workspaces.Refresh(ctx)
		}
	}
}
