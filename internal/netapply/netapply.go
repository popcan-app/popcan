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
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exitspeed"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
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
	ErrBusy         = errors.New("netapply: a speed test is running")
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
	MaxSplits      = 128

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
	Get(ctx context.Context) (fleet.Device, error)
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
	Subscribe(ctx context.Context) (<-chan deviceapi.Event, func(), error)
}

type Blocklists interface {
	Open(ctx context.Context, ref netplan.BlocklistRef) (io.ReadCloser, error)
}

type Options struct {
	Network    *network.Service
	Fleet      Fleet
	Sidecar    func(ctx context.Context) (netplan.Client, error)
	Pool       exits.Pool
	Egress     func(ctx context.Context) (netip.Addr, error)
	Guard      func(ctx context.Context) []netip.Prefix
	LAN        func(ctx context.Context) []netip.Prefix
	Container  bool
	SpeedTest  func(ctx context.Context) (download, upload string)
	Location   func(ctx context.Context) string
	Blocklists Blocklists
	APIPort    int
	Now        func() time.Time
	Log        *slog.Logger
	WorkOf     func(pkg string) string
	// Scan is how often the applier looks whether the phone runs, ScanEvery when it is zero.
	Scan time.Duration
	// Machines are the other machines of the owner. Without them the phone is on this one, and Guard and LAN say what is around it.
	Machines machines.Lines
	// Declared are the wishes of the approved skills, by app package.
	Declared func() map[string]Wish
	// Profiles hears that the phone has other profiles than before, or was away and may have. It must not wait.
	Profiles func()
}

type Status struct {
	Generation uint64    `json:"generation"`
	Applied    uint64    `json:"applied"`
	Error      string    `json:"error"`
	Held       []string  `json:"held"`
	Features   []string  `json:"features"`
	Warnings   []string  `json:"warnings"`
	AppliedAt  time.Time `json:"appliedAt"`
	Waits      string    `json:"waits,omitempty"`

	Downloads *netplan.Downloads `json:"downloads,omitempty"`
}

type device struct {
	mu sync.Mutex

	dmu       sync.Mutex
	loaded    bool
	uids      []netplan.UID
	uidSeq    uint64
	subnets   []netip.Prefix
	extra     []netip.Prefix
	available deviceapi.NetAvailable
	guarded   bool
	stop      context.CancelFunc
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
	held      []string
	fetchers  []deviceapi.NetHeld
	last      fleet.Device
	// users are those of uids as Options.Profiles heard of them last, nil when it has to hear again.
	users []int
}

type Applier struct {
	o      Options
	speed  chan struct{}
	sem    chan struct{}
	lists  chan struct{}
	signal chan struct{}

	kmu    sync.Mutex
	kicked bool
	// wanted counts the changes a plan has to follow, done is how many of them the phone's plan has.
	wanted, done uint64
	// waited is the machine that was away when something was last wanted, until that is applied.
	waited string

	d device

	// gate keeps an older reading of the choices from replacing a newer one in the network's gate.
	gate sync.Mutex

	bmu    sync.Mutex
	barred barred

	mu          sync.Mutex
	watched     bool
	watchCancel context.CancelFunc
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
	a := &Applier{o: o, speed: make(chan struct{}, 1), sem: make(chan struct{}, MaxParallel), lists: make(chan struct{}, MaxParallel), signal: make(chan struct{}, 1), wanted: 1}
	o.Network.Watch(a.Kick)
	return a
}

func (a *Applier) Kick() {
	a.kmu.Lock()
	a.kicked = true
	a.wanted++
	a.kmu.Unlock()
	select {
	case a.signal <- struct{}{}:
	default:
	}
}

func (a *Applier) wants() uint64 {
	a.kmu.Lock()
	defer a.kmu.Unlock()
	return a.wanted
}

func (a *Applier) follows(wanted uint64) {
	a.kmu.Lock()
	defer a.kmu.Unlock()
	if a.done = max(a.done, wanted); a.done >= a.wanted {
		a.waited = ""
	}
}

func (a *Applier) waitedFor() string {
	a.kmu.Lock()
	defer a.kmu.Unlock()
	return a.waited
}

func (a *Applier) behind() bool {
	a.kmu.Lock()
	defer a.kmu.Unlock()
	return a.done < a.wanted
}

func (a *Applier) takeKick() bool {
	a.kmu.Lock()
	defer a.kmu.Unlock()
	k := a.kicked
	a.kicked = false
	return k
}

