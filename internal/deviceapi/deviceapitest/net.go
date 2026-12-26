package deviceapitest

import (
	"bytes"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	RouteDirect = "direct"

	netMaxRoutes    = 16
	netMaxItems     = 500
	netMaxChoices   = 4096
	netMaxList      = 50
	netMaxMitmPorts = 16
	netMaxWindowMs  = 30 * 60 * 1000
	firstAppUID     = 10000
	lastAppUID      = 19999
	firstInstallUID = 10200
	perUser         = 100000
)

var netSenders = []string{"com.android.providers.downloads", "com.android.systemui"}

var netRouteID = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

type NetChoice struct {
	Route   *string
	Mitm    *bool
	Decrypt *string
	DNS     *bool
}

type NetDefault = deviceapi.NetDefault

type NetStep struct {
	Method  string
	Routes  map[int]string
	Default string
	NewApps string
	UIDs    []deviceapi.NetUID
	Stored  map[string]string
}

const RouteReject = "reject"

// Route is the way of an app, named as deviceapi.FormatAppTarget writes it.
func (s NetStep) Route(pkg string) string {
	base, user, _ := deviceapi.ParseAppTarget(pkg)
	for _, u := range s.UIDs {
		if u.UID/perUser == user && slices.Contains(u.Packages, base) {
			return s.Routes[u.UID]
		}
	}
	later := s.Default
	if r, ok := s.Stored[pkg]; ok {
		later = r
	}
	first := s.Default
	if s.NewApps == deviceapi.NewAppsReject {
		first = RouteReject
	}
	if first == RouteDirect || later == RouteDirect {
		return RouteDirect
	}
	return later
}

type Net struct{ s *Server }

type netState struct {
	deviceapi.NetState
	Available deviceapi.NetAvailable `json:"available"`
}

func ServeNet(s *Server, uids []deviceapi.NetUID, available deviceapi.NetAvailable) *Net {
	s.Update(func(st *State) {
		st.NetUIDs, st.NetAvailable, st.NetSubnets = slices.Clone(uids), available, nil
		st.NetDefault, st.NetChoices, st.Net = NetDefault{Route: RouteDirect}, nil, deviceapi.NetState{}
	})
	return &Net{s: s}
}

func userKey(user int, name string) string {
	if user == 0 {
		return name
	}
	return strconv.Itoa(user) + ":" + name
}

func splitKey(key string) (int, string) {
	if head, rest, ok := strings.Cut(key, ":"); ok {
		if user, err := strconv.Atoi(head); err == nil {
			return user, rest
		}
	}
	return 0, key
}

func keyTarget(key string) string {
	user, name := splitKey(key)
	return deviceapi.FormatAppTarget(name, user)
}

func sharedKey(key string) bool {
	_, name := splitKey(key)
	return strings.HasPrefix(name, "shared:")
}

func netKey(u deviceapi.NetUID) string {
	if u.SharedUserID != "" {
		return userKey(u.UID/perUser, "shared:"+u.SharedUserID)
	}
	return userKey(u.UID/perUser, u.Packages[0])
}

func netMember(u deviceapi.NetUID, key string) bool {
	user, name := splitKey(key)
	return u.UID/perUser == user && slices.Contains(u.Packages, name)
}

func netAppUID(uid int) bool {
	app := uid % perUser
	return uid >= firstAppUID && deviceapi.ValidProfileUser(uid/perUser) && app >= firstAppUID && app <= lastAppUID
}

func (st *State) netUID(uid int) (deviceapi.NetUID, bool) {
	for _, u := range st.NetUIDs {
		if u.UID == uid {
			return u, true
		}
	}
	return deviceapi.NetUID{}, false
}

func (st *State) netPackage(pkg string, user int) (int, bool) {
	for _, u := range st.NetUIDs {
		if u.UID/perUser == user && slices.Contains(u.Packages, pkg) {
			return u.UID, true
		}
	}
	return 0, false
}

func (st *State) netDefault() NetDefault {
	if st.NetDefault.Route == "" {
		return NetDefault{Route: RouteDirect, Mitm: st.NetDefault.Mitm}
	}
	return st.NetDefault
}

func (st *State) hasRoute(id string) bool {
	return id == RouteDirect || slices.ContainsFunc(st.Net.Routes, func(r deviceapi.Route) bool { return r.ID == id })
}

