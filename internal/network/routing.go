package network

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/store/db"
)

const maxTags = 8

var (
	ErrNotFound = errors.New("network: not found")
	ErrName     = errors.New("network: invalid name")
	ErrPlace    = errors.New("network: a country is two capital letters, a tag lowercase letters, digits and dashes, at most 8 tags")
)

type Exit struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	Endpoint  string   `json:"endpoint"`
	Addresses []string `json:"addresses"`
	DNS       []string `json:"dns"`
	Enabled   bool     `json:"enabled"`
	Status    string   `json:"status"`
	Login     bool     `json:"login" doc:"The connection signs in with a username and password kept in Stash"`
	Username  string   `json:"username,omitempty"`
	Country   string   `json:"country" doc:"Where the exit comes out, as the owner says: two capital letters, or empty"`
	Tags      []string `json:"tags" doc:"The owner's own words for the exit; skills name one to ask for it"`
	Machine   string   `json:"machine,omitempty" doc:"The id of the machine, for the kind machine"`
	Here      bool     `json:"here,omitempty" doc:"The phone is on that machine, so whatever goes out there goes out directly"`
}

type RulesView struct {
	routing.Rules
	Version  int64             `json:"version"`
	Problems map[string]string `json:"problems"`
	Hits     map[string]int64  `json:"hits"`
}

func getJSON[T any](ctx context.Context, q *db.Queries, key string, def T) (T, error) {
	raw, err := q.GetNetworkConfig(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	var v T
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return def, err
	}
	return v, nil
}

func (s *Service) putJSON(ctx context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.q.PutNetworkConfig(ctx, db.PutNetworkConfigParams{Key: key, Value: string(b), UpdatedAt: s.now().Unix()})
}

func (s *Service) DNS(ctx context.Context) (routing.DNS, error) {
	d, err := getJSON(ctx, s.q, "dns", routing.DefaultDNS())
	if err == nil {
		_ = d.Check()
	}
	return d, err
}

type DNSView struct {
	routing.DNS
	All     bool  `json:"all"`
	Version int64 `json:"version"`
}

type SafetyView struct {
	routing.Safety
	Version int64 `json:"version"`
}

func (s *Service) DNSView(ctx context.Context) (DNSView, error) {
	s.np.dnsMu.Lock()
	defer s.np.dnsMu.Unlock()
	return s.dnsView(ctx)
}

func (s *Service) dnsView(ctx context.Context) (DNSView, error) {
	var v DNSView
	var err error
	if v.DNS, err = s.DNS(ctx); err != nil {
		return v, err
	}
	if v.All, err = s.DNSAll(ctx); err != nil {
		return v, err
	}
	v.Version, err = getJSON(ctx, s.q, "dnsVersion", int64(0))
	return v, err
}

func (s *Service) SetDNSSettings(ctx context.Context, d routing.DNS, all bool, version *int64) (DNSView, error) {
	s.np.dnsMu.Lock()
	defer s.np.dnsMu.Unlock()
	return s.putDNS(ctx, d, all, version)
}

func (s *Service) putDNS(ctx context.Context, d routing.DNS, all bool, version *int64) (DNSView, error) {
	if err := d.Check(); err != nil {
		return DNSView{}, err
	}
	next, err := s.nextVersion(ctx, "dnsVersion", version)
	if err != nil {
		return DNSView{}, err
	}
	if err := s.putJSON(ctx, "dnsAll", all); err != nil {
		return DNSView{}, err
	}
	if err := s.putJSON(ctx, "dns", d); err != nil {
		return DNSView{}, err
	}
	s.changed()
	return DNSView{DNS: d, All: all, Version: next}, nil
}

func (s *Service) nextVersion(ctx context.Context, key string, version *int64) (int64, error) {
	cur, err := getJSON(ctx, s.q, key, int64(0))
	if err != nil {
		return 0, err
	}
	if version != nil && *version != cur {
		return 0, ErrStale
	}
	return cur + 1, s.putJSON(ctx, key, cur+1)
}

