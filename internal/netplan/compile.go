package netplan

import (
	"cmp"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

type Features struct {
	DNSSteering    bool
	Windows        bool
	KernelDNS      bool
	PendingChoices bool
}

type Exit struct {
	ID      string
	Enabled bool
	DNS     []string
}

type Input struct {
	Generation uint64
	APIPort    int
	Guard      []netip.Prefix
	LAN        []netip.Prefix
	Location   string
	Now        time.Time
	Features   Features
	DNS        routing.DNS
	DNSAll     bool
	Safety     routing.Safety
	Rules      routing.Rules
	Exits      []Exit
	AppExits   map[string]string
	// Strict are the packages of AppExits that stay cut off while their exit is not there, whatever the kill switch says.
	Strict   map[string]bool
	Policies []traffic.AppPolicy
	// Capture decrypts every app without a choice of its own in Policies.
	Capture    bool
	Windows    []traffic.Window
	Pins       []traffic.Pin
	UIDs       []UID
	CertPEM    []byte
	KeyPEM     []byte
	Egress     Egress
	Blocklists map[string]string
}

type Plan struct {
	Routes      []deviceapi.Route
	Mitm        deviceapi.Mitm
	Default     string
	Apps        []deviceapi.NetAppChoice
	Pending     []deviceapi.NetAppChoice
	Stored      bool
	DNS         *deviceapi.NetDNS
	Isolation   []int
	LAN         []string
	CAPEM       []byte
	MitmWindows []MitmWindow
	Sidecar     Sidecar
}

type MitmWindow struct {
	Packages   []string
	User       int
	DurationMs int64
}

func Compile(in Input) (Plan, error) {
	s := Sidecar{
		Version:    Version,
		Generation: in.Generation,
		Location:   in.Location,
		Listeners:  Listeners{TCP: PortTCP, DNS: PortDNS, RouteDNS: PortRouteDNS, Mitm: PortMitm},
		Egress:     in.Egress,
		KillSwitch: in.Safety.KillSwitch,
		Rules:      routing.Rules{Default: in.Rules.Default, Rules: slices.Clone(in.Rules.Rules)},
		UIDs:       sortedUIDs(in.UIDs),
		Apps:       []AppExit{},
		Exits:      []string{},
		Guard:      compileGuard(append(slices.Clone(in.Guard), in.LAN...)),
	}
	if s.Rules.Rules == nil {
		s.Rules.Rules = []routing.Rule{}
	}
	for _, e := range in.Exits {
		if e.Enabled {
			s.Exits = append(s.Exits, e.ID)
		}
	}
	slices.Sort(s.Exits)
	for p, e := range in.AppExits {
		s.Apps = append(s.Apps, AppExit{Package: p, Exit: e, Strict: in.Strict[p]})
	}
	slices.SortFunc(s.Apps, func(a, b AppExit) int { return cmp.Compare(a.Package, b.Package) })
	s.DNS = compileDNS(in)
	mitm, windows, off := compileMitm(in)
	s.Mitm = mitm
	if err := s.Validate(); err != nil {
		return Plan{}, err
	}

	ix := NewIndex(&s)
	p := Plan{
		Routes:      []deviceapi.Route{{ID: RouteID, TCP: PortTCP, DNS: PortRouteDNS}},
		Mitm:        deviceapi.Mitm{TCP: PortMitm, Ports: []int{80, 443}},
		Default:     routing.ExitDirect,
		Apps:        []deviceapi.NetAppChoice{},
		Isolation:   IsolationPorts(in.APIPort),
		LAN:         lanSubnets(in.LAN),
		CAPEM:       s.Mitm.CertPEM,
		MitmWindows: windows,
		Sidecar:     s,
	}
	mapped := s.targets()
	p.MitmWindows = slices.DeleteFunc(p.MitmWindows, func(w MitmWindow) bool {
		return !in.Features.Windows || !slices.ContainsFunc(w.Packages, func(pkg string) bool { return mapped[deviceapi.FormatAppTarget(pkg, w.User)] })
	})
	if in.Features.DNSSteering && in.Features.KernelDNS {
		p.DNS = &deviceapi.NetDNS{Port: PortDNS, All: in.DNSAll}
	}
	modes := map[string]traffic.Mode{}
	for _, a := range s.Mitm.Apps {
		modes[a.Package] = a.Mode
	}
	never := map[string]bool{}
	for _, pkg := range s.Mitm.Never {
		never[pkg] = true
	}
	pkgMode := func(target string) (traffic.Mode, bool) {
		if m, ok := modes[target]; ok {
			return m, true
		}
		if never[target] || off[target] {
			return traffic.Never, true
		}
		if base, user, ok := deviceapi.ParseAppTarget(target); ok && user > 0 {
			if m, ok := modes[base]; ok {
				return m, true
			}
			if never[base] || off[base] {
				return traffic.Never, true
			}
		}
		if s.Mitm.Default == traffic.Always {
			return traffic.Always, true
		}
		return traffic.Never, false
	}
	choice := func(pkgs []string, user int, route string) deviceapi.NetAppChoice {
		mode := traffic.Never
		for _, pkg := range pkgs {
			m, ok := pkgMode(deviceapi.FormatAppTarget(pkg, user))
			if ok && (mode == traffic.Never || m == traffic.Always) {
				mode = m
			}
		}
		mitm := mode != traffic.Never
		c := deviceapi.NetAppChoice{Package: pkgs[0], User: user, Route: &route, Mitm: &mitm}
		if mitm && in.Features.Windows {
			d := "always"
			if mode == traffic.Task {
				d = "window"
			}
			c.Decrypt = &d
		}
		return c
	}
	for _, u := range s.UIDs {
		user := u.UID / 100000
		targets := make([]string, len(u.Packages))
		for i, pkg := range u.Packages {
			targets[i] = deviceapi.FormatAppTarget(pkg, user)
		}
		route := routing.ExitDirect
		own := slices.Contains(u.Packages, deviceapi.SystemApp)
		if !own && ix.MayLeaveDirect(targets) {
			route = RouteID
		}
		c := choice(u.Packages, user, route)
		if own {
			c.Mitm, c.Decrypt = new(false), nil
		}
		c.UID = u.UID
		p.Apps = append(p.Apps, c)
	}
	missing := slices.DeleteFunc(pending(&s, ix, mapped), func(pkg string) bool { return in.Features.PendingChoices && !validAppTarget(pkg) })
	p.Stored = in.Features.PendingChoices && len(p.Apps)+len(missing) <= deviceapi.MaxNetChoices
	unstorable := false
	if p.Stored {
		p.Pending = []deviceapi.NetAppChoice{}
		for _, pkg := range missing {
			base, user, _ := deviceapi.ParseAppTarget(pkg)
			if !deviceapi.StorablePackage(base) {
				unstorable = true
				continue
			}
			p.Pending = append(p.Pending, choice([]string{base}, user, RouteID))
		}
	}
	if ix.MayLeaveDirect(nil) || unstorable || (!p.Stored && len(missing) > 0) {
		p.Default = RouteID
	}
	return p, nil
}

func (s *Sidecar) targets() map[string]bool {
	targets := map[string]bool{}
	for _, u := range s.UIDs {
		user := u.UID / 100000
		for _, p := range u.Packages {
			targets[deviceapi.FormatAppTarget(p, user)] = true
		}
	}
	return targets
}

func (s *Sidecar) ExitsWithoutDNS() []string {
	if slices.ContainsFunc(slices.Concat(s.DNS.Upstreams, s.DNS.Fallback), func(u Upstream) bool { return u.Protocol == "plain" || u.Protocol == "dot" }) {
		return []string{}
	}
	used := map[string]bool{s.Rules.Default: true}
	for _, a := range s.Apps {
		used[a.Exit] = true
	}
	for _, r := range s.Rules.Rules {
		if r.Enabled {
			used[r.Exit] = true
		}
	}
	if s.DNS.VPNDNS {
		for _, e := range s.DNS.ExitDNS {
			delete(used, e.Exit)
		}
	}
	out := []string{}
	for _, e := range s.Exits {
		if used[e] {
			out = append(out, e)
		}
	}
	return out
}

// pending are the protected apps that are not there, the copies a profile may get among them.
func pending(s *Sidecar, ix *Index, mapped map[string]bool) []string {
	out := []string{}
	profiles := map[int]bool{}
	for _, u := range s.UIDs {
		if user := u.UID / 100000; user > 0 {
			profiles[user] = true
		}
	}
	add := func(target string) {
		if !mapped[target] {
			out = append(out, target)
		}
		base, user, ok := deviceapi.ParseAppTarget(target)
		if !ok || user > 0 {
			return
		}
		for u := range profiles {
			if t := deviceapi.FormatAppTarget(base, u); !mapped[t] && ix.MayLeaveDirect([]string{t}) {
				out = append(out, t)
			}
		}
	}
	for _, a := range s.Apps {
		if a.Exit != routing.ExitDirect {
			add(a.Package)
		}
	}
	for _, r := range s.Rules.Rules {
		if !r.Enabled || r.Exit == routing.ExitDirect {
			continue
		}
		for _, c := range r.Conditions {
			if c.Kind == "app" {
				add(c.Value)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func lanSubnets(in []netip.Prefix) []string {
	out := []string{}
	for _, p := range compileGuard(in) {
		if len(out) == MaxLAN {
			break
		}
		if p.Addr().Is6() && p.Bits() < deviceBits6 {
			continue
		}
		out = append(out, p.String())
	}
	return out
}

func compileGuard(in []netip.Prefix) []netip.Prefix {
	out := []netip.Prefix{}
	for _, p := range in {
		if p.IsValid() {
			out = append(out, p.Masked())
		}
	}
	slices.SortFunc(out, func(a, b netip.Prefix) int {
		return cmp.Or(a.Addr().Compare(b.Addr()), cmp.Compare(a.Bits(), b.Bits()))
	})
	return slices.Compact(out)
}

func sortedUIDs(in []UID) []UID {
	out := make([]UID, 0, len(in))
	for _, u := range in {
		pk := slices.Clone(u.Packages)
		slices.Sort(pk)
		out = append(out, UID{UID: u.UID, Packages: slices.Compact(pk)})
	}
	slices.SortFunc(out, func(a, b UID) int { return cmp.Compare(a.UID, b.UID) })
	return out
}

func resolverFor(in Input) routing.Resolver {
	id := in.DNS.Resolver
	for _, r := range routing.Resolvers {
		if r.ID == id {
			return r
		}
	}
	return routing.Resolvers[0]
}

func plain(servers []string) []Upstream {
	out := []Upstream{}
	for _, s := range servers {
		if _, err := netip.ParseAddr(s); err == nil {
			out = append(out, Upstream{Protocol: "plain", Addr: s})
		}
	}
	return out
}

func compileDNS(in Input) DNS {
	d := DNS{Fallback: []Upstream{}, Blocklists: []BlocklistRef{}, Allow: slices.Clone(in.DNS.Allow), VPNDNS: in.Safety.VPNDNS, ExitDNS: []ExitDNS{}}
	if d.Allow == nil {
		d.Allow = []string{}
	}
	slices.Sort(d.Allow)
	r := resolverFor(in)
	switch {
	case r.ID == "custom" && in.DNS.Resolver == "custom":
		for _, s := range in.DNS.Custom {
			if u, err := url.Parse(s); err == nil && u.Scheme == "https" {
				d.Upstreams = append(d.Upstreams, Upstream{Protocol: "doh", URL: s})
			}
		}
		d.Upstreams = append(d.Upstreams, plain(in.DNS.Custom)...)
	case r.ID == "default" || r.ID == "custom":
		d.Upstreams = []Upstream{{Protocol: "system"}}
	case in.DNS.Protocol == "doh" && r.DoH != "":
		d.Upstreams = []Upstream{{Protocol: "doh", URL: r.DoH}}
		if in.DNS.Fallback {
			d.Fallback = plain(r.Servers)
		}
	case in.DNS.Protocol == "dot" && r.DoT != "":
		for _, s := range r.Servers {
			d.Upstreams = append(d.Upstreams, Upstream{Protocol: "dot", Addr: s, ServerName: r.DoT})
		}
		if in.DNS.Fallback {
			d.Fallback = plain(r.Servers)
		}
	default:
		d.Upstreams = plain(r.Servers)
	}
	if len(d.Upstreams) == 0 {
		d.Upstreams = []Upstream{{Protocol: "system"}}
	}
	on := map[string]bool{"ads": in.DNS.Blocks.Ads, "malware": in.DNS.Blocks.Malware, "adult": in.DNS.Blocks.Adult}
	for _, id := range Blocklists {
		if h, ok := in.Blocklists[id]; ok && on[id] {
			d.Blocklists = append(d.Blocklists, BlocklistRef{ID: id, SHA256: strings.ToLower(h)})
		}
	}
	for _, e := range in.Exits {
		if e.Enabled && len(plain(e.DNS)) > 0 {
			sv := []string{}
			for _, u := range plain(e.DNS) {
				sv = append(sv, u.Addr)
			}
			d.ExitDNS = append(d.ExitDNS, ExitDNS{Exit: e.ID, Servers: sv[:min(len(sv), 4)]})
		}
	}
	slices.SortFunc(d.ExitDNS, func(a, b ExitDNS) int { return cmp.Compare(a.Exit, b.Exit) })
	return d
}

func compilePins(in []traffic.Pin) []Pin {
	in = slices.Clone(in)
	slices.SortFunc(in, func(a, b traffic.Pin) int {
		return cmp.Or(b.Since.Compare(a.Since), cmp.Compare(a.Package, b.Package), cmp.Compare(a.Host, b.Host), cmp.Compare(a.Reason, b.Reason))
	})
	out := []Pin{}
	seen := map[[2]string]bool{}
	for _, p := range in {
		host := traffic.PinHost(p.Host, "")
		k := [2]string{p.Package, host}
		if len(out) == MaxPins || host == "" || !validAppTarget(p.Package) || seen[k] {
			continue
		}
		seen[k] = true
		pin := Pin{Package: p.Package, Host: host}
		if p.Reason == traffic.ReasonUpstream {
			pin.Reason = p.Reason
		}
		out = append(out, pin)
	}
	slices.SortFunc(out, func(a, b Pin) int { return cmp.Or(cmp.Compare(a.Package, b.Package), cmp.Compare(a.Host, b.Host)) })
	return out
}

func compileMitm(in Input) (Mitm, []MitmWindow, map[string]bool) {
	m := Mitm{Apps: []Decrypt{}, Windows: []Window{}, Pins: []Pin{}}
	modes := map[string]traffic.Mode{}
	off := map[string]bool{}
	for _, ap := range in.Policies {
		if ap.Default || !validAppTarget(ap.Package) {
			continue
		}
		if ap.Consent && (ap.Mode == traffic.Always || ap.Mode == traffic.Task) {
			if cur, ok := modes[ap.Package]; !ok || cur == traffic.Task {
				modes[ap.Package] = ap.Mode
			}
		} else {
			off[ap.Package] = true
		}
	}
	if _, on := modes[traffic.Browser]; !on {
		off[traffic.Browser] = true
	}
	if in.Capture {
		m.Default = traffic.Always
		for pkg := range off {
			if _, on := modes[pkg]; !on && validAppTarget(pkg) {
				m.Never = append(m.Never, pkg)
			}
		}
		slices.Sort(m.Never)
		if len(m.Never) > MaxAppExits {
			m.Default, m.Never = "", nil
		}
	}
	for pkg, mode := range modes {
		m.Apps = append(m.Apps, Decrypt{Package: pkg, Mode: mode})
	}
	slices.SortFunc(m.Apps, func(a, b Decrypt) int { return cmp.Compare(a.Package, b.Package) })
	until := map[string]time.Time{}
	limit := in.Now.Add(MaxWindow)
	ends := slices.Clone(in.Windows)
	slices.SortFunc(ends, func(a, b traffic.Window) int {
		return cmp.Or(b.Until.Compare(a.Until), cmp.Compare(a.Package, b.Package))
	})
	for _, w := range ends {
		if _, again := until[w.Package]; !validAppTarget(w.Package) || !again && len(until) == MaxWindows {
			continue
		}
		_, own := modes[w.Package]
		if !own && !off[w.Package] {
			if base, user, ok := deviceapi.ParseAppTarget(w.Package); ok && user > 0 {
				_, own = modes[base]
			}
		}
		if w.Until.After(in.Now) && (own || m.Default != "") {
			u := w.Until
			if u.After(limit) {
				u = limit
			}
			if u.After(until[w.Package]) {
				until[w.Package] = u
			}
		}
	}
	for pkg, u := range until {
		m.Windows = append(m.Windows, Window{Package: pkg, Until: u.UTC()})
	}
	slices.SortFunc(m.Windows, func(a, b Window) int { return cmp.Compare(a.Package, b.Package) })
	windows := []MitmWindow{}
	for target, u := range until {
		pkg, user, _ := deviceapi.ParseAppTarget(target)
		windows = append(windows, MitmWindow{Packages: []string{pkg}, User: user, DurationMs: u.Sub(in.Now).Milliseconds()})
	}
	for _, u := range in.UIDs {
		user := u.UID / 100000
		if user == 0 {
			continue
		}
		for _, pkg := range u.Packages {
			end, open := until[pkg]
			if _, own := until[deviceapi.FormatAppTarget(pkg, user)]; open && !own {
				windows = append(windows, MitmWindow{Packages: []string{pkg}, User: user, DurationMs: end.Sub(in.Now).Milliseconds()})
			}
		}
	}
	slices.SortFunc(windows, func(a, b MitmWindow) int {
		return cmp.Or(cmp.Compare(a.Packages[0], b.Packages[0]), cmp.Compare(a.User, b.User))
	})
	m.Pins = compilePins(in.Pins)
	if len(m.Apps) > 0 || len(m.Windows) > 0 || m.Default != "" {
		m.CertPEM, m.KeyPEM = in.CertPEM, in.KeyPEM
	}
	return m, windows, off
}
