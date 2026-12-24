package network

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/traffic"
)

var (
	ErrStale        = errors.New("network: stale version")
	ErrDuplicateKey = errors.New("network: private key used by another exit")
	ErrExit         = errors.New("network: invalid exit")
	ErrLimit        = errors.New("network: limit reached")
)

const (
	ExitDefault = "default"

	DNSLogSize       = 2000
	DNSLogMax        = 200
	DNSDomainsPerDay = 20000
	StatsDays        = 7
	OtherDomain      = "(other)"

	maxPending = 50000
)

var ReconnectChoices = []int{0, 5, 10, 30}

type FieldError struct {
	Location string `json:"location"`
	Message  string `json:"message"`
}

type InvalidRules struct{ Errors []FieldError }

func (e *InvalidRules) Error() string {
	return fmt.Sprintf("network: %d invalid rule fields", len(e.Errors))
}

func (e *InvalidRules) Is(target error) bool { return target == routing.ErrRule }

var conditionKinds = []string{"app", "domain", "net", "time"}

func validExitName(e string) bool {
	return e == routing.ExitDirect || e == routing.ExitBlock || exits.ValidID(e)
}

func RuleErrors(r routing.Rules) []FieldError {
	var out []FieldError
	add := func(loc, msg string) { out = append(out, FieldError{Location: loc, Message: msg}) }
	if len(r.Rules) > routing.MaxRules {
		add("body.rules", "at most 200 rules")
		return out
	}
	if r.Default != "" && !validExitName(r.Default) {
		add("body.default", "unknown kind of exit")
	}
	seen := map[string]bool{}
	for i, rule := range r.Rules {
		at := fmt.Sprintf("body.rules[%d]", i)
		probe := routing.Rules{Rules: []routing.Rule{{ID: rule.ID, Enabled: true, Conditions: []routing.Condition{{Kind: "time", Value: "00:00-01:00"}}, Exit: routing.ExitDirect}}}
		switch {
		case seen[rule.ID]:
			add(at+".id", "duplicate id")
		case func() bool { _, err := routing.Check(probe, nil); return err != nil }():
			add(at+".id", "lowercase letters, digits and dashes, at most 32")
		}
		seen[rule.ID] = true
		if len(rule.Conditions) == 0 || len(rule.Conditions) > 8 {
			add(at+".conditions", "between 1 and 8 conditions")
		}
		for j, c := range rule.Conditions {
			cat := fmt.Sprintf("%s.conditions[%d]", at, j)
			if !slices.Contains(conditionKinds, c.Kind) {
				add(cat+".kind", "unknown condition")
				continue
			}
			one := routing.Rules{Rules: []routing.Rule{{ID: "x", Enabled: true, Conditions: []routing.Condition{c}, Exit: routing.ExitDirect}}}
			if _, err := routing.Check(one, nil); err != nil {
				add(cat+".value", "invalid value for "+c.Kind)
			}
		}
		if !validExitName(rule.Exit) {
			add(at+".exit", "unknown kind of exit")
		}
	}
	return out
}

type dnsKey struct{ day, domain string }

type hourKey struct {
	day  string
	hour int
}

type hourAgg struct{ queries, blocked, ms int64 }

type netKey struct{ day, exit string }

type netAgg struct{ bytes, conns int64 }

type ruleKey struct{ day, rule string }

type DNSLogEntry struct {
	ID      uint64    `json:"id"`
	Package string    `json:"package"`
	Name    string    `json:"name"`
	Exit    string    `json:"exit"`
	Blocked bool      `json:"blocked"`
	Time    time.Time `json:"time"`
}

type plane struct {
	rulesMu  sync.Mutex
	dnsMu    sync.Mutex
	safetyMu sync.Mutex
	exitsMu  sync.Mutex
	flushMu  sync.Mutex

	mu       sync.Mutex
	zone     func(context.Context) *time.Location
	zoneLoc  *time.Location
	epoch    uint64
	token    [32]byte
	hasToken bool
	loaded   bool
	allowed  map[string]bool
	declared map[string]bool
	logs     []DNSLogEntry
	seq      uint64
	dns      map[dnsKey][2]int64
	hours    map[hourKey]hourAgg
	net      map[netKey]netAgg
	rules    map[ruleKey]int64
	pruned   string
}