func (st *State) steers(def NetDefault, choices map[string]NetChoice) bool {
	if def.Route != RouteDirect || def.Mitm || st.Net.DNS != nil {
		return true
	}
	for _, c := range choices {
		if (c.Route != nil && *c.Route != RouteDirect) || (c.Mitm != nil && *c.Mitm) {
			return true
		}
	}
	return false
}

func (st *State) pending() bool { return slices.Contains(st.Features, "pendingChoices") }

func (st *State) resolve(c NetChoice) NetChoice {
	def := st.netDefault()
	r, m, d, dns := def.Route, def.Mitm, "always", true
	if c.Route != nil {
		r = *c.Route
	}
	if c.Mitm != nil {
		m = *c.Mitm
	}
	if c.Decrypt != nil {
		d = *c.Decrypt
	}
	if c.DNS != nil {
		dns = *c.DNS
	}
	return NetChoice{Route: &r, Mitm: &m, Decrypt: &d, DNS: &dns}
}

func (st *State) merged(u deviceapi.NetUID) (NetChoice, bool) {
	key := netKey(u)
	own, hasOwn := st.NetChoices[key]
	if !st.pending() || u.SharedUserID == "" {
		return own, false
	}
	var cands []NetChoice
	if hasOwn {
		cands = append(cands, st.resolve(own))
	}
	missing, members := false, 0
	for _, p := range slices.Sorted(slices.Values(u.Packages)) {
		if c, ok := st.NetChoices[userKey(u.UID/perUser, p)]; ok {
			cands = append(cands, st.resolve(c))
			members++
		} else {
			missing = true
		}
	}
	if members == 0 {
		return own, false
	}
	if !hasOwn && missing {
		cands = append(cands, st.resolve(NetChoice{}))
	}
	route, mitm, decrypt, dns := RouteDirect, false, "window", false
	for _, c := range cands {
		if route == RouteDirect && *c.Route != RouteDirect {
			route = *c.Route
		}
		mitm = mitm || *c.Mitm
		if *c.Decrypt == "always" {
			decrypt = "always"
		}
		dns = dns || *c.DNS
	}
	return NetChoice{Route: &route, Mitm: &mitm, Decrypt: &decrypt, DNS: &dns}, true
}

func (st *State) choice(key string) NetChoice {
	for _, u := range st.NetUIDs {
		if netKey(u) == key || (st.pending() && netMember(u, key)) {
			c, _ := st.merged(u)
			return c
		}
	}
	return st.NetChoices[key]
}

func (st *State) installed(key string) bool {
	if sharedKey(key) {
		return slices.ContainsFunc(st.NetUIDs, func(u deviceapi.NetUID) bool { return netKey(u) == key })
	}
	user, name := splitKey(key)
	_, ok := st.netPackage(name, user)
	return ok
}

func (st *State) newApps() string {
	def := st.netDefault()
	for k, c := range st.NetChoices {
		r := st.resolve(c)
		if !st.installed(k) && ((*r.Route != RouteDirect && def.Route == RouteDirect) || (*r.Mitm && !def.Mitm)) {
			return deviceapi.NewAppsReject
		}
	}
	return deviceapi.NewAppsDefault
}

func (st *State) netApp(key string) deviceapi.NetApp {
	def, c := st.netDefault(), st.choice(key)
	a := deviceapi.NetApp{Route: def.Route, Mitm: def.Mitm, Decrypt: "always"}
	if c.Route != nil {
		a.Route = *c.Route
	}
	if c.Mitm != nil {
		a.Mitm = *c.Mitm
	}
	if c.Decrypt != nil {
		a.Decrypt = *c.Decrypt
	}
	for _, u := range st.NetUIDs {
		if netKey(u) == key && slices.Contains(u.Packages, deviceapi.SystemApp) {
			a.Route, a.Mitm = RouteDirect, false
		}
	}
	a.DNS = st.Net.DNS != nil && a.Route == RouteDirect && (c.DNS == nil || *c.DNS)
	for _, u := range st.NetUIDs {
		if netKey(u) == key || (st.pending() && netMember(u, key)) {
			a.UID, a.Packages = u.UID, slices.Clone(u.Packages)
		}
	}
	user, name := splitKey(key)
	a.User = user
	if !sharedKey(key) {
		a.Package = name
	}
	a.Decrypting = a.Mitm && (a.Decrypt == "always" || slices.ContainsFunc(a.Packages, func(p string) bool { return st.MitmWindows[deviceapi.FormatAppTarget(p, user)] > 0 }))
	return a
}

