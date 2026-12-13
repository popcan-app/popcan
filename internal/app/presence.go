package app

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/extras"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

// presence keeps device_packages, the apps installed on each device, and has the skills
// recompute their state (active, paused, held) after every change (DECISIONS 129).
type presence struct {
	a   *App
	q   *db.Queries
	sk  *skills.Service
	now func() time.Time
	mu  sync.Mutex
}

func (p *presence) list(ctx context.Context, device string) ([]deviceapi.Package, deviceapi.SignatureState, error) {
	var ps []deviceapi.Package
	var sig deviceapi.SignatureState
	err := p.a.Fleet.Do(ctx, device, func(c *deviceapi.Client) error {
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

// refresh lists every package of device and records it; a device that cannot be reached keeps its last list.
func (p *presence) refresh(ctx context.Context, device string) {
	ps, sig, err := p.list(ctx, device)
	if err != nil || len(ps) == 0 {
		return
	}
	p.record(ctx, device, ps, sig)
}

func (p *presence) record(ctx context.Context, device string, ps []deviceapi.Package, sig deviceapi.SignatureState) {
	p.mu.Lock()
	at := p.now().UnixNano()
	for _, pk := range ps {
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
		_ = p.q.PutDevicePackage(ctx, db.PutDevicePackageParams{Device: device, Package: pk.Package, Signers: string(list), Enabled: enabled, SeenAt: at})
	}
	_ = p.q.PruneDevicePackages(ctx, db.PruneDevicePackagesParams{Device: device, SeenAt: at})
	p.mu.Unlock()
	p.reconcile(ctx)
}

func (p *presence) removed(ctx context.Context, device, pkg string) {
	p.mu.Lock()
	_ = p.q.DeleteDevicePackage(ctx, db.DeleteDevicePackageParams{Device: device, Package: pkg})
	p.mu.Unlock()
	p.refresh(ctx, device)
	p.reconcile(ctx)
}

func (p *presence) forget(ctx context.Context, device string) {
	p.mu.Lock()
	_ = p.q.DeleteDevicePackages(ctx, device)
	p.mu.Unlock()
	p.reconcile(ctx)
}

func (p *presence) reconcile(ctx context.Context) {
	if err := p.sk.Reconcile(ctx); err != nil && p.a.Log != nil {
		p.a.Log.Warn("skills presence reconcile failed")
	}
}

// event handles the device events that may change what is installed.
func (p *presence) event(ctx context.Context, device string, ev deviceapi.Event) {
	switch ev.Name {
	case "packages.installed", "packages.removed", "packages.added", deviceapi.EventDeviceReady:
		p.refresh(ctx, device)
	}
}

// refreshAll lists every connected device; the app updates pass calls it every 6 hours.
func (p *presence) refreshAll(ctx context.Context) {
	list, err := p.a.Fleet.List(ctx)
	if err != nil {
		return
	}
	for _, d := range list {
		if d.Connected {
			p.refresh(ctx, d.ID)
		}
	}
}