func has(features []string, f string) bool { return slices.Contains(features, f) }

func (a *Applier) fleetDevice(ctx context.Context) (fleet.Device, bool) {
	d, err := a.o.Fleet.Get(ctx)
	if err != nil {
		return fleet.Device{}, false
	}
	return d, true
}

func toUIDs(in []deviceapi.NetUID) []netplan.UID {
	out := make([]netplan.UID, 0, len(in))
	for _, u := range in {
		out = append(out, netplan.UID{UID: u.UID, Packages: slices.Clone(u.Packages)})
	}
	return out
}

func (a *Applier) load(ctx context.Context, features []string) error {
	d := &a.d
	var uids []deviceapi.NetUID
	var av deviceapi.NetAvailable
	var iso deviceapi.IsolationState
	var cas []deviceapi.CACert
	d.dmu.Lock()
	seq := d.uidSeq
	d.dmu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, DeviceWait)
	defer cancel()
	err := a.o.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		if uids, err = c.NetUIDs(ctx); err != nil {
			return err
		}
		if av, err = c.NetAvailable(ctx); err != nil {
			return err
		}
		if has(features, "caCerts") {
			if l, lerr := c.CAList(ctx); lerr == nil {
				cas = l
			}
		}
		if has(features, "isolation") {
			iso, err = c.NetIsolation(ctx)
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
	if iso.Subnets == nil {
		iso.Subnets = []netip.Prefix{}
	}
	d.uids, d.available, d.subnets, d.extra, d.guarded = toUIDs(uids), av, iso.Subnets, iso.Extra, true
	d.loaded = d.uidSeq == seq
	d.dmu.Unlock()
	a.tellProfiles()
	a.o.Network.NoteSystemCA(bootCA(cas, a.caSHA(ctx)), has(features, "caCerts"))
	return nil
}

func (a *Applier) policy(ctx context.Context) (netplan.Input, error) {
	n, d := a.o.Network, &a.d
	in := netplan.Input{Generation: 1, APIPort: a.o.APIPort, Location: "UTC", Now: a.o.Now(), Egress: egressTo(placeholderEgress, dryToken)}
	d.dmu.Lock()
	in.UIDs = slices.Clone(d.uids)
	d.dmu.Unlock()
	rv, err := n.Rules(ctx)
	if err != nil {
		return in, err
	}
	in.Rules = rv.Rules
	a.gate.Lock()
	defer a.gate.Unlock()
	list, err := n.Exits(ctx)
	if err != nil {
		return in, err
	}
	here := ""
	for _, e := range list {
		if e.Here {
			here = e.ID
			continue
		}
		in.Exits = append(in.Exits, netplan.Exit{ID: e.ID, Enabled: e.Enabled, DNS: exitDNS(e)})
	}
	if in.AppExits, err = n.AppExits(ctx); err != nil {
		return in, err
	}
	a.declare(&in, list)
	if here != "" {
		direct(&in, here)
	}
	return in, nil
}

func egressTo(addr netip.Addr, token string) netplan.Egress {
	return netplan.Egress{Addr: netip.AddrPortFrom(addr, netplan.PortEgress).String(), Token: token}
}