func (s *Service) SafetyView(ctx context.Context) (SafetyView, error) {
	s.np.safetyMu.Lock()
	defer s.np.safetyMu.Unlock()
	v, err := s.Safety(ctx)
	if err != nil {
		return SafetyView{}, err
	}
	n, err := getJSON(ctx, s.q, "safetyVersion", int64(0))
	return SafetyView{Safety: v, Version: n}, err
}

func (s *Service) Safety(ctx context.Context) (routing.Safety, error) {
	return getJSON(ctx, s.q, "safety", routing.DefaultSafety())
}

func (s *Service) SetSafety(ctx context.Context, v routing.Safety, version *int64) (SafetyView, error) {
	if !slices.Contains(ReconnectChoices, v.Reconnect) || v.CheckLAN() != nil {
		return SafetyView{}, routing.ErrRule
	}
	v.LAN = v.LANMode()
	if v.LAN == routing.LANCustom {
		v.LANSubnets = prefixStrings(v.LANPrefixes(nil))
	}
	s.np.safetyMu.Lock()
	defer s.np.safetyMu.Unlock()
	next, err := s.nextVersion(ctx, "safetyVersion", version)
	if err != nil {
		return SafetyView{}, err
	}
	if err := s.putJSON(ctx, "safety", v); err != nil {
		return SafetyView{}, err
	}
	s.changed()
	return SafetyView{Safety: v, Version: next}, nil
}

