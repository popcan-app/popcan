package netapply

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

var (
	ErrNotConnected = errors.New("netapply: device is not connected")
	ErrNoSidecar    = errors.New("netapply: no sidecar client")
	ErrNoEgress     = errors.New("netapply: no egress address")
	ErrNoPool       = errors.New("netapply: no exit pool")
	ErrNoGuard      = errors.New("netapply: no guard subnets")
)

const (
	DefaultAPIPort = 7300
	AppsChunk      = deviceapi.MaxNetApps
	MaxParallel    = 4
	RetryMax       = 30 * time.Second
	PollEvery      = 30 * time.Second
	ScanEvery      = 5 * time.Second
	AnswerEvery    = time.Second
	MaxPending     = 4096

	SidecarWait   = 15 * time.Second
	BlocklistWait = time.Minute
	DeviceWait    = time.Minute
	TightenWait   = 20 * time.Second
	HelloWait     = 10 * time.Second

	WarnNoDNSSteering = "no-dns-steering"
	WarnLookupsDirect = "routed-lookups-direct"
	WarnUDPBlocked    = "udp-blocked-for-routed"
	WarnBlocklist     = "blocklist-unavailable"
	WarnExitNoDNS     = "exit-no-dns"
)

var placeholderEgress = netip.MustParseAddr("192.0.2.1")

const dryToken = "dry-run-only-never-sent-to-a-sidecar"

type Fleet interface {
	List(ctx context.Context) ([]fleet.Device, error)
	Do(ctx context.Context, id string, f func(*deviceapi.Client) error) error
	Subscribe(ctx context.Context, id string) (<-chan deviceapi.Event, func(), error)
}

type Blocklists interface {
	Open(ctx context.Context, ref netplan.BlocklistRef) (io.ReadCloser, error)
}

type Options struct {
	Network    *network.Service
	Fleet      Fleet
	Sidecar    func(ctx context.Context, device string) (netplan.Client, error)
	Pool       exits.Pool
	Egress     func(ctx context.Context) (netip.Addr, error)
	Guard      func(ctx context.Context) []netip.Prefix
	Location   func(ctx context.Context) string
	Blocklists Blocklists
	APIPort    int
	Now        func() time.Time
	Log        *slog.Logger
}

type Status struct {
	Generation uint64    `json:"generation"`
	Applied    uint64    `json:"applied"`
	Error      string    `json:"error"`
	Features   []string  `json:"features"`
	Warnings   []string  `json:"warnings"`
	AppliedAt  time.Time `json:"appliedAt"`
}

type device struct {
	mu sync.Mutex

	dmu       sync.Mutex
	loaded    bool
	uids      []netplan.UID
	uidSeq    uint64
	subnets   []netip.Prefix
	available deviceapi.NetAvailable
	force     uint64
	fp        string
	caSHA     string
	failures  int
	retryAt   time.Time
	running   bool
	dirty     bool
	connected bool
	early     []string
	polling   bool
	down      map[string]bool
}

type Applier struct {
	o      Options
	sem    chan struct{}
	signal chan struct{}

	kmu     sync.Mutex
	pending map[string]bool
	global  bool

	mu      sync.Mutex
	devs    map[string]*device
	watched map[string]context.CancelFunc
}

func New(o Options) *Applier {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.APIPort == 0 {
		o.APIPort = DefaultAPIPort
	}
	a := &Applier{o: o, sem: make(chan struct{}, MaxParallel), signal: make(chan struct{}, 1), pending: map[string]bool{}, devs: map[string]*device{}, watched: map[string]context.CancelFunc{}}
	o.Network.Watch(a.Kick)
	return a
}

func (a *Applier) Kick(dev string) {
	a.kmu.Lock()
	switch {
	case dev == "":
		a.global = true
	case len(a.pending) < MaxPending:
		a.pending[dev] = true
	default:
		a.global = true
	}
	a.kmu.Unlock()
	select {
	case a.signal <- struct{}{}:
	default:
	}
}