func (a *Applier) input(ctx context.Context, in netplan.Input, token string, features []string, dry bool) (netplan.Input, error, error) {
	n, d := a.o.Network, &a.d
	var soft error
	if !dry {
		in.Egress = netplan.Egress{Token: token}
		if a.o.Egress == nil {
			soft = ErrNoEgress
		} else if ea, err := a.o.Egress(ctx); err == nil && ea.IsValid() {
			in.Egress = egressTo(ea, token)
		} else {
			soft = ErrNoEgress
		}
	}
	var err error
	if in.DNS, err = n.DNS(ctx); err != nil {
		return in, soft, err
	}
	if in.DNSAll, err = n.DNSAll(ctx); err != nil {
		return in, soft, err
	}
	if in.Safety, err = n.Safety(ctx); err != nil {
		return in, soft, err
	}
	in.Policies = a.private(n.Pol.List())
	in.Windows = n.Pol.Windows()
	in.Pins = n.Pins.List()
	in.Capture = n.DefaultOn(ctx)
	if in.Capture || slices.ContainsFunc(in.Policies, func(p traffic.AppPolicy) bool { return p.Consent && p.Mode != traffic.Never }) || len(in.Windows) > 0 {
		if in.CertPEM, in.KeyPEM, err = n.CAPEM(ctx); err != nil {
			if dry {
				return in, nil, err
			}
			in.Policies, in.Windows, in.Capture, soft = nil, nil, false, cmp.Or(soft, err)
		}
	}
	around, known := a.networks(ctx)
	in.LAN = in.Safety.LANPrefixes(around.Home)
	if a.o.Location != nil {
		if l := a.o.Location(ctx); l != "" {
			in.Location = l
		}
	}
	if a.o.Blocklists != nil {
		if in.Blocklists, err = n.BlocklistHashes(ctx); err != nil {
			return in, soft, err
		}
	}
	d.dmu.Lock()
	in.Guard = append(append(slices.Clone(around.Guard), d.subnets...), in.LAN...)
	complete := known && (d.guarded || !has(features, "isolation"))
	in.Features = netplan.Features{DNSSteering: has(features, "dnsSteering"), Windows: has(features, "mitmWindows"), KernelDNS: d.available.DNS, PendingChoices: has(features, "pendingChoices")}
	d.dmu.Unlock()
	if !dry {
		if g := guardSet(in.Guard); len(g) == 0 || len(g) > netplan.MaxGuard || !complete {
			soft = cmp.Or(soft, ErrNoGuard)
		}
	}
	return in, soft, nil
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
		for _, p := range w.Packages {
			windows = append(windows, deviceapi.FormatAppTarget(p, w.User))
		}
	}
	b, _ := json.Marshal(struct {
		S         netplan.Sidecar
		Routes    []deviceapi.Route
		Mitm      deviceapi.Mitm
		Default   string
		Apps      []deviceapi.NetAppChoice
		Pending   []deviceapi.NetAppChoice
		Stored    bool
		DNS       *deviceapi.NetDNS
		Isolation []int
		LAN       []string
		CA        []byte
		Windows   []string
	}{s, p.Routes, p.Mitm, p.Default, p.Apps, p.Pending, p.Stored, p.DNS, p.Isolation, p.LAN, p.CAPEM, windows})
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

func (a *Applier) caSHA(ctx context.Context) string {
	cert, _, err := a.o.Network.CAPEM(ctx)
	if err != nil {
		return ""
	}
	return certSHA(cert)
}