func (s *Service) exitSet(ctx context.Context) (map[string]bool, error) {
	rows, err := s.q.ListVPNExits(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, r := range rows {
		out[r.ID] = true
	}
	own, err := s.machineExits(ctx)
	for _, e := range own {
		out[e.ID] = true
	}
	return out, err
}

func (s *Service) Rules(ctx context.Context) (RulesView, error) {
	r, version, err := s.versionedRules(ctx)
	if err != nil {
		return RulesView{}, err
	}
	exits, err := s.exitSet(ctx)
	if err != nil {
		return RulesView{}, err
	}
	problems, err := routing.Check(r, exits)
	if err != nil {
		problems = map[string]string{}
	}
	hits, err := s.RuleHits(ctx)
	if err != nil {
		return RulesView{}, err
	}
	return RulesView{Rules: r, Version: version, Problems: problems, Hits: hits}, nil
}

func (s *Service) versionedRules(ctx context.Context) (routing.Rules, int64, error) {
	s.np.rulesMu.Lock()
	defer s.np.rulesMu.Unlock()
	r, err := s.storedRules(ctx)
	if err != nil {
		return r, 0, err
	}
	version, err := getJSON(ctx, s.q, "rulesVersion", int64(0))
	return r, version, err
}

func (s *Service) storedRules(ctx context.Context) (routing.Rules, error) {
	r, err := getJSON(ctx, s.q, "rules", routing.Rules{Default: routing.ExitDirect, Rules: []routing.Rule{}})
	if err != nil {
		return r, err
	}
	return withoutDevices(r), nil
}

// withoutDevices drops the "device" conditions rules had while a server ran several devices:
// one left in fails routing.Check, and with it the whole plan. Which device a rule named is no
// longer known, so a rule may only get stricter: it applies to the phone, a whole-device rule
// as the default exit, unless it sends traffic direct.
func withoutDevices(r routing.Rules) routing.Rules {
	isDevice := func(c routing.Condition) bool { return c.Kind == "device" }
	out := make([]routing.Rule, 0, len(r.Rules))
	moved := false
	for _, rule := range r.Rules {
		if !slices.ContainsFunc(rule.Conditions, isDevice) {
			out = append(out, rule)
			continue
		}
		rule.Conditions = slices.DeleteFunc(slices.Clone(rule.Conditions), isDevice)
		direct := rule.Exit == routing.ExitDirect
		if len(rule.Conditions) > 0 {
			rule.Enabled = rule.Enabled && !direct
			out = append(out, rule)
		} else if rule.Enabled && !direct && !moved {
			r.Default, moved = rule.Exit, true
		}
	}
	r.Rules = out
	return r
}

func (s *Service) SetRules(ctx context.Context, r routing.Rules, version int64) (RulesView, error) {
	if r.Default == "" {
		r.Default = routing.ExitDirect
	}
	if r.Rules == nil {
		r.Rules = []routing.Rule{}
	}
	if errs := RuleErrors(r); len(errs) > 0 {
		return RulesView{}, &InvalidRules{Errors: errs}
	}
	s.np.rulesMu.Lock()
	defer s.np.rulesMu.Unlock()
	exits, err := s.exitSet(ctx)
	if err != nil {
		return RulesView{}, err
	}
	problems, err := routing.Check(r, exits)
	if err != nil {
		return RulesView{}, &InvalidRules{Errors: []FieldError{{Location: "body.rules", Message: "invalid rules"}}}
	}
	cur, err := getJSON(ctx, s.q, "rulesVersion", int64(0))
	if err != nil {
		return RulesView{}, err
	}
	if version != cur {
		return RulesView{}, ErrStale
	}
	if err := s.putJSON(ctx, "rules", r); err != nil {
		return RulesView{}, err
	}
	if err := s.putJSON(ctx, "rulesVersion", cur+1); err != nil {
		return RulesView{}, err
	}
	s.changed()
	hits, err := s.RuleHits(ctx)
	if err != nil {
		hits = map[string]int64{}
	}
	return RulesView{Rules: r, Version: cur + 1, Problems: problems, Hits: hits}, nil
}

func toExit(r db.VpnExit) Exit {
	var w routing.WireGuard
	_ = json.Unmarshal([]byte(r.Config), &w)
	e := Exit{ID: r.ID, Name: r.Name, Kind: r.Kind, Endpoint: w.Endpoint, Addresses: w.Addresses, DNS: w.DNS, Enabled: r.Enabled != 0, Status: "offline"}
	if r.Kind == exits.KindOpenVPN {
		e.Addresses = nil
		openvpnExit(&e, r)
	}
	e.Country, e.Tags = r.Country, []string{}
	_ = json.Unmarshal([]byte(r.Tags), &e.Tags)
	if e.Addresses == nil {
		e.Addresses = []string{}
	}
	if e.DNS == nil {
		e.DNS = []string{}
	}
	return e
}

func (s *Service) Exits(ctx context.Context) ([]Exit, error) {
	rows, err := s.q.ListVPNExits(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Exit, 0, len(rows))
	for _, r := range rows {
		out = append(out, toExit(r))
	}
	own, err := s.machineExits(ctx)
	return append(out, own...), err
}

func cleanTags(in []string) (string, error) {
	out := slices.Clone(in)
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > maxTags || slices.ContainsFunc(out, func(t string) bool { return !declare.ValidTag(t) }) {
		return "", ErrPlace
	}
	if out == nil {
		out = []string{}
	}
	b, _ := json.Marshal(out)
	return string(b), nil
}

func checkName(n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" || !utf8.ValidString(n) || len(n) > 80 {
		return "", ErrName
	}
	return n, nil
}

func (s *Service) ImportWireGuard(ctx context.Context, name, conf string) (Exit, error) {
	name, err := checkName(name)
	if err != nil {
		return Exit{}, err
	}
	w, err := routing.ParseWireGuard(conf)
	if err != nil {
		return Exit{}, err
	}
	s.np.exitsMu.Lock()
	defer s.np.exitsMu.Unlock()
	if err := errors.Join(s.keyInUse(ctx, w.PrivateKey, ""), s.oneMoreExit(ctx)); err != nil {
		return Exit{}, err
	}
	b, _ := json.Marshal(w)
	var rb [6]byte
	_, _ = rand.Read(rb[:])
	row := db.VpnExit{ID: "wg-" + hex.EncodeToString(rb[:]), Name: name, Kind: "wireguard", Config: string(b), Enabled: 1, CreatedAt: s.now().Unix(), Tags: "[]"}
	if err := s.q.PutVPNExit(ctx, db.PutVPNExitParams(row)); err != nil {
		return Exit{}, err
	}
	s.changed()
	return toExit(row), nil
}