func (a *Applier) takeKicks() (bool, []string) {
	a.kmu.Lock()
	defer a.kmu.Unlock()
	global := a.global
	ids := make([]string, 0, len(a.pending))
	for id := range a.pending {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	a.global = false
	clear(a.pending)
	return global, ids
}

func (a *Applier) dev(id string) *device {
	a.mu.Lock()
	defer a.mu.Unlock()
	d, ok := a.devs[id]
	if !ok {
		d = &device{}
		a.devs[id] = d
	}
	return d
}

func (a *Applier) peek(id string) *device {
	a.mu.Lock()
	defer a.mu.Unlock()
	if d, ok := a.devs[id]; ok {
		return d
	}
	return &device{}
}

func has(features []string, f string) bool { return slices.Contains(features, f) }

func (a *Applier) fleetDevice(ctx context.Context, id string) (fleet.Device, bool) {
	list, err := a.o.Fleet.List(ctx)
	if err != nil {
		return fleet.Device{}, false
	}
	for _, d := range list {
		if d.ID == id {
			return d, true
		}
	}
	return fleet.Device{}, false
}

func toUIDs(in []deviceapi.NetUID) []netplan.UID {
	out := make([]netplan.UID, 0, len(in))
	for _, u := range in {
		out = append(out, netplan.UID{UID: u.UID, Packages: slices.Clone(u.Packages), Shared: u.SharedUserID != "" || len(u.Packages) > 1})
	}
	return out
}

func (a *Applier) load(ctx context.Context, id string, features []string, d *device) error {
	var uids []deviceapi.NetUID
	var av deviceapi.NetAvailable
	subnets := []netip.Prefix{}
	d.dmu.Lock()
	seq := d.uidSeq
	d.dmu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, DeviceWait)
	defer cancel()
	err := a.o.Fleet.Do(ctx, id, func(c *deviceapi.Client) error {
		var err error
		if uids, err = c.NetUIDs(ctx); err != nil {
			return err
		}
		if av, err = c.NetAvailable(ctx); err != nil {
			return err
		}
		if has(features, "isolation") {
			subnets, err = c.NetIsolationSubnets(ctx)
		}
		return err
	})
	if err != nil {
		if uids != nil {
			d.dmu.Lock()
			d.uids = toUIDs(uids)
			d.dmu.Unlock()
		}
		return err
	}
	d.dmu.Lock()
	d.uids, d.available, d.subnets = toUIDs(uids), av, subnets
	d.loaded = d.uidSeq == seq
	d.dmu.Unlock()
	return nil
}

func (a *Applier) policy(ctx context.Context, id string, d *device) (netplan.Input, error) {
	n := a.o.Network
	in := netplan.Input{Device: id, Generation: 1, APIPort: a.o.APIPort, Location: "UTC", Now: a.o.Now(), Egress: egressTo(placeholderEgress, dryToken)}
	d.dmu.Lock()
	in.UIDs = slices.Clone(d.uids)
	d.dmu.Unlock()
	rv, err := n.Rules(ctx)
	if err != nil {
		return in, err
	}
	in.Rules = rv.Rules
	list, err := n.Exits(ctx)
	if err != nil {
		return in, err
	}
	for _, e := range list {
		in.Exits = append(in.Exits, netplan.Exit{ID: e.ID, Enabled: e.Enabled, DNS: e.DNS})
	}
	in.AppExits, err = n.AppExits(ctx, id)
	return in, err
}

func egressTo(addr netip.Addr, token string) netplan.Egress {
	return netplan.Egress{Addr: netip.AddrPortFrom(addr, netplan.PortEgress).String(), Token: token}
}

func (a *Applier) input(ctx context.Context, in netplan.Input, d *device, token string, features []string, dry bool) (netplan.Input, error) {
	n, id := a.o.Network, in.Device
	var err error
	if in.DNS, err = n.DNS(ctx); err != nil {
		return in, err
	}
	if in.DNSAll, err = n.DNSAll(ctx); err != nil {
		return in, err
	}
	if in.Safety, err = n.Safety(ctx); err != nil {
		return in, err
	}
	in.Policies = n.Pol.List(id)
	in.Windows = n.Pol.Windows(id)
	in.Pins = n.Pins.List(id)
	if slices.ContainsFunc(in.Policies, func(p traffic.AppPolicy) bool { return p.Consent && p.Mode != traffic.Never }) || len(in.Windows) > 0 {
		if in.CertPEM, in.KeyPEM, err = n.CAPEM(ctx, id); err != nil {
			return in, err
		}
	}
	addr := placeholderEgress
	if a.o.Egress != nil {
		if ea, err := a.o.Egress(ctx); err == nil && ea.IsValid() {
			addr = ea
		} else if !dry {
			return in, ErrNoEgress
		}
	} else if !dry {
		return in, ErrNoEgress
	}
	in.Egress = egressTo(addr, token)
	if a.o.Guard != nil {
		in.Guard = a.o.Guard(ctx)
	}
	if a.o.Location != nil {
		if l := a.o.Location(ctx); l != "" {
			in.Location = l
		}
	}
	if a.o.Blocklists != nil {
		if in.Blocklists, err = n.BlocklistHashes(ctx); err != nil {
			return in, err
		}
	}
	d.dmu.Lock()
	in.Guard = append(in.Guard, d.subnets...)
	in.Features = netplan.Features{DNSSteering: has(features, "dnsSteering"), Windows: has(features, "mitmWindows"), KernelDNS: d.available.DNS}
	d.dmu.Unlock()
	if !dry {
		if g := guardSet(in.Guard); len(g) == 0 || len(g) > netplan.MaxGuard {
			return in, ErrNoGuard
		}
	}
	return in, nil
}