func (st *State) netRoutes() map[int]string {
	out := map[int]string{}
	for _, u := range st.NetUIDs {
		out[u.UID] = st.netApp(netKey(u)).Route
	}
	return out
}

func (s *Server) netView() netState {
	st := &s.st
	st.Net.Apps = []deviceapi.NetApp{}
	for _, k := range slices.Sorted(maps.Keys(st.NetChoices)) {
		st.Net.Apps = append(st.Net.Apps, st.netApp(k))
	}
	if st.Net.Routes == nil {
		st.Net.Routes = []deviceapi.Route{}
	}
	st.Net.Default = st.netDefault()
	st.Net.NewApps = ""
	if st.pending() {
		st.Net.NewApps = st.newApps()
	}
	st.Net.Held = st.held()
	return netState{NetState: st.Net, Available: st.NetAvailable}
}

func (st *State) held() []deviceapi.NetHeld {
	if !slices.Contains(st.Features, "netHeld") {
		return nil
	}
	out := []deviceapi.NetHeld{}
	byApp := slices.Contains(st.Features, "downloadsByApp")
	routes := st.netRoutes()
	on := st.pending() && st.newApps() == deviceapi.NewAppsReject
	for _, r := range routes {
		on = on || r != RouteDirect
	}
	for _, u := range st.NetUIDs {
		i := slices.IndexFunc(u.Packages, func(p string) bool { return slices.Contains(netSenders, p) })
		if i < 0 || byApp && u.Packages[i] == netSenders[0] {
			continue
		}
		if on && (byApp || routes[u.UID] == RouteDirect) {
			out = append(out, deviceapi.NetHeld{Package: u.Packages[i], UID: u.UID, User: u.UID / perUser})
		}
	}
	return out
}

func (s *Server) netStep(method string) {
	st := &s.st
	step := NetStep{Method: method, Routes: st.netRoutes(), Default: st.netDefault().Route, UIDs: slices.Clone(st.NetUIDs), Stored: map[string]string{}}
	if st.pending() {
		step.NewApps = st.newApps()
	}
	for k, c := range st.NetChoices {
		if !sharedKey(k) && !st.installed(k) {
			step.Stored[keyTarget(k)] = *st.resolve(c).Route
		}
	}
	s.netSteps = append(s.netSteps, step)
}

func (s *Server) netCommit(c *Call) (any, error) {
	v := s.netView()
	s.netStep(c.Method)
	c.After(func() { s.Emit(deviceapi.EventNetChanged, v) })
	return v, nil
}

func unsupported() error { return &deviceapi.Error{Code: "unsupported"} }

func netPort(p int) bool { return p >= 1 && p <= 65535 }

func isNull(b json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(b), []byte("null")) }

func (s *Server) netHandlers() {
	locked := func(f Handler) Handler {
		return func(c *Call) (any, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			return f(c)
		}
	}
	s.handlers["net.uids"] = func(*Call) (any, error) {
		s.mu.Lock()
		uids := append([]deviceapi.NetUID{}, s.st.NetUIDs...)
		hook := s.afterUIDs
		s.mu.Unlock()
		if hook != nil {
			hook()
		}
		return map[string]any{"uids": uids}, nil
	}
	s.handlers["net.state"] = locked(func(*Call) (any, error) { return s.netView(), nil })
	s.handlers["net.isolation.state"] = locked(func(*Call) (any, error) {
		return map[string]any{"applied": true, "subnets": append(append([]string{}, s.st.NetSubnets...), s.st.ExtraSubnets...), "extraSubnets": append([]string{}, s.st.ExtraSubnets...)}, nil
	})
	s.handlers["net.routes.set"] = locked(s.netRoutesSet)
	s.handlers["net.default.set"] = locked(s.netDefaultSet)
	s.handlers["net.apps.set"] = locked(s.netAppsSet)
	s.handlers["net.apps.clear"] = locked(func(c *Call) (any, error) {
		s.st.NetChoices = nil
		return s.netCommit(c)
	})
	s.handlers["net.dns.set"] = locked(s.netDNSSet)
	s.handlers["net.mitm.window"] = locked(s.netWindow)
	s.handlers["net.downloads.retry"] = locked(func(c *Call) (any, error) {
		var p struct {
			UIDs []int `json:"uids"`
		}
		if decode(c, &p) != nil || len(p.UIDs) == 0 || len(p.UIDs) > deviceapi.MaxDownloadsRetry {
			return nil, bad()
		}
		s.st.DownloadsRetried = append(s.st.DownloadsRetried, p.UIDs)
		return map[string]int{"started": len(p.UIDs)}, nil
	})
}