func newPlane() *plane {
	return &plane{
		dns: map[dnsKey][2]int64{}, hours: map[hourKey]hourAgg{}, net: map[netKey]netAgg{}, rules: map[ruleKey]int64{},
	}
}

func (p *plane) invalidate() {
	p.mu.Lock()
	p.allowed = nil
	p.epoch++
	p.mu.Unlock()
}

func (s *Service) SetZone(f func(context.Context) *time.Location) {
	s.np.mu.Lock()
	s.np.zone, s.np.zoneLoc = f, nil
	s.np.mu.Unlock()
}

func (s *Service) ZoneChanged() {
	s.np.mu.Lock()
	s.np.zoneLoc = nil
	s.np.mu.Unlock()
}

func (s *Service) loc(ctx context.Context) *time.Location {
	s.np.mu.Lock()
	f, l := s.np.zone, s.np.zoneLoc
	s.np.mu.Unlock()
	if l != nil {
		return l
	}
	l = time.UTC
	if f != nil {
		if z := f(ctx); z != nil {
			l = z
		}
	}
	s.np.mu.Lock()
	if s.np.zoneLoc == nil {
		s.np.zoneLoc = l
	}
	s.np.mu.Unlock()
	return l
}

func (s *Service) Zone(ctx context.Context) *time.Location { return s.loc(ctx) }

func (s *Service) today(ctx context.Context) (string, int) {
	t := s.now().In(s.loc(ctx))
	return t.Format(time.DateOnly), t.Hour()
}

func (s *Service) keyInUse(ctx context.Context, key, except string) error {
	rows, err := s.q.ListVPNExits(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		var w routing.WireGuard
		if r.ID == except || json.Unmarshal([]byte(r.Config), &w) != nil {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(w.PrivateKey), []byte(key)) == 1 {
			return ErrDuplicateKey
		}
	}
	return nil
}