// bootCA is sha when the device trusts that CA as a system CA, from POPCAN_CA_CERTS.
func bootCA(list []deviceapi.CACert, sha string) string {
	if sha != "" && slices.ContainsFunc(list, func(c deviceapi.CACert) bool { return c.Source == "boot" && strings.EqualFold(c.SHA256, sha) }) {
		return sha
	}
	return ""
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

func (d *device) extraSent(lan []string) bool {
	d.dmu.Lock()
	defer d.dmu.Unlock()
	sent := make([]netip.Prefix, 0, len(lan))
	for _, v := range lan {
		if p, err := netip.ParsePrefix(v); err == nil {
			sent = append(sent, p)
		}
	}
	dropped := slices.ContainsFunc(d.extra, func(p netip.Prefix) bool { return !slices.Contains(sent, p) })
	d.extra = sent
	if dropped {
		d.loaded = false
	}
	return dropped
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

func (a *Applier) callDevice(ctx context.Context, features []string, plan netplan.Plan) error {
	d := &a.d
	ctx, cancel := context.WithTimeout(ctx, DeviceWait)
	defer cancel()
	return a.o.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		if has(features, "isolation") {
			var lan []string
			if has(features, "isolationSubnets") {
				lan = plan.LAN
			}
			if _, err := c.IsolationSet(ctx, plan.Isolation, lan); err != nil {
				return step("net.isolation.set", err)
			}
			if lan != nil && d.extraSent(lan) {
				defer a.Kick()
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
		st, err := c.NetRoutesSet(ctx, plan.Routes, &mitm)
		if err != nil {
			return step("net.routes.set", err)
		}
		var left []deviceapi.NetAppChoice
		if plan.Stored {
			if left, err = steerStored(ctx, c, plan, st); refused(err) {
				plan = unstored(plan)
				left, err = steerApps(ctx, c, plan)
			}
		} else {
			left, err = steerApps(ctx, c, plan)
		}
		d.dmu.Lock()
		d.held = targetsOf(left)
		d.dmu.Unlock()
		if err != nil {
			return err
		}
		if plan.DNS != nil && has(features, "dnsSteering") {
			if _, err := c.NetDNSSet(ctx, plan.DNS.Port, plan.DNS.All); err != nil {
				return step("net.dns.set", err)
			}
		}
		if has(features, "mitmWindows") {
			for _, w := range plan.MitmWindows {
				if werr := c.NetMitmWindow(ctx, w.Packages, w.User, w.DurationMs); werr != nil {
					err = cmp.Or(err, step("net.mitm.window", werr))
				}
			}
		}
		st, serr := c.NetState(ctx)
		if serr != nil {
			return cmp.Or(err, step("net.state", serr))
		}
		d.setFetchers(st.Held)
		if len(left) > 0 {
			return &stepError{code: "net.apps.set:partial"}
		}
		return cmp.Or(err, followed(st, plan))
	})
}

// followed compares what the phone says it does with the plan.
func followed(st deviceapi.NetState, plan netplan.Plan) error {
	if h := st.Helper; h != nil && (!h.Connected || !h.Applied) {
		return &stepError{code: "net.state:rules"}
	}
	want := map[int]string{}
	for _, c := range plan.Apps {
		want[c.UID] = *c.Route
	}
	if slices.ContainsFunc(st.Apps, func(a deviceapi.NetApp) bool {
		r, ok := want[a.UID]
		return ok && a.UID != 0 && loose(r) != loose(a.Route)
	}) {
		return &stepError{code: "net.state:apps"}
	}
	if loose(st.Default.Route) != loose(plan.Default) {
		return &stepError{code: "net.state:default"}
	}
	if allDirect(plan) && st.NewApps == deviceapi.NewAppsReject {
		return &stepError{code: "net.state:newApps"}
	}
	return nil
}

func allDirect(plan netplan.Plan) bool {
	return plan.Default == routing.ExitDirect && len(plan.Pending) == 0 && !slices.ContainsFunc(plan.Apps, routed)
}

func (d *device) setFetchers(held []deviceapi.NetHeld) {
	d.dmu.Lock()
	d.fetchers = held
	d.dmu.Unlock()
}

func (a *Applier) downloads(ctx context.Context, features []string) *netplan.Downloads {
	if !has(features, "netHeld") || has(features, "downloadsByApp") {
		return nil
	}
	a.d.dmu.Lock()
	held := slices.ContainsFunc(a.d.fetchers, func(h deviceapi.NetHeld) bool { return h.Package == netplan.DownloadsPackage })
	a.d.dmu.Unlock()
	p, err := a.plan(ctx)
	if err != nil {
		return nil
	}
	return netplan.NewIndex(&p.Sidecar).Downloads(held, a.o.Now())
}

func steerApps(ctx context.Context, c *deviceapi.Client, plan netplan.Plan) ([]deviceapi.NetAppChoice, error) {
	setDefault := func() error {
		_, err := c.NetDefaultSet(ctx, plan.Default, false)
		return step("net.default.set", err)
	}
	if plan.Default != routing.ExitDirect {
		if err := setDefault(); err != nil {
			return nil, err
		}
	}
	left, err := setInstalled(ctx, c, plan, plan.Apps)
	if err == nil && plan.Default == routing.ExitDirect && !slices.ContainsFunc(left, routed) {
		err = setDefault()
	}
	return left, err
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

func (a *Applier) plan(ctx context.Context) (netplan.Plan, error) {
	if _, err := a.o.Network.PeekRecord(ctx); err != nil {
		return netplan.Plan{}, err
	}
	var features []string
	if fd, ok := a.glance(ctx); ok {
		features = fd.Features
	}
	in, err := a.policy(ctx)
	if err == nil {
		in, _, err = a.input(ctx, in, dryToken, features, true)
	}
	if err != nil {
		return netplan.Plan{}, err
	}
	return compile(in)
}

func (a *Applier) Test(ctx context.Context, c netplan.Conn) (netplan.Decision, error) {
	p, err := a.plan(ctx)
	if err != nil {
		return netplan.Decision{}, err
	}
	if c.Time.IsZero() {
		c.Time = a.o.Now()
	}
	ix := netplan.NewIndex(&p.Sidecar)
	if ix.Own(c.Packages) {
		return netplan.Decision{Exit: routing.ExitDirect, Wanted: routing.ExitDirect, Index: -1, Source: netplan.SourcePhone, Packages: c.Packages}, nil
	}
	return ix.Decide(c), nil
}

func (a *Applier) Steered(ctx context.Context, pkg string) (string, bool, error) {
	p, err := a.plan(ctx)
	if err != nil {
		return "", false, err
	}
	base, user, ok := deviceapi.ParseAppTarget(pkg)
	if !ok {
		return "", false, network.ErrPackage
	}
	targets := []string{pkg}
	uid := user * 100000
	for _, u := range p.Sidecar.UIDs {
		if u.UID/100000 == user && slices.Contains(u.Packages, base) {
			uid = u.UID
			targets = make([]string, len(u.Packages))
			for i, up := range u.Packages {
				targets[i] = deviceapi.FormatAppTarget(up, user)
			}
			break
		}
	}
	ix := netplan.NewIndex(&p.Sidecar)
	if ix.Own(targets) {
		return routing.ExitDirect, false, nil
	}
	d := ix.Decide(netplan.Conn{UID: uid, Packages: targets, Time: a.o.Now()})
	steered := slices.ContainsFunc(p.Apps, func(c deviceapi.NetAppChoice) bool {
		return c.UID/100000 == user && slices.ContainsFunc(targets, func(t string) bool {
			tp, _, _ := deviceapi.ParseAppTarget(t)
			return tp == c.Package
		}) && routed(c)
	})
	return d.Exit, steered || ix.MayLeaveDirect(targets), nil
}

// noteAway remembers that the phone's machine is away, so that what waited for it counts as waiting until it is applied.
func (a *Applier) noteAway(ctx context.Context) {
	if a.o.Machines == nil {
		return
	}
	if site, err := a.o.Machines.Site(ctx); err == nil && site.Away {
		a.setWaited(site.Machine)
	}
}

func (a *Applier) setWaited(machine string) {
	a.kmu.Lock()
	defer a.kmu.Unlock()
	a.waited = machine
}

// Waits is the id of the phone's machine while it is away, and after that until the plan of now is there.
func (a *Applier) Waits(ctx context.Context) string {
	if a.o.Machines != nil {
		if site, _ := a.o.Machines.Site(ctx); site.Away || site.Machine != "" && site.Machine == a.waitedFor() {
			return site.Machine
		}
	}
	return ""
}

func (a *Applier) Status(ctx context.Context) (Status, error) {
	behind := a.behind()
	rec, err := a.o.Network.PeekRecord(ctx)
	if err != nil {
		return Status{}, err
	}
	if behind {
		rec.Generation = max(rec.Generation, rec.Applied+1)
	}
	st := Status{Generation: rec.Generation, Applied: rec.Applied, Error: rec.Error, Held: []string{}, Features: []string{}, Warnings: rec.Warnings, AppliedAt: rec.AppliedAt}
	st.Waits = a.Waits(ctx)
	if fd, ok := a.glance(ctx); ok {
		st.Features = slices.Clone(fd.Features)
	}
	a.d.dmu.Lock()
	st.Held = append(st.Held, a.d.held...)
	a.d.dmu.Unlock()
	st.Downloads = a.downloads(ctx, st.Features)
	return st, nil
}

func (a *Applier) Health() []exits.Health {
	if a.o.Pool == nil {
		return []exits.Health{}
	}
	return a.o.Pool.Health()
}

type LAN struct {
	Mode      string   `json:"mode" enum:"auto,off,custom"`
	Detected  []string `json:"detected" doc:"What auto keeps apps from: every private range when Popcan runs in a container, else the private subnets of the server's own interfaces without container bridges and the devices' network"`
	Applied   []string `json:"applied" doc:"The subnets sent to devices with net.isolation.set and added to the sidecars' guard"`
	Container bool     `json:"container" doc:"Popcan runs in a container, so the host's own networks are not visible and auto means every private range"`
}

func (a *Applier) LAN(ctx context.Context) (LAN, error) {
	s, err := a.o.Network.Safety(ctx)
	if err != nil {
		return LAN{}, err
	}
	around, _ := a.networks(ctx)
	detected := around.Home
	return LAN{Mode: s.LANMode(), Detected: prefixStrings(detected), Applied: prefixStrings(s.LANPrefixes(detected)), Container: a.o.Container}, nil
}

func prefixStrings(in []netip.Prefix) []string {
	out := make([]string, 0, len(in))
	for _, p := range in {
		out = append(out, p.String())
	}
	return out
}

func (a *Applier) Probe(ctx context.Context, exit string) (time.Duration, error) {
	if a.o.Pool == nil {
		return 0, ErrNoPool
	}
	return a.o.Pool.Probe(ctx, exit)
}

func (a *Applier) Throughput(ctx context.Context, exit string) (exitspeed.Throughput, error) {
	if a.o.Pool == nil {
		return exitspeed.Throughput{}, ErrNoPool
	}
	select {
	case a.speed <- struct{}{}:
		defer func() { <-a.speed }()
	default:
		return exitspeed.Throughput{}, ErrBusy
	}
	list, err := a.o.Network.Exits(ctx)
	if err != nil {
		return exitspeed.Throughput{}, err
	}
	i := slices.IndexFunc(list, func(e network.Exit) bool { return e.ID == exit })
	if i < 0 {
		return exitspeed.Throughput{}, exits.ErrUnknown
	}
	resolvers := []netip.Addr{}
	for _, d := range exitDNS(list[i]) {
		if ip, err := netip.ParseAddr(d); err == nil {
			resolvers = append(resolvers, ip)
		}
	}
	down, up := exitspeed.DefaultDownload, exitspeed.DefaultUpload
	if a.o.SpeedTest != nil {
		down, up = a.o.SpeedTest(ctx)
	}
	return exitspeed.Run(ctx, exitspeed.Options{
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return a.o.Pool.Dial(ctx, exit, network, addr)
		},
		Resolvers: resolvers,
		Download:  down,
		Upload:    up,
		Now:       a.o.Now,
	})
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

func (a *Applier) Ingest(ev traffic.Event) {
	n := a.o.Network
	switch {
	case ev.Flow != nil:
		f := *ev.Flow
		f.Work = ""
		if a.o.WorkOf != nil && f.Package != "" {
			f.Work = a.o.WorkOf(f.Package)
		}
		n.AddFlow(f)
	case ev.DNS != nil:
		n.RecordDNS(*ev.DNS)
	case ev.Alert != nil:
		al := ev.Alert
		var pinned bool
		switch {
		case al.Upstream:
			pinned = n.Pins.Upstream(al.Package, al.Host)
		case al.Closed:
			pinned = n.Pins.Closed(al.Package, al.Host)
		default:
			pinned = n.Pins.Alert(al.Package, al.Host, al.Code)
		}
		if pinned {
			a.Kick()
		}
	case ev.Health != nil:
		if ev.Health.Part == "config" && (!ev.Health.Up || ev.Health.Generation == 0) {
			a.Force()
		}
		if a.d.listener(ev.Health.Part, ev.Health.Up) {
			a.Force()
		}
	}
}

func (a *Applier) Force() {
	a.d.dmu.Lock()
	a.d.fp = ""
	a.d.force++
	a.d.dmu.Unlock()
	a.Kick()
}

func (a *Applier) Available(data json.RawMessage) {
	av, err := deviceapi.DecodeNetAvailable(data)
	if err != nil {
		return
	}
	d := &a.d
	if held, err := deviceapi.DecodeNetHeld(data); err == nil {
		d.setFetchers(held)
	}
	d.dmu.Lock()
	changed := d.loaded && d.available != av
	if changed {
		d.available = av
	}
	d.dmu.Unlock()
	if changed {
		a.Force()
	}
}

func (a *Applier) tellProfiles() {
	d := &a.d
	users := []int{}
	d.dmu.Lock()
	for _, u := range d.uids {
		users = append(users, u.UID/100000)
	}
	slices.Sort(users)
	users = slices.Compact(users)
	same := d.users != nil && slices.Equal(users, d.users)
	d.users = users
	d.dmu.Unlock()
	if !same && a.o.Profiles != nil {
		a.o.Profiles()
	}
}

func (a *Applier) UIDs(data json.RawMessage) {
	e, err := deviceapi.DecodeNetUIDsEvent(data)
	if err != nil {
		return
	}
	d := &a.d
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
		user := u.UID / 100000
		for _, p := range u.Packages {
			added[deviceapi.FormatAppTarget(p, user)] = true
		}
	}
	for i := range d.uids {
		user := d.uids[i].UID / 100000
		d.uids[i].Packages = slices.DeleteFunc(slices.Clone(d.uids[i].Packages), func(p string) bool {
			return added[deviceapi.FormatAppTarget(p, user)]
		})
	}
	d.uids = slices.DeleteFunc(d.uids, func(u netplan.UID) bool { return len(u.Packages) == 0 })
	for _, u := range toUIDs(e.Added) {
		if len(d.uids) < netplan.MaxUIDs {
			d.uids = append(d.uids, u)
		}
	}
	d.dmu.Unlock()
	a.tellProfiles()
	a.Kick()
}

func (a *Applier) Connected() {
	d := &a.d
	d.dmu.Lock()
	d.loaded, d.fp, d.caSHA, d.users = false, "", "", nil
	d.force++
	d.dmu.Unlock()
	a.Kick()
}