func (s *Service) findExit(ctx context.Context, id string) (db.VpnExit, error) {
	rows, err := s.q.ListVPNExits(ctx)
	if err != nil {
		return db.VpnExit{}, err
	}
	for _, r := range rows {
		if r.ID == id {
			return r, nil
		}
	}
	return db.VpnExit{}, ErrNotFound
}

func (s *Service) UpdateExit(ctx context.Context, id string, name *string, enabled *bool, config *string) (Exit, error) {
	return s.ChangeExit(ctx, id, ExitChange{Name: name, Enabled: enabled, Config: config})
}

func (s *Service) ChangeExit(ctx context.Context, id string, ch ExitChange) (Exit, error) {
	s.np.exitsMu.Lock()
	defer s.np.exitsMu.Unlock()
	r, err := s.findExit(ctx, id)
	if err != nil {
		return Exit{}, err
	}
	if ch.Name != nil {
		if r.Name, err = checkName(*ch.Name); err != nil {
			return Exit{}, err
		}
	}
	if ch.Country != nil {
		if *ch.Country != "" && !declare.ValidCountry(*ch.Country) {
			return Exit{}, ErrPlace
		}
		r.Country = *ch.Country
	}
	if ch.Tags != nil {
		tags, err := cleanTags(*ch.Tags)
		if err != nil {
			return Exit{}, err
		}
		r.Tags = tags
	}
	var cleanup func()
	switch {
	case r.Kind == exits.KindOpenVPN:
		if cleanup, err = s.changeOpenVPN(ctx, &r, ch); err != nil {
			return Exit{}, err
		}
	case ch.Username != nil || ch.Password != nil:
		return Exit{}, routing.ErrConfig
	case ch.Config != nil:
		w, err := routing.ParseWireGuard(*ch.Config)
		if err != nil {
			return Exit{}, err
		}
		if err := s.keyInUse(ctx, w.PrivateKey, id); err != nil {
			return Exit{}, err
		}
		b, _ := json.Marshal(w)
		r.Config = string(b)
	}
	if ch.Enabled != nil {
		if *ch.Enabled && r.Enabled == 0 {
			if err := s.oneMoreExit(ctx); err != nil {
				return Exit{}, err
			}
		}
		r.Enabled = 0
		if *ch.Enabled {
			r.Enabled = 1
		}
	}
	if err := s.q.PutVPNExit(ctx, db.PutVPNExitParams(r)); err != nil {
		return Exit{}, err
	}
	if cleanup != nil {
		cleanup()
	}
	s.changed()
	return toExit(r), nil
}

func (s *Service) RemoveExit(ctx context.Context, id string) error {
	secret := ""
	if r, err := s.findExit(ctx, id); err == nil && r.Kind == exits.KindOpenVPN {
		secret = readOpenVPN(r).Secret
	}
	n, err := s.q.DeleteVPNExit(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	s.dropLogin(ctx, secret)
	s.changed()
	return nil
}

func (s *Service) ExitConfig(ctx context.Context, id string) (string, error) {
	r, err := s.findExit(ctx, id)
	if err != nil {
		return "", err
	}
	if r.Kind == exits.KindOpenVPN {
		return openvpnConfigText(r), nil
	}
	var w routing.WireGuard
	if err := json.Unmarshal([]byte(r.Config), &w); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("[Interface]\nPrivateKey = (hidden)\nAddress = " + strings.Join(w.Addresses, ", ") + "\n")
	if len(w.DNS) > 0 {
		b.WriteString("DNS = " + strings.Join(w.DNS, ", ") + "\n")
	}
	b.WriteString("\n[Peer]\nPublicKey = " + w.PeerKey + "\nEndpoint = " + w.Endpoint + "\nAllowedIPs = " + strings.Join(w.AllowedIPs, ", ") + "\n")
	if w.PresharedKey != "" {
		b.WriteString("PresharedKey = (hidden)\n")
	}
	return b.String(), nil
}

func prefixStrings(in []netip.Prefix) []string {
	out := make([]string, 0, len(in))
	for _, p := range in {
		out = append(out, p.String())
	}
	return out
}
