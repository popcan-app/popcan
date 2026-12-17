package app

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/extras"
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

func (p *presence) list(ctx context.Context) ([]deviceapi.Package, deviceapi.SignatureState, error) {
	var ps []deviceapi.Package
	var sig deviceapi.SignatureState
	err := p.a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		if ps, err = c.Packages(ctx, false); err != nil {
			return err
		}
		if c.Hello().Has(deviceapi.FeatureSignatures) && slices.ContainsFunc(ps, func(pk deviceapi.Package) bool { return extras.Spoofs(pk.Package) }) {
			sig, err = c.Signatures(ctx)
		}
		return err
	})
	return ps, sig, err
}

func (p *presence) refresh(ctx context.Context) {
	p.looking.Lock()
	defer p.looking.Unlock()
	ps, sig, err := p.list(ctx)
	if err != nil || len(ps) == 0 {
		return
	}
	p.record(ctx, ps, sig)
}

func (p *presence) record(ctx context.Context, ps []deviceapi.Package, sig deviceapi.SignatureState) {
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
		g, ok := sig.Find(pk.Package)
		signers := extras.Signers(pk.Package, pk.Signers, ok && g.Granted && sig.Active)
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
	case "packages.installed", "packages.removed", "packages.added", deviceapi.EventDeviceReady:
		p.refresh(ctx)
		if p.a.Workspaces != nil {
			_ = p.a.Workspaces.Refresh(ctx)
		}
	}
}