func (s *Service) ExitSpecs(ctx context.Context) ([]exits.Spec, error) {
	rows, err := s.q.ListVPNExits(ctx)
	if err != nil {
		return nil, err
	}
	safety, err := s.Safety(ctx)
	if err != nil {
		return nil, err
	}
	out := []exits.Spec{}
	for _, r := range rows {
		if r.Enabled == 0 {
			continue
		}
		var sp exits.Spec
		switch r.Kind {
		case exits.KindOpenVPN:
			sp = s.openvpnSpec(ctx, r)
		default:
			var w routing.WireGuard
			if json.Unmarshal([]byte(r.Config), &w) != nil {
				continue
			}
			sp = exits.Spec{ID: r.ID, Kind: r.Kind, WireGuard: w}
		}
		sp.Reconnect = time.Duration(safety.Reconnect) * time.Second
		if !s.validExit(sp) {
			continue
		}
		out = append(out, sp)
	}
	slices.SortFunc(out, func(a, b exits.Spec) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

func (s *Service) DNSAll(ctx context.Context) (bool, error) {
	return getJSON(ctx, s.q, "dnsAll", false)
}

func (s *Service) AllowDomain(ctx context.Context, domain string) (DNSView, error) {
	domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	s.np.dnsMu.Lock()
	defer s.np.dnsMu.Unlock()
	v, err := s.dnsView(ctx)
	if err != nil || slices.Contains(v.Allow, domain) {
		return v, err
	}
	v.Allow = append(v.Allow, domain)
	return s.putDNS(ctx, v.DNS, v.All, nil)
}

type Blocklist struct {
	ID        string    `json:"id"`
	Enabled   bool      `json:"enabled"`
	Domains   int64     `json:"domains"`
	UpdatedAt time.Time `json:"updatedAt"`
	Error     string    `json:"error,omitempty"`
}

func (s *Service) Blocklists(ctx context.Context) ([]Blocklist, error) {
	d, err := s.DNS(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListBlocklists(ctx)
	if err != nil {
		return nil, err
	}
	on := map[string]bool{"ads": d.Blocks.Ads, "malware": d.Blocks.Malware, "adult": d.Blocks.Adult}
	out := []Blocklist{}
	for _, id := range netplan.Blocklists {
		b := Blocklist{ID: id, Enabled: on[id]}
		for _, r := range rows {
			if r.ID == id {
				b.Domains, b.Error = r.Domains, r.Error
				if r.UpdatedAt > 0 {
					b.UpdatedAt = time.Unix(r.UpdatedAt, 0).UTC()
				}
			}
		}
		out = append(out, b)
	}
	return out, nil
}

var hexRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (s *Service) RecordBlocklist(ctx context.Context, id, sha string, domains int64) error {
	if !slices.Contains(netplan.Blocklists, id) || !hexRe.MatchString(sha) || domains < 0 {
		return ErrExit
	}
	if err := s.q.PutBlocklist(ctx, db.PutBlocklistParams{ID: id, Sha256: sha, Domains: domains, UpdatedAt: s.now().Unix()}); err != nil {
		return err
	}
	s.changed()
	return nil
}

func (s *Service) BlocklistFailed(ctx context.Context, id, code string) error {
	if !slices.Contains(netplan.Blocklists, id) || len(code) > 64 {
		return ErrExit
	}
	return s.q.SetBlocklistError(ctx, db.SetBlocklistErrorParams{ID: id, Error: code, UpdatedAt: s.now().Unix()})
}

func (s *Service) BlocklistHashes(ctx context.Context) (map[string]string, error) {
	rows, err := s.q.ListBlocklists(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		if r.Sha256 != "" {
			out[r.ID] = r.Sha256
		}
	}
	return out, nil
}

func (s *Service) AppExits(ctx context.Context) (map[string]string, error) {
	rows, err := s.q.ListAppExits(ctx, fleet.PhoneID)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		out[r.Package] = r.Exit
	}
	return out, nil
}

func (s *Service) AppExit(ctx context.Context, pkg string) (string, error) {
	m, err := s.AppExits(ctx)
	if err != nil {
		return "", err
	}
	if e, ok := m[pkg]; ok {
		return e, nil
	}
	return ExitDefault, nil
}

func (s *Service) SetAppExit(ctx context.Context, pkg, exit string) error {
	if _, _, ok := deviceapi.ParseAppTarget(pkg); !ok {
		return ErrPackage
	}
	if exit == ExitDefault {
		if err := s.q.DeleteAppExit(ctx, db.DeleteAppExitParams{Device: fleet.PhoneID, Package: pkg}); err != nil {
			return err
		}
		s.changed()
		return nil
	}
	if exit != routing.ExitDirect && exit != routing.ExitBlock {
		known, err := s.exitSet(ctx)
		if err != nil {
			return err
		}
		if !exits.ValidID(exit) || !known[exit] {
			return ErrExit
		}
	}
	cur, err := s.AppExits(ctx)
	if err != nil {
		return err
	}
	if _, ok := cur[pkg]; !ok && len(cur) >= netplan.MaxAppExits {
		return ErrLimit
	}
	if err := s.q.PutAppExit(ctx, db.PutAppExitParams{Device: fleet.PhoneID, Package: pkg, Exit: exit, UpdatedAt: s.now().Unix()}); err != nil {
		return err
	}
	s.changed()
	return nil
}

type ExitRoute struct {
	Kind    string `json:"kind" enum:"default,rule,app"`
	Package string `json:"package,omitempty"`
	Rule    string `json:"rule,omitempty"`
}

func (s *Service) ExitRoutes(ctx context.Context) (map[string][]ExitRoute, error) {
	r, err := s.storedRules(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string][]ExitRoute{}
	if r.Default != "" && exits.ValidID(r.Default) {
		out[r.Default] = append(out[r.Default], ExitRoute{Kind: "default"})
	}
	for _, rule := range r.Rules {
		if !rule.Enabled || !exits.ValidID(rule.Exit) {
			continue
		}
		er := ExitRoute{Kind: "rule", Rule: rule.ID}
		for _, c := range rule.Conditions {
			if c.Kind == "app" {
				er.Package = c.Value
			}
		}
		out[rule.Exit] = append(out[rule.Exit], er)
	}
	rows, err := s.q.ListAppExits(ctx, fleet.PhoneID)
	if err != nil {
		return nil, err
	}
	for _, a := range rows {
		if exits.ValidID(a.Exit) {
			out[a.Exit] = append(out[a.Exit], ExitRoute{Kind: "app", Package: a.Package})
		}
	}
	return out, nil
}

type NetRecord struct {
	Token      string
	Generation uint64
	Applied    uint64
	Error      string
	Warnings   []string
	AppliedAt  time.Time
}

func (r NetRecord) String() string {
	return fmt.Sprintf("network.NetRecord{generation:%d applied:%d}", r.Generation, r.Applied)
}

func (r NetRecord) GoString() string { return r.String() }

func newToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func toRecord(r db.DeviceNet) NetRecord {
	out := NetRecord{Token: r.Token, Generation: uint64(max(r.Generation, 0)), Applied: uint64(max(r.Applied, 0)), Error: r.Error, Warnings: []string{}}
	_ = json.Unmarshal([]byte(r.Warnings), &out.Warnings)
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	if r.AppliedAt > 0 {
		out.AppliedAt = time.Unix(r.AppliedAt, 0).UTC()
	}
	return out
}

func (s *Service) NetRecord(ctx context.Context) (NetRecord, error) {
	r, err := s.q.GetDeviceNet(ctx, fleet.PhoneID)
	if errors.Is(err, sql.ErrNoRows) {
		tok, terr := newToken()
		if terr != nil {
			return NetRecord{}, terr
		}
		if err := s.q.CreateDeviceNet(ctx, db.CreateDeviceNetParams{Device: fleet.PhoneID, Token: tok}); err != nil {
			return NetRecord{}, err
		}
		r, err = s.q.GetDeviceNet(ctx, fleet.PhoneID)
		if err == nil {
			s.np.mu.Lock()
			s.np.token = sha256.Sum256([]byte(r.Token))
			s.np.hasToken = true
			s.np.loaded = true
			s.np.mu.Unlock()
		}
	}
	if err != nil {
		return NetRecord{}, err
	}
	return toRecord(r), nil
}

func (s *Service) PeekRecord(ctx context.Context) (NetRecord, error) {
	r, err := s.q.GetDeviceNet(ctx, fleet.PhoneID)
	if errors.Is(err, sql.ErrNoRows) {
		return NetRecord{Warnings: []string{}}, nil
	}
	if err != nil {
		return NetRecord{}, err
	}
	rec := toRecord(r)
	rec.Token = ""
	return rec, nil
}

func (s *Service) SetGeneration(ctx context.Context, gen uint64) error {
	return s.q.SetDeviceNetGeneration(ctx, db.SetDeviceNetGenerationParams{Generation: int64(min(gen, 1<<62)), Device: fleet.PhoneID})
}

func (s *Service) SetApplyResult(ctx context.Context, applied uint64, code string, warnings []string) error {
	if warnings == nil {
		warnings = []string{}
	}
	b, _ := json.Marshal(warnings)
	return s.q.SetDeviceNetResult(ctx, db.SetDeviceNetResultParams{Applied: int64(min(applied, 1<<62)), Error: code, Warnings: string(b), AppliedAt: s.now().Unix(), Device: fleet.PhoneID})
}

func (s *Service) loadToken() {
	s.np.mu.Lock()
	loaded := s.np.loaded
	s.np.mu.Unlock()
	if loaded {
		return
	}
	r, err := s.q.GetDeviceNet(context.Background(), fleet.PhoneID)
	if err != nil {
		return
	}
	s.np.mu.Lock()
	s.np.token = sha256.Sum256([]byte(r.Token))
	s.np.hasToken = true
	s.np.loaded = true
	s.np.mu.Unlock()
}

func (s *Service) Device(token string) (string, bool) {
	if len(token) < 32 || len(token) > 128 {
		return "", false
	}
	s.loadToken()
	want := sha256.Sum256([]byte(token))
	s.np.mu.Lock()
	defer s.np.mu.Unlock()
	if !s.np.hasToken || subtle.ConstantTimeCompare(s.np.token[:], want[:]) != 1 {
		return "", false
	}
	return fleet.PhoneID, true
}

func (s *Service) Allowed(device, exit string) bool {
	if (device != "" && device != fleet.PhoneID) || !exits.ValidID(exit) {
		return false
	}
	s.np.mu.Lock()
	set := s.np.allowed
	epoch := s.np.epoch
	s.np.mu.Unlock()
	if set == nil {
		var err error
		if set, err = s.allowedSet(context.Background()); err != nil {
			return false
		}
		s.np.mu.Lock()
		if s.np.epoch == epoch {
			s.np.allowed = set
		}
		s.np.mu.Unlock()
	}
	return set[exit]
}

// AllowDeclared opens the gate for the exits the approved declarations of apps come to now, and closes it for those of the last call.
func (s *Service) AllowDeclared(ids []string) {
	set := map[string]bool{}
	for _, id := range ids {
		if exits.ValidID(id) {
			set[id] = true
		}
	}
	s.np.mu.Lock()
	same := maps.Equal(s.np.declared, set)
	s.np.declared = set
	s.np.mu.Unlock()
	if !same {
		s.changed()
	}
}

func (s *Service) allowedSet(ctx context.Context) (map[string]bool, error) {
	r, err := s.storedRules(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{r.Default: true}
	for _, rule := range r.Rules {
		if rule.Enabled {
			out[rule.Exit] = true
		}
	}
	apps, err := s.AppExits(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range apps {
		out[e] = true
	}
	s.np.mu.Lock()
	defer s.np.mu.Unlock()
	maps.Copy(out, s.np.declared)
	return out, nil
}

func cleanName(n string) string {
	n = strings.ToLower(strings.TrimSuffix(n, "."))
	if len(n) > 253 {
		n = n[:253]
	}
	return n
}

func (s *Service) RecordDNS(q traffic.DNSQuery) {
	ctx := context.Background()
	day, hour := s.today(ctx)
	name := cleanName(q.Name)
	blocked := q.Blocked != ""
	b := int64(0)
	if blocked {
		b = 1
	}
	p := s.np
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seq++
	e := DNSLogEntry{ID: p.seq, Package: q.Package, Name: name, Exit: q.Exit, Blocked: blocked, Time: s.now().UTC()}
	if len(p.logs) >= DNSLogSize {
		p.logs = slices.Delete(p.logs, 0, len(p.logs)-DNSLogSize+1)
	}
	p.logs = append(p.logs, e)
	k := dnsKey{day: day, domain: name}
	if _, ok := p.dns[k]; !ok && len(p.dns) >= maxPending {
		k.domain = OtherDomain
	}
	v := p.dns[k]
	p.dns[k] = [2]int64{v[0] + 1, v[1] + b}
	hk := hourKey{day: day, hour: hour}
	h := p.hours[hk]
	if _, ok := p.hours[hk]; ok || len(p.hours) < maxPending {
		p.hours[hk] = hourAgg{queries: h.queries + 1, blocked: h.blocked + b, ms: h.ms + int64(max(q.Ms, 0))}
	}
}

func (s *Service) DNSLog(blocked bool, after uint64, limit int) []DNSLogEntry {
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, DNSLogMax)
	s.np.mu.Lock()
	defer s.np.mu.Unlock()
	out := []DNSLogEntry{}
	for i := len(s.np.logs) - 1; i >= 0 && len(out) < limit; i-- {
		e := s.np.logs[i]
		if e.ID <= after {
			break
		}
		if !blocked || e.Blocked {
			out = append(out, e)
		}
	}
	return out
}

func (s *Service) RecordFlow(f traffic.Flow) {
	exit := f.Exit
	if exit == "" {
		exit = routing.ExitDirect
	}
	if len(exit) > 64 {
		return
	}
	day, _ := s.today(context.Background())
	p := s.np
	p.mu.Lock()
	defer p.mu.Unlock()
	k := netKey{day: day, exit: exit}
	if _, ok := p.net[k]; ok || len(p.net) < maxPending {
		a := p.net[k]
		a.conns++
		if exit == routing.ExitDirect {
			a.bytes += max(f.ReqSize, 0) + max(f.RespSize, 0)
		}
		p.net[k] = a
	}
	if f.Rule != "" && len(f.Rule) <= 32 {
		rk := ruleKey{day: day, rule: f.Rule}
		if _, ok := p.rules[rk]; ok || len(p.rules) < maxPending {
			p.rules[rk]++
		}
	}
}

func (s *Service) Add(device, exit string, n uint64) {
	if (device != "" && device != fleet.PhoneID) || !exits.ValidID(exit) || n == 0 {
		return
	}
	day, _ := s.today(context.Background())
	p := s.np
	p.mu.Lock()
	defer p.mu.Unlock()
	k := netKey{day: day, exit: exit}
	if _, ok := p.net[k]; ok || len(p.net) < maxPending {
		a := p.net[k]
		a.bytes += int64(min(n, 1<<53))
		p.net[k] = a
	}
}

func (s *Service) Flush(ctx context.Context) error {
	p := s.np
	p.flushMu.Lock()
	defer p.flushMu.Unlock()
	p.mu.Lock()
	dns, hours, nets, rules := p.dns, p.hours, p.net, p.rules
	p.dns, p.hours, p.net, p.rules = map[dnsKey][2]int64{}, map[hourKey]hourAgg{}, map[netKey]netAgg{}, map[ruleKey]int64{}
	p.mu.Unlock()
	var errs []error
	keep := func(err error, back func()) {
		if err == nil {
			return
		}
		errs = append(errs, err)
		p.mu.Lock()
		back()
		p.mu.Unlock()
	}
	keys := make([]dnsKey, 0, len(dns))
	for k := range dns {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b dnsKey) int {
		return cmp.Or(cmp.Compare(a.day, b.day), cmp.Compare(a.domain, b.domain))
	})
	counts := map[string]int64{}
	for _, k := range keys {
		v := dns[k]
		orig := k
		requeue := func() {
			w := p.dns[orig]
			p.dns[orig] = [2]int64{w[0] + v[0], w[1] + v[1]}
		}
		if k.domain != OtherDomain {
			has, err := s.q.HasDNSDomain(ctx, db.HasDNSDomainParams{Day: k.day, Device: fleet.PhoneID, Domain: k.domain})
			if err == nil && has == 0 {
				n, ok := counts[k.day]
				if !ok {
					n, err = s.q.CountDNSDomains(ctx, db.CountDNSDomainsParams{Day: k.day, Device: fleet.PhoneID})
				}
				if err == nil && n >= DNSDomainsPerDay-1 {
					k.domain = OtherDomain
				} else if err == nil {
					counts[k.day] = n + 1
				}
			}
			if err != nil {
				keep(err, requeue)
				continue
			}
		}
		keep(s.q.AddDNSDaily(ctx, db.AddDNSDailyParams{Day: k.day, Device: fleet.PhoneID, Domain: k.domain, Queries: v[0], Blocked: v[1]}), requeue)
	}
	for k, v := range hours {
		keep(s.q.AddDNSHourly(ctx, db.AddDNSHourlyParams{Day: k.day, Hour: int64(k.hour), Device: fleet.PhoneID, Queries: v.queries, Blocked: v.blocked, TotalMs: v.ms}), func() {
			w := p.hours[k]
			p.hours[k] = hourAgg{queries: w.queries + v.queries, blocked: w.blocked + v.blocked, ms: w.ms + v.ms}
		})
	}
	for k, v := range nets {
		keep(s.q.AddNetDaily(ctx, db.AddNetDailyParams{Day: k.day, Device: fleet.PhoneID, Exit: k.exit, Bytes: v.bytes, Connections: v.conns}), func() {
			w := p.net[k]
			p.net[k] = netAgg{bytes: w.bytes + v.bytes, conns: w.conns + v.conns}
		})
	}
	for k, v := range rules {
		keep(s.q.AddRuleHits(ctx, db.AddRuleHitsParams{Day: k.day, Rule: k.rule, Hits: v}), func() { p.rules[k] += v })
	}
	cut := s.now().In(s.loc(ctx)).AddDate(0, 0, -(StatsDays - 1)).Format(time.DateOnly)
	p.mu.Lock()
	prune := p.pruned != cut
	p.pruned = cut
	p.mu.Unlock()
	if prune {
		errs = append(errs, s.q.PruneDNSDaily(ctx, cut), s.q.PruneDNSHourly(ctx, cut), s.q.PruneNetDaily(ctx, cut), s.q.PruneRuleDaily(ctx, cut))
	}
	return errors.Join(errs...)
}

type DomainCount struct {
	Domain  string `json:"domain"`
	Queries int64  `json:"queries"`
	Blocked int64  `json:"blocked"`
}

type DNSStats struct {
	Total           int64         `json:"total"`
	Blocked         int64         `json:"blocked"`
	AverageMs       int64         `json:"averageMs"`
	Trend           []int64       `json:"trend"`
	ResolverName    string        `json:"resolverName"`
	ResolverAddress string        `json:"resolverAddress"`
	Domains         []DomainCount `json:"domains"`
	Page            int           `json:"page"`
	PageSize        int           `json:"pageSize"`
	DomainsTotal    int64         `json:"domainsTotal"`
}

func resolverOf(d routing.DNS) (string, string) {
	id := d.Resolver
	for _, r := range routing.Resolvers {
		if r.ID != id {
			continue
		}
		switch {
		case r.ID == "custom" && len(d.Custom) > 0:
			return r.Name, d.Custom[0]
		case d.Protocol == "doh" && r.DoH != "":
			return r.Name, r.DoH
		case d.Protocol == "dot" && r.DoT != "":
			return r.Name, r.DoT
		case len(r.Servers) > 0:
			return r.Name, r.Servers[0]
		}
		return r.Name, ""
	}
	return routing.Resolvers[0].Name, ""
}

func (s *Service) DNSStats(ctx context.Context, page, size int) (DNSStats, error) {
	if err := s.Flush(ctx); err != nil {
		return DNSStats{}, err
	}
	page, size = max(page, 1), min(max(size, 1), 100)
	day, _ := s.today(ctx)
	out := DNSStats{Trend: make([]int64, 24), Domains: []DomainCount{}, Page: page, PageSize: size}
	hours, err := s.q.DNSHours(ctx, db.DNSHoursParams{Day: day, Device: fleet.PhoneID})
	if err != nil {
		return out, err
	}
	var ms int64
	for _, h := range hours {
		if h.Hour >= 0 && h.Hour < 24 {
			out.Trend[h.Hour] = h.Queries
		}
		out.Total += h.Queries
		out.Blocked += h.Blocked
		ms += h.TotalMs
	}
	if out.Total > 0 {
		out.AverageMs = ms / out.Total
	}
	rows, err := s.q.DNSDomains(ctx, db.DNSDomainsParams{Day: day, Device: fleet.PhoneID, Lim: int64(size), Off: int64((page - 1) * size)})
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		out.Domains = append(out.Domains, DomainCount(r))
	}
	if out.DomainsTotal, err = s.q.DNSDomainsTotal(ctx, db.DNSDomainsTotalParams{Day: day, Device: fleet.PhoneID}); err != nil {
		return out, err
	}
	d, err := s.DNS(ctx)
	if err != nil {
		return out, err
	}
	out.ResolverName, out.ResolverAddress = resolverOf(d)
	return out, nil
}

type TrafficItem struct {
	Exit        string `json:"exit"`
	Bytes       int64  `json:"bytes"`
	Connections int64  `json:"connections"`
}

func (s *Service) TrafficToday(ctx context.Context) ([]TrafficItem, int64, error) {
	if err := s.Flush(ctx); err != nil {
		return nil, 0, err
	}
	day, _ := s.today(ctx)
	rows, err := s.q.NetToday(ctx, db.NetTodayParams{Day: day, Device: fleet.PhoneID})
	if err != nil {
		return nil, 0, err
	}
	out := make([]TrafficItem, 0, len(rows))
	var total int64
	for _, r := range rows {
		out = append(out, TrafficItem(r))
		total += r.Bytes
	}
	return out, total, nil
}

func (s *Service) RuleHits(ctx context.Context) (map[string]int64, error) {
	if err := s.Flush(ctx); err != nil {
		return nil, err
	}
	day, _ := s.today(ctx)
	rows, err := s.q.RuleHits(ctx, day)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, r := range rows {
		out[r.Rule] = r.Hits
	}
	return out, nil
}

func (s *Service) CAPEM(ctx context.Context) ([]byte, []byte, error) {
	if _, err := s.CA(ctx); err != nil {
		return nil, nil, err
	}
	row, err := s.q.GetDeviceCA(ctx, fleet.PhoneID)
	if err != nil {
		return nil, nil, err
	}
	return row.CertPem, row.KeyPem, nil
}