func decodeMitm(b json.RawMessage, cur *deviceapi.Mitm) (*deviceapi.Mitm, error) {
	if len(b) == 0 {
		return cur, nil
	}
	if isNull(b) {
		return nil, nil
	}
	m := &deviceapi.Mitm{}
	if json.Unmarshal(b, m) != nil || !netPort(m.TCP) || len(m.Ports) > netMaxMitmPorts ||
		slices.ContainsFunc(m.Ports, func(n int) bool { return !netPort(n) }) || (m.QUIC != "" && m.QUIC != "reject") {
		return nil, bad()
	}
	return m, nil
}

func (s *Server) netRoutesSet(c *Call) (any, error) {
	var p struct {
		Routes *[]deviceapi.Route `json:"routes"`
	}
	var raw map[string]json.RawMessage
	if decode(c, &p) != nil || decode(c, &raw) != nil || p.Routes == nil || len(*p.Routes) > netMaxRoutes {
		return nil, bad()
	}
	known := map[string]bool{RouteDirect: true}
	for _, r := range *p.Routes {
		if !netRouteID.MatchString(r.ID) || known[r.ID] || !netPort(r.TCP) || (r.UDP != 0 && !netPort(r.UDP)) || (r.DNS != 0 && !netPort(r.DNS)) || len(r.Proxy) > 256 {
			return nil, bad()
		}
		known[r.ID] = true
	}
	mitm, err := decodeMitm(raw["mitm"], s.st.Net.Mitm)
	if err != nil {
		return nil, err
	}
	def := s.st.netDefault()
	used, mitmUsed := []string{def.Route}, def.Mitm
	for _, ch := range s.st.NetChoices {
		if ch.Route != nil {
			used = append(used, *ch.Route)
		}
		mitmUsed = mitmUsed || (ch.Mitm != nil && *ch.Mitm)
	}
	if slices.ContainsFunc(used, func(id string) bool { return !known[id] }) || (mitm == nil && mitmUsed) {
		return nil, bad()
	}
	s.st.Net.Routes, s.st.Net.Mitm = *p.Routes, mitm
	return s.netCommit(c)
}

func (s *Server) netDefaultSet(c *Call) (any, error) {
	var p NetDefault
	if decode(c, &p) != nil || p.Route == "" || !s.st.hasRoute(p.Route) || (p.Mitm && s.st.Net.Mitm == nil) {
		return nil, bad()
	}
	if s.st.steers(p, s.st.NetChoices) && !s.st.NetAvailable.Redirect {
		return nil, unsupported()
	}
	s.st.NetDefault = p
	return s.netCommit(c)
}

func setField[T any](raw map[string]json.RawMessage, key string, dst **T, ok func(T) bool) error {
	b, has := raw[key]
	if !has {
		return nil
	}
	if isNull(b) {
		*dst = nil
		return nil
	}
	var v T
	if json.Unmarshal(b, &v) != nil || !ok(v) {
		return bad()
	}
	*dst = &v
	return nil
}

func netUser(raw map[string]json.RawMessage) (int, error) {
	user := 0
	if b, ok := raw["user"]; ok && (json.Unmarshal(b, &user) != nil || !deviceapi.ValidProfileUser(user)) {
		return 0, bad()
	}
	return user, nil
}