func guardSet(in []netip.Prefix) []netip.Prefix {
	out := []netip.Prefix{}
	for _, p := range in {
		if p.IsValid() && !slices.Contains(out, p.Masked()) {
			out = append(out, p.Masked())
		}
	}
	return out
}

func compile(in netplan.Input) (netplan.Plan, error) {
	p, err := netplan.Compile(in)
	if err != nil && in.Location != "UTC" {
		in.Location = "UTC"
		return netplan.Compile(in)
	}
	return p, err
}

func fingerprint(p netplan.Plan) string {
	s := p.Sidecar
	s.Generation = 0
	windows := []string{}
	for _, w := range p.MitmWindows {
		windows = append(windows, w.Packages...)
	}
	b, _ := json.Marshal(struct {
		S         netplan.Sidecar
		Routes    []deviceapi.Route
		Mitm      deviceapi.Mitm
		Default   string
		Apps      []deviceapi.NetAppChoice
		DNS       *deviceapi.NetDNS
		Isolation []int
		CA        []byte
		Windows   []string
	}{s, p.Routes, p.Mitm, p.Default, p.Apps, p.DNS, p.Isolation, p.CAPEM, windows})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func warnings(features []string, av deviceapi.NetAvailable, p netplan.Plan) []string {
	out := []string{}
	if !has(features, "dnsSteering") {
		out = append(out, WarnNoDNSSteering)
	}
	if !av.DNS {
		out = append(out, WarnLookupsDirect)
	}
	if p.Default == netplan.RouteID || slices.ContainsFunc(p.Apps, routed) {
		out = append(out, WarnUDPBlocked)
	}
	if len(p.Sidecar.ExitsWithoutDNS()) > 0 {
		out = append(out, WarnExitNoDNS)
	}
	return out
}

func certSHA(certPEM []byte) string {
	b, _ := pem.Decode(certPEM)
	if b == nil {
		return ""
	}
	h := sha256.Sum256(b.Bytes)
	return hex.EncodeToString(h[:])
}

type stepError struct{ code string }

func (e *stepError) Error() string { return "netapply: " + e.code }

func step(name string, err error) error {
	if err == nil {
		return nil
	}
	if c := deviceapi.Code(err); c != "" {
		return &stepError{code: name + ":" + c}
	}
	return &stepError{code: name}
}

func ErrorCode(err error) string {
	if se, ok := errors.AsType[*stepError](err); ok {
		return se.code
	}
	switch {
	case errors.Is(err, ErrNoEgress):
		return "egress"
	case errors.Is(err, ErrNoSidecar):
		return "sidecar"
	case errors.Is(err, ErrNoGuard):
		return "guard"
	case errors.Is(err, netplan.ErrConfig):
		return "compile"
	case err == nil:
		return ""
	}
	return "internal"
}

func (a *Applier) Apply(ctx context.Context, id string) error {
	d := a.dev(id)
	d.mu.Lock()
	defer d.mu.Unlock()
	select {
	case a.sem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-a.sem }()
	fd, ok := a.fleetDevice(ctx, id)
	if !ok {
		return ErrNotConnected
	}
	features := fd.Features
	if !fd.Connected {
		d.dmu.Lock()
		features = d.early
		d.dmu.Unlock()
		if features == nil {
			return ErrNotConnected
		}
	}
	err := a.apply(ctx, id, features, d)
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

func (a *Applier) apply(ctx context.Context, id string, features []string, d *device) error {
	n := a.o.Network
	rec, err := n.NetRecord(ctx, id)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		_ = n.SetApplyResult(ctx, id, rec.Applied, ErrorCode(err), rec.Warnings)
		return err
	}
	if !has(features, "net") {
		return fail(&stepError{code: "unsupported"})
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
		return fail(cmp.Or(loadErr, err))
	}
	plan, err := a.full(ctx, base, d, rec.Token, features)
	if err = cmp.Or(loadErr, err); err != nil {
		if p, perr := compile(base); perr == nil && len(base.UIDs) > 0 {
			_ = a.tighten(ctx, id, p)
		}
		return fail(err)
	}
	fp := fingerprint(plan)
	d.dmu.Lock()
	same := fp == d.fp && rec.Error == "" && len(d.down) == 0
	av := d.available
	d.dmu.Unlock()
	if same {
		return nil
	}
	held := a.tighten(ctx, id, plan)
	lists, err := a.push(ctx, id, &plan, rec.Generation+1)
	if err != nil {
		return fail(err)
	}
	if held == nil {
		held = a.callDevice(ctx, id, features, d, plan)
	}
	if err := held; err != nil {
		d.dmu.Lock()
		d.loaded = false
		d.dmu.Unlock()
		return fail(err)
	}
	warn := warnings(features, av, plan)
	if lists != listsPushed {
		warn = append(warn, WarnBlocklist)
	}
	down := d.listenerDown()
	if down == nil && lists == listsRefused {
		down = &stepError{code: "blocklist"}
	}
	if err := n.SetApplyResult(ctx, id, plan.Sidecar.Generation, ErrorCode(down), warn); err != nil {
		return err
	}
	if down != nil {
		return down
	}
	d.dmu.Lock()
	if d.force == force && lists == listsPushed {
		d.fp = fp
	}
	d.dmu.Unlock()
	return nil
}

func (a *Applier) full(ctx context.Context, base netplan.Input, d *device, token string, features []string) (netplan.Plan, error) {
	in, err := a.input(ctx, base, d, token, features, false)
	if err != nil {
		return netplan.Plan{}, err
	}
	return compile(in)
}

func (d *device) listenerDown() error {
	d.dmu.Lock()
	defer d.dmu.Unlock()
	for _, part := range netplan.ListenerParts {
		if d.down[part] {
			return &stepError{code: "listener:" + part}
		}
	}
	return nil
}

func (d *device) listener(part string, up bool) bool {
	if !slices.Contains(netplan.ListenerParts, part) {
		return false
	}
	d.dmu.Lock()
	defer d.dmu.Unlock()
	if d.down[part] == !up {
		return false
	}
	if up {
		delete(d.down, part)
		return true
	}
	if d.down == nil {
		d.down = map[string]bool{}
	}
	d.down[part] = true
	return true
}

type listsResult int

const (
	listsPushed listsResult = iota
	listsMissing
	listsRefused
)

func (a *Applier) push(ctx context.Context, id string, plan *netplan.Plan, gen uint64) (listsResult, error) {
	c, err := a.sidecar(ctx, id)
	if err != nil {
		return listsPushed, ErrNoSidecar
	}
	st, err := c.NetState(ctx)
	if err != nil {
		return listsPushed, step("sidecar-state", err)
	}
	if st.Generation >= gen {
		gen = st.Generation + 1
	}
	result := listsPushed
	refs := []netplan.BlocklistRef{}
	keepOld := func(id string) {
		if i := slices.IndexFunc(st.Blocklists, func(r netplan.BlocklistRef) bool { return r.ID == id }); i >= 0 {
			refs = append(refs, st.Blocklists[i])
		}
	}
	for _, ref := range plan.Sidecar.DNS.Blocklists {
		if slices.Contains(st.Blocklists, ref) {
			refs = append(refs, ref)
			continue
		}
		var body io.ReadCloser
		if a.o.Blocklists != nil {
			body, err = a.o.Blocklists.Open(ctx, ref)
		}
		if a.o.Blocklists == nil || err != nil {
			result = max(result, listsMissing)
			keepOld(ref.ID)
			continue
		}
		err = c.PutBlocklist(ctx, ref, body)
		_ = body.Close()
		if err != nil {
			result = listsRefused
			keepOld(ref.ID)
			continue
		}
		refs = append(refs, ref)
	}
	plan.Sidecar.DNS.Blocklists = refs
	for range 2 {
		if err := a.o.Network.SetGeneration(ctx, id, gen); err != nil {
			return result, err
		}
		plan.Sidecar.Generation = gen
		_, err = c.PutNet(ctx, plan.Sidecar)
		if !errors.Is(err, netplan.ErrStale) {
			break
		}
		if st, serr := c.NetState(ctx); serr == nil {
			gen = max(gen, st.Generation) + 1
		} else {
			gen++
		}
	}
	if errors.Is(err, netplan.ErrStale) {
		return result, &stepError{code: "sidecar-stale"}
	}
	if err != nil {
		return result, &stepError{code: "sidecar"}
	}
	return result, nil
}

func (a *Applier) callDevice(ctx context.Context, id string, features []string, d *device, plan netplan.Plan) error {
	ctx, cancel := context.WithTimeout(ctx, DeviceWait)
	defer cancel()
	return a.o.Fleet.Do(ctx, id, func(c *deviceapi.Client) error {
		if has(features, "isolation") {
			if _, err := c.IsolationSet(ctx, plan.Isolation, nil); err != nil {
				return step("net.isolation.set", err)
			}
		}
		if len(plan.CAPEM) > 0 && has(features, "caCerts") {
			sha := certSHA(plan.CAPEM)
			d.dmu.Lock()
			known := sha != "" && d.caSHA == sha
			d.dmu.Unlock()
			if !known {
				list, err := c.CAList(ctx)
				if err != nil {
					return step("ca.list", err)
				}
				if !slices.ContainsFunc(list, func(x deviceapi.CACert) bool { return x.SHA256 == sha }) {
					if _, err := c.CAAdd(ctx, plan.CAPEM); err != nil {
						return step("ca.add", err)
					}
				}
				d.dmu.Lock()
				d.caSHA = sha
				d.dmu.Unlock()
			}
		}
		mitm := plan.Mitm
		if _, err := c.NetRoutesSet(ctx, plan.Routes, &mitm); err != nil {
			return step("net.routes.set", err)
		}
		if err := steerApps(ctx, c, plan); err != nil {
			return err
		}
		if plan.DNS != nil && has(features, "dnsSteering") {
			if _, err := c.NetDNSSet(ctx, plan.DNS.Port, plan.DNS.All); err != nil {
				return step("net.dns.set", err)
			}
		}
		if has(features, "mitmWindows") {
			for _, w := range plan.MitmWindows {
				if err := c.NetMitmWindow(ctx, w.Packages, w.DurationMs); err != nil {
					return step("net.mitm.window", err)
				}
			}
		}
		return nil
	})
}

func steerApps(ctx context.Context, c *deviceapi.Client, plan netplan.Plan) error {
	setDefault := func() error {
		_, err := c.NetDefaultSet(ctx, plan.Default, false)
		return step("net.default.set", err)
	}
	if plan.Default != routing.ExitDirect {
		if err := setDefault(); err != nil {
			return err
		}
	}
	if err := setApps(ctx, c, steeredFirst(plan.Apps)); err != nil {
		return err
	}
	if plan.Default == routing.ExitDirect {
		return setDefault()
	}
	return nil
}

func steeredFirst(apps []deviceapi.NetAppChoice) []deviceapi.NetAppChoice {
	out := make([]deviceapi.NetAppChoice, 0, len(apps))
	for _, steered := range []bool{true, false} {
		for _, c := range apps {
			if routed(c) == steered {
				out = append(out, c)
			}
		}
	}
	return out
}

func (a *Applier) plan(ctx context.Context, id string) (netplan.Plan, error) {
	if _, err := a.o.Network.PeekRecord(ctx, id); err != nil {
		return netplan.Plan{}, err
	}
	var features []string
	if fd, ok := a.fleetDevice(ctx, id); ok {
		features = fd.Features
	}
	d := a.peek(id)
	in, err := a.policy(ctx, id, d)
	if err == nil {
		in, err = a.input(ctx, in, d, dryToken, features, true)
	}
	if err != nil {
		return netplan.Plan{}, err
	}
	return compile(in)
}

func (a *Applier) Test(ctx context.Context, id string, c netplan.Conn) (netplan.Decision, error) {
	p, err := a.plan(ctx, id)
	if err != nil {
		return netplan.Decision{}, err
	}
	if c.Time.IsZero() {
		c.Time = a.o.Now()
	}
	return netplan.NewIndex(&p.Sidecar).Decide(c), nil
}

func (a *Applier) Steered(ctx context.Context, id, pkg string) (string, bool, error) {
	p, err := a.plan(ctx, id)
	if err != nil {
		return "", false, err
	}
	pkgs := []string{pkg}
	for _, u := range p.Sidecar.UIDs {
		if slices.Contains(u.Packages, pkg) {
			pkgs = u.Packages
		}
	}
	ix := netplan.NewIndex(&p.Sidecar)
	d := ix.Decide(netplan.Conn{Packages: pkgs, Time: a.o.Now()})
	steered := slices.ContainsFunc(p.Apps, func(c deviceapi.NetAppChoice) bool { return slices.Contains(pkgs, c.Package) && routed(c) })
	return d.Exit, steered || ix.MayLeaveDirect(pkgs), nil
}

func (a *Applier) Status(ctx context.Context, id string) (Status, error) {
	rec, err := a.o.Network.PeekRecord(ctx, id)
	if err != nil {
		return Status{}, err
	}
	st := Status{Generation: rec.Generation, Applied: rec.Applied, Error: rec.Error, Features: []string{}, Warnings: rec.Warnings, AppliedAt: rec.AppliedAt}
	if fd, ok := a.fleetDevice(ctx, id); ok {
		st.Features = slices.Clone(fd.Features)
	}
	return st, nil
}

func (a *Applier) Health() []exits.Health {
	if a.o.Pool == nil {
		return []exits.Health{}
	}
	return a.o.Pool.Health()
}

func (a *Applier) Probe(ctx context.Context, exit string) (time.Duration, error) {
	if a.o.Pool == nil {
		return 0, ErrNoPool
	}
	return a.o.Pool.Probe(ctx, exit)
}

func (a *Applier) ApplyExits(ctx context.Context) error {
	if a.o.Pool == nil {
		return nil
	}
	specs, err := a.o.Network.ExitSpecs(ctx)
	if err != nil {
		return err
	}
	return a.o.Pool.Apply(ctx, specs)
}

func (a *Applier) Ingest(id string, ev traffic.Event) {
	n := a.o.Network
	switch {
	case ev.Flow != nil:
		f := *ev.Flow
		f.Device = id
		n.Ring.Add(f)
		n.RecordFlow(id, f)
	case ev.DNS != nil:
		n.RecordDNS(id, *ev.DNS)
	case ev.Alert != nil:
		if n.Pins.Alert(id, ev.Alert.Package, ev.Alert.Host, ev.Alert.Code) {
			a.Kick(id)
		}
	case ev.Health != nil:
		if ev.Health.Part == "config" && (!ev.Health.Up || ev.Health.Generation == 0) {
			a.Force(id)
		}
		if a.dev(id).listener(ev.Health.Part, ev.Health.Up) {
			a.Force(id)
		}
	}
}

func (a *Applier) Force(id string) {
	d := a.dev(id)
	d.dmu.Lock()
	d.fp = ""
	d.force++
	d.dmu.Unlock()
	a.Kick(id)
}

func (a *Applier) Available(id string, data json.RawMessage) {
	av, err := deviceapi.DecodeNetAvailable(data)
	if err != nil {
		return
	}
	d := a.dev(id)
	d.dmu.Lock()
	changed := d.loaded && d.available != av
	if changed {
		d.available = av
	}
	d.dmu.Unlock()
	if changed {
		a.Force(id)
	}
}

func (a *Applier) UIDs(id string, data json.RawMessage) {
	e, err := deviceapi.DecodeNetUIDsEvent(data)
	if err != nil {
		return
	}
	d := a.dev(id)
	d.dmu.Lock()
	d.uidSeq++
	removed := map[int]bool{}
	for _, u := range e.Removed {
		removed[u] = true
	}
	for _, u := range e.Added {
		removed[u.UID] = true
	}
	d.uids = slices.DeleteFunc(d.uids, func(u netplan.UID) bool { return removed[u.UID] })
	added := map[string]bool{}
	for _, u := range e.Added {
		for _, p := range u.Packages {
			added[p] = true
		}
	}
	for i := range d.uids {
		d.uids[i].Packages = slices.DeleteFunc(slices.Clone(d.uids[i].Packages), func(p string) bool { return added[p] })
	}
	d.uids = slices.DeleteFunc(d.uids, func(u netplan.UID) bool { return len(u.Packages) == 0 })
	for _, u := range toUIDs(e.Added) {
		if len(d.uids) < netplan.MaxUIDs {
			d.uids = append(d.uids, u)
		}
	}
	d.dmu.Unlock()
	a.Kick(id)
}

func (a *Applier) Connected(id string) {
	d := a.dev(id)
	d.dmu.Lock()
	d.loaded, d.fp, d.caSHA = false, "", ""
	d.force++
	d.dmu.Unlock()
	a.Kick(id)
}
