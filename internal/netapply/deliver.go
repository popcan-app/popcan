package netapply

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
)

type listsResult int

const (
	listsPushed listsResult = iota
	listsMissing
	listsRefused
)

type sidecarAt struct {
	c  netplan.Client
	st netplan.State
}

type uploads struct {
	t       sidecarAt
	s       netplan.Sidecar
	pending []netplan.BlocklistRef
	warn    []string
	fp      string
	force   uint64
	applied uint64
	err     error
}

func (a *Applier) Apply(ctx context.Context, id string) error {
	d := a.dev(id)
	d.mu.Lock()
	defer d.mu.Unlock()
	skip := true
	up, err := func() (*uploads, error) {
		select {
		case a.sem <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		defer func() { <-a.sem }()
		fd, ok := a.fleetDevice(ctx, id)
		if !ok {
			return nil, ErrNotConnected
		}
		features := fd.Features
		if !fd.Connected {
			d.dmu.Lock()
			features = d.early
			d.dmu.Unlock()
			if features == nil {
				return nil, ErrNotConnected
			}
		}
		skip = false
		return a.apply(ctx, id, features, d)
	}()
	if skip {
		return err
	}
	if up != nil {
		err = a.upload(ctx, id, d, up, err)
	}
	d.dmu.Lock()
	if err != nil {
		d.failures++
		d.retryAt = a.o.Now().Add(min(RetryMax, time.Second<<min(d.failures, 5)))
	} else {
		d.failures, d.retryAt = 0, time.Time{}
	}
	d.dmu.Unlock()
	if err != nil {
		a.o.Log.Warn("network plan not applied", "device", id, "code", ErrorCode(err))
	}
	return err
}

func (a *Applier) apply(ctx context.Context, id string, features []string, d *device) (*uploads, error) {
	n := a.o.Network
	rec, err := n.NetRecord(ctx, id)
	if err != nil {
		return nil, err
	}
	fail := func(err error) error {
		_ = n.SetApplyResult(ctx, id, rec.Applied, ErrorCode(err), rec.Warnings)
		return err
	}
	if !has(features, "net") {
		return nil, fail(&stepError{code: "unsupported"})
	}
	d.dmu.Lock()
	loaded, force := d.loaded, d.force
	d.dmu.Unlock()
	var loadErr error
	if !loaded {
		loadErr = step("net.uids", a.load(ctx, id, features, d))
	}
	base, err := a.policy(ctx, id, d)
	if err != nil {
		return nil, fail(cmp.Or(loadErr, err))
	}
	base.Features.PendingChoices = has(features, "pendingChoices")
	in, soft, hard := a.input(ctx, base, d, rec.Token, features, false)
	var plan netplan.Plan
	err = cmp.Or(loadErr, hard, soft)
	if err == nil {
		plan, err = compile(in)
	}
	if err != nil {
		if p, perr := compile(base); perr == nil && (len(base.UIDs) > 0 || (loadErr == nil && p.Stored)) {
			_ = a.tighten(ctx, id, p)
		}
		if t, rerr := a.reach(ctx, id); rerr == nil {
			a.fallback(ctx, id, t, in, held{
				full:      hard == nil,
				guardOK:   hard == nil && !errors.Is(soft, ErrNoGuard),
				uidsKnown: len(base.UIDs) > 0 || loadErr == nil,
				gen:       rec.Generation + 1,
			})
		}
		return nil, fail(err)
	}
	fp := fingerprint(plan)
	d.dmu.Lock()
	same := fp == d.fp && rec.Error == "" && len(d.down) == 0
	av := d.available
	d.dmu.Unlock()
	if same {
		return nil, nil
	}
	tightened := a.tighten(ctx, id, plan)
	t, err := a.reach(ctx, id)
	if err != nil {
		return nil, fail(err)
	}
	pending := keepLists(t.st, &plan.Sidecar)
	if err := a.put(ctx, id, t, &plan.Sidecar, rec.Generation+1); err != nil {
		a.fallback(ctx, id, t, in, held{guardOK: true, uidsKnown: true, gen: rec.Generation + 1})
		return nil, fail(err)
	}
	t.st.Generation = plan.Sidecar.Generation
	if tightened == nil {
		tightened = a.callDevice(ctx, id, features, d, plan)
	}
	up := &uploads{t: t, s: plan.Sidecar, pending: pending, warn: warnings(features, av, plan), fp: fp, force: force, applied: plan.Sidecar.Generation}
	if tightened != nil {
		d.dmu.Lock()
		d.loaded = false
		d.dmu.Unlock()
		up.err, up.applied = tightened, rec.Applied
	}
	result := listsPushed
	if len(pending) > 0 {
		result = listsMissing
	}
	err = a.finish(ctx, id, d, up, result)
	if len(pending) == 0 {
		return nil, err
	}
	return up, err
}

func (a *Applier) finish(ctx context.Context, id string, d *device, up *uploads, result listsResult) error {
	warn := slices.Clone(up.warn)
	if result != listsPushed {
		warn = append(warn, WarnBlocklist)
	}
	if up.err != nil {
		_ = a.o.Network.SetApplyResult(ctx, id, up.applied, ErrorCode(up.err), warn)
		return up.err
	}
	down := d.listenerDown()
	if down == nil && result == listsRefused {
		down = &stepError{code: "blocklist"}
	}
	if err := a.o.Network.SetApplyResult(ctx, id, up.s.Generation, ErrorCode(down), warn); err != nil {
		return err
	}
	if down != nil {
		return down
	}
	d.dmu.Lock()
	if d.force == up.force && result == listsPushed {
		d.fp = up.fp
	}
	d.dmu.Unlock()
	return nil
}

func (a *Applier) reach(ctx context.Context, id string) (sidecarAt, error) {
	c, err := a.sidecar(ctx, id)
	if err != nil {
		return sidecarAt{}, ErrNoSidecar
	}
	st, err := c.NetState(ctx)
	if err != nil {
		return sidecarAt{}, step("sidecar-state", err)
	}
	return sidecarAt{c: c, st: st}, nil
}

func (a *Applier) put(ctx context.Context, id string, t sidecarAt, s *netplan.Sidecar, gen uint64) error {
	gen = max(gen, t.st.Generation+1)
	var err error
	for range 2 {
		if err := a.o.Network.SetGeneration(ctx, id, gen); err != nil {
			return err
		}
		s.Generation = gen
		_, err = t.c.PutNet(ctx, *s)
		if !errors.Is(err, netplan.ErrStale) {
			break
		}
		if st, serr := t.c.NetState(ctx); serr == nil {
			gen = max(gen, st.Generation) + 1
		} else {
			gen++
		}
	}
	if errors.Is(err, netplan.ErrStale) {
		return &stepError{code: "sidecar-stale"}
	}
	if err != nil {
		return &stepError{code: "sidecar"}
	}
	return nil
}

func keepLists(st netplan.State, s *netplan.Sidecar) []netplan.BlocklistRef {
	refs, pending := []netplan.BlocklistRef{}, []netplan.BlocklistRef{}
	for _, ref := range s.DNS.Blocklists {
		if slices.Contains(st.Blocklists, ref) {
			refs = append(refs, ref)
			continue
		}
		pending = append(pending, ref)
		if i := slices.IndexFunc(st.Blocklists, func(r netplan.BlocklistRef) bool { return r.ID == ref.ID }); i >= 0 {
			refs = append(refs, st.Blocklists[i])
		}
	}
	s.DNS.Blocklists = refs
	return pending
}

type held struct {
	full      bool
	guardOK   bool
	uidsKnown bool
	gen       uint64
}

func (a *Applier) fallback(ctx context.Context, id string, t sidecarAt, in netplan.Input, h held) {
	st := t.st
	guard, known := heldGuard(st, in.Guard, h.guardOK)
	in.Guard = guard
	if in.Egress.Addr == "" {
		if ap, err := netip.ParseAddrPort(st.Egress); err == nil && ap.Port() == netplan.PortEgress {
			in.Egress.Addr = st.Egress
		} else {
			in.Egress = egressTo(placeholderEgress, dryToken)
		}
	}
	plan, err := compile(in)
	unchanged := false
	if err == nil && st.Generation > 0 {
		policy, uids := plan.Sidecar.Prints()
		unchanged = st.Policy == policy && (!h.uidsKnown || st.UIDs == uids)
	}
	if unchanged && (!h.uidsKnown || !h.full || !known) {
		return
	}
	if h.full && known && err == nil {
		keepLists(st, &plan.Sidecar)
		if a.put(ctx, id, t, &plan.Sidecar, h.gen) == nil || unchanged {
			return
		}
	}
	if st.Generation == 0 {
		return
	}
	s, err := lockdown(in)
	if err != nil {
		return
	}
	keepLists(st, &s)
	_ = a.put(ctx, id, t, &s, h.gen)
}

func heldGuard(st netplan.State, live []netip.Prefix, liveOK bool) ([]netip.Prefix, bool) {
	if len(st.Guard) > 0 {
		g := guardSet(append(slices.Clone(st.Guard), live...))
		if len(g) > netplan.MaxGuard {
			g = guardSet(st.Guard)
		}
		return g, len(g) <= netplan.MaxGuard
	}
	g := guardSet(live)
	if !liveOK || len(g) == 0 || len(g) > netplan.MaxGuard {
		return nil, false
	}
	return g, true
}

func lockdown(in netplan.Input) (netplan.Sidecar, error) {
	l := netplan.Input{
		Device: in.Device, Generation: 1, APIPort: in.APIPort, Location: "UTC", Now: in.Now,
		DNS: in.DNS, DNSAll: in.DNSAll, Blocklists: in.Blocklists, Features: in.Features,
		Egress: in.Egress, Guard: in.Guard,
		Safety: routing.Safety{KillSwitch: true}, Rules: routing.Rules{Default: routing.ExitBlock},
	}
	p, err := netplan.Compile(l)
	if err != nil {
		l.DNS, l.Blocklists = routing.DefaultDNS(), nil
		p, err = netplan.Compile(l)
	}
	return p.Sidecar, err
}

func (a *Applier) upload(ctx context.Context, id string, d *device, up *uploads, prev error) error {
	uctx, stop := context.WithCancel(ctx)
	defer stop()
	d.dmu.Lock()
	cut := d.dirty
	d.stop = stop
	d.dmu.Unlock()
	defer func() {
		d.dmu.Lock()
		d.stop = nil
		d.dmu.Unlock()
	}()
	interrupted := func() bool { return uctx.Err() != nil && ctx.Err() == nil }
	if cut {
		return prev
	}
	select {
	case a.lists <- struct{}{}:
	case <-uctx.Done():
		return prev
	}
	defer func() { <-a.lists }()
	result, changed := listsPushed, false
	refs := slices.Clone(up.s.DNS.Blocklists)
	for _, ref := range up.pending {
		if uctx.Err() != nil {
			return prev
		}
		if a.o.Blocklists == nil {
			result = max(result, listsMissing)
			continue
		}
		body, err := a.o.Blocklists.Open(uctx, ref)
		if err != nil {
			result = max(result, listsMissing)
			continue
		}
		err = up.t.c.PutBlocklist(uctx, ref, body)
		_ = body.Close()
		if interrupted() {
			return prev
		}
		if err != nil {
			result = listsRefused
			continue
		}
		refs = append(slices.DeleteFunc(refs, func(r netplan.BlocklistRef) bool { return r.ID == ref.ID }), ref)
		changed = true
	}
	if changed {
		s := up.s
		s.DNS.Blocklists = ordered(refs)
		err := a.put(uctx, id, up.t, &s, up.s.Generation+1)
		if interrupted() {
			return prev
		}
		if err != nil {
			result = listsRefused
		} else {
			up.s = s
		}
	}
	return a.finish(ctx, id, d, up, result)
}

func ordered(refs []netplan.BlocklistRef) []netplan.BlocklistRef {
	slices.SortFunc(refs, func(x, y netplan.BlocklistRef) int {
		return cmp.Compare(slices.Index(netplan.Blocklists, x.ID), slices.Index(netplan.Blocklists, y.ID))
	})
	return refs
}