func (s *Server) netTarget(raw map[string]json.RawMessage) (deviceapi.NetUID, error) {
	var none deviceapi.NetUID
	user, err := netUser(raw)
	if err != nil {
		return none, err
	}
	uid := -1
	b, hasUID := raw["uid"]
	if hasUID && json.Unmarshal(b, &uid) != nil {
		return none, bad()
	}
	if b, ok := raw["package"]; ok {
		var pkg string
		if json.Unmarshal(b, &pkg) != nil || pkg == "" {
			return none, bad()
		}
		if slices.Contains(s.st.NetSystem, pkg) {
			return none, bad()
		}
		owner, found := s.st.netPackage(pkg, user)
		if !found && !hasUID && s.st.pending() {
			if !deviceapi.StorablePackage(pkg) {
				return none, bad()
			}
			return deviceapi.NetUID{UID: user * perUser, Packages: []string{pkg}}, nil
		}
		if !found {
			return none, notFound()
		}
		if hasUID && uid != owner {
			return none, bad()
		}
		uid = owner
	}
	if !netAppUID(uid) {
		return none, bad()
	}
	u, found := s.st.netUID(uid)
	if !found {
		return none, notFound()
	}
	if u.SharedUserID != "" && !hasUID {
		return none, bad()
	}
	return u, nil
}

func (s *Server) netAppsSet(c *Call) (any, error) {
	var p struct {
		Apps *[]map[string]json.RawMessage `json:"apps"`
	}
	if decode(c, &p) != nil || p.Apps == nil || len(*p.Apps) > netMaxItems {
		return nil, bad()
	}
	next := map[string]NetChoice{}
	maps.Copy(next, s.st.NetChoices)
	for _, raw := range *p.Apps {
		u, err := s.netTarget(raw)
		if err != nil {
			return nil, err
		}
		ch := next[netKey(u)]
		if c, ok := s.st.merged(u); ok {
			ch = c
			for _, p := range u.Packages {
				delete(next, userKey(u.UID/perUser, p))
			}
		}
		for _, err := range []error{
			setField(raw, "route", &ch.Route, s.st.hasRoute),
			setField(raw, "mitm", &ch.Mitm, func(on bool) bool { return !on || s.st.Net.Mitm != nil }),
			setField(raw, "decrypt", &ch.Decrypt, func(d string) bool { return d == "always" || d == "window" }),
			setField(raw, "dns", &ch.DNS, func(bool) bool { return true }),
		} {
			if err != nil {
				return nil, err
			}
		}
		if ch == (NetChoice{}) {
			delete(next, netKey(u))
		} else {
			next[netKey(u)] = ch
		}
	}
	if len(next) > netMaxChoices {
		return nil, bad()
	}
	if s.st.steers(s.st.netDefault(), next) && !s.st.NetAvailable.Redirect {
		return nil, unsupported()
	}
	s.st.NetChoices = next
	return s.netCommit(c)
}

func (s *Server) netDNSSet(c *Call) (any, error) {
	var raw map[string]json.RawMessage
	if decode(c, &raw) != nil || len(raw["port"]) == 0 {
		return nil, bad()
	}
	if isNull(raw["port"]) {
		s.st.Net.DNS = nil
		return s.netCommit(c)
	}
	var d deviceapi.NetDNS
	if decode(c, &d) != nil || !netPort(d.Port) {
		return nil, bad()
	}
	if !s.st.NetAvailable.Redirect || !s.st.NetAvailable.DNS {
		return nil, unsupported()
	}
	s.st.Net.DNS = &d
	return s.netCommit(c)
}

func (s *Server) netWindow(c *Call) (any, error) {
	var p struct {
		Packages   []string `json:"packages"`
		DurationMs *int64   `json:"durationMs"`
	}
	var raw map[string]json.RawMessage
	if decode(c, &p) != nil || decode(c, &raw) != nil || p.DurationMs == nil || *p.DurationMs < 0 || *p.DurationMs > netMaxWindowMs || len(p.Packages) == 0 || len(p.Packages) > netMaxList {
		return nil, bad()
	}
	user, err := netUser(raw)
	if err != nil {
		return nil, err
	}
	for _, pkg := range p.Packages {
		if _, ok := s.st.netPackage(pkg, user); !ok {
			return nil, notFound()
		}
	}
	if s.st.MitmWindows == nil {
		s.st.MitmWindows = map[string]int64{}
	}
	for _, pkg := range p.Packages {
		s.st.MitmWindows[deviceapi.FormatAppTarget(pkg, user)] = *p.DurationMs
	}
	return s.netCommit(c)
}

func (s *Server) netInstall(u deviceapi.NetUID) {
	s.mu.Lock()
	if _, known := s.st.netUID(u.UID); !known {
		s.netStep("install-new")
		first := s.st.netDefault().Route
		if s.st.pending() && s.st.newApps() == deviceapi.NewAppsReject {
			first = RouteReject
		}
		last := &s.netSteps[len(s.netSteps)-1]
		last.Routes[u.UID] = first
		last.UIDs = append(last.UIDs, u)
	}
	s.st.NetUIDs = append(slices.DeleteFunc(slices.Clone(s.st.NetUIDs), func(x deviceapi.NetUID) bool { return x.UID == u.UID }), u)
	s.netStep("install")
	s.mu.Unlock()
	s.Emit(deviceapi.EventNetUIDs, deviceapi.NetUIDsEvent{Added: []deviceapi.NetUID{u}, Removed: []int{}})
}

func (s *Server) netInstallPackage(pkg string) {
	s.mu.Lock()
	_, known := s.st.netPackage(pkg, 0)
	uid := firstInstallUID
	for _, u := range s.st.NetUIDs {
		uid = max(uid, u.UID%perUser+1)
	}
	s.mu.Unlock()
	if !known {
		s.netInstall(deviceapi.NetUID{UID: uid, Packages: []string{pkg}})
	}
}

func (s *Server) netRemove(uid int) {
	s.mu.Lock()
	s.st.NetUIDs = slices.DeleteFunc(slices.Clone(s.st.NetUIDs), func(x deviceapi.NetUID) bool { return x.UID == uid })
	s.netStep("remove")
	s.mu.Unlock()
	s.Emit(deviceapi.EventNetUIDs, deviceapi.NetUIDsEvent{Added: []deviceapi.NetUID{}, Removed: []int{uid}})
}

func (s *Server) netCopy(pkg string, user int) {
	s.mu.Lock()
	uid, ok := s.st.netPackage(pkg, 0)
	_, there := s.st.netPackage(pkg, user)
	u, _ := s.st.netUID(uid)
	own, _ := s.st.netUID(user*perUser + uid%perUser)
	s.mu.Unlock()
	if ok && !there {
		s.netInstall(deviceapi.NetUID{UID: user*perUser + uid%perUser, Packages: append(slices.Clone(own.Packages), pkg), SharedUserID: u.SharedUserID})
	}
}

func (s *Server) netRemoveUser(user int) {
	s.mu.Lock()
	uids := slices.Clone(s.st.NetUIDs)
	s.mu.Unlock()
	for _, u := range uids {
		if u.UID/perUser == user {
			s.netRemove(u.UID)
		}
	}
}

func (s *Server) netUninstall(pkg string) {
	s.mu.Lock()
	uid, _ := s.st.netPackage(pkg, 0)
	u, ok := s.st.netUID(uid)
	s.mu.Unlock()
	if !ok {
		return
	}
	u.Packages = slices.DeleteFunc(slices.Clone(u.Packages), func(p string) bool { return p == pkg })
	if len(u.Packages) == 0 {
		s.netRemove(uid)
		return
	}
	s.netInstall(u)
}

func (n *Net) Default() string {
	n.s.mu.Lock()
	defer n.s.mu.Unlock()
	return n.s.st.netDefault().Route
}

func (n *Net) Routes() map[int]string {
	n.s.mu.Lock()
	defer n.s.mu.Unlock()
	return n.s.st.netRoutes()
}

func (n *Net) Steps() []NetStep {
	n.s.mu.Lock()
	defer n.s.mu.Unlock()
	return slices.Clone(n.s.netSteps)
}

func (n *Net) Install(u deviceapi.NetUID) { n.s.netInstall(u) }

func (n *Net) Remove(uid int) { n.s.netRemove(uid) }

func (n *Net) SetSubnets(subnets ...string) {
	n.s.Update(func(st *State) { st.NetSubnets = slices.Clone(subnets) })
}

func (n *Net) SetAvailable(av deviceapi.NetAvailable) {
	n.s.mu.Lock()
	n.s.st.NetAvailable = av
	v := n.s.netView()
	n.s.mu.Unlock()
	n.s.Emit(deviceapi.EventNetChanged, v)
}

func (n *Net) AfterUIDs(f func()) {
	n.s.mu.Lock()
	n.s.afterUIDs = f
	n.s.mu.Unlock()
}
