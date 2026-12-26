package netplan

import (
	"net/netip"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/routing"
)

const (
	SourceRule    = "rule"
	SourceApp     = "app"
	SourceDefault = "default"
	SourceUID     = "uid"
	// SourcePhone is the phone's own app, which the phone takes to no exit whatever the rules say.
	SourcePhone = "phone"

	ReasonMissing    = "exit-missing"
	ReasonKillSwitch = "kill-switch"
	ReasonUID        = "uid-unknown"

	sandboxOffset = 10000
)

type Conn struct {
	UID      int
	Packages []string
	Addr     netip.Addr
	Host     string
	Time     time.Time
}

type Decision struct {
	Exit     string   `json:"exit"`
	Wanted   string   `json:"wanted"`
	Rule     string   `json:"rule,omitempty"`
	Index    int      `json:"index"`
	Source   string   `json:"source"`
	Packages []string `json:"packages"`
	Reason   string   `json:"reason,omitempty"`
	Strict   bool     `json:"strict,omitempty"`
}

type Index struct {
	s        *Sidecar
	loc      *time.Location
	uids     map[int][]string
	apps     map[string]string
	ok       map[string]bool
	strict   map[string]bool
	named    []string
	specific bool
}

func NewIndex(s *Sidecar) *Index {
	ix := &Index{s: s, loc: time.UTC, uids: map[int][]string{}, apps: map[string]string{}, ok: map[string]bool{}, strict: map[string]bool{}, named: named(s)}
	if loc, err := time.LoadLocation(s.Location); err == nil && s.Location != "" {
		ix.loc = loc
	}
	for _, u := range s.UIDs {
		ix.uids[u.UID] = u.Packages
	}
	for _, a := range s.Apps {
		ix.apps[a.Package] = a.Exit
		if a.Strict {
			ix.strict[a.Package] = true
		}
		if a.Exit != routing.ExitDirect {
			ix.specific = true
		}
	}
	for _, e := range s.Exits {
		ix.ok[e] = true
	}
	for _, r := range s.Rules.Rules {
		if r.Enabled && r.Exit != routing.ExitDirect && slices.ContainsFunc(r.Conditions, func(c routing.Condition) bool { return c.Kind == "app" }) {
			ix.specific = true
		}
	}
	return ix
}

// Own says that one of these is the phone's own app or shares its uid.
func (ix *Index) Own(targets []string) bool {
	return slices.ContainsFunc(targets, func(t string) bool {
		base, user, ok := deviceapi.ParseAppTarget(t)
		if !ok || base == deviceapi.SystemApp {
			return ok
		}
		for uid, pkgs := range ix.uids {
			if uid/100000 == user && slices.Contains(pkgs, base) && slices.Contains(pkgs, deviceapi.SystemApp) {
				return true
			}
		}
		return false
	})
}

func (ix *Index) Packages(uid int) ([]string, bool) {
	if p, ok := ix.uids[uid]; ok {
		return p, true
	}
	if uid >= 0 {
		if app := uid % 100000; app >= 20000 && app <= 29999 {
			p, ok := ix.uids[uid-sandboxOffset]
			return p, ok
		}
	}
	return nil, false
}

func (ix *Index) Decide(c Conn) Decision {
	pkgs, known := c.Packages, len(c.Packages) > 0
	if !known {
		pkgs, known = ix.Packages(c.UID)
	}
	d := Decision{Index: -1}
	if !known && ix.specific {
		d.Exit, d.Wanted, d.Source, d.Reason = routing.ExitBlock, routing.ExitBlock, SourceUID, ReasonUID
	} else {
		user := 0
		if c.UID > 0 {
			user = c.UID / 100000
		}
		apps := make([]string, len(pkgs))
		for i, p := range pkgs {
			if base, u, ok := deviceapi.ParseAppTarget(p); ok && u == 0 && user > 0 {
				apps[i] = deviceapi.FormatAppTarget(base, user)
			} else {
				apps[i] = p
			}
		}
		t := c.Time
		if !t.IsZero() {
			t = t.In(ix.loc)
		}
		d = ix.decide(apps, c, t)
		if fetches(pkgs) {
			d = ix.strictest(d, c, t)
		}
	}
	d.Packages = append([]string{}, pkgs...)
	return d
}

func (ix *Index) decide(apps []string, c Conn, t time.Time) Decision {
	d := Decision{Index: -1}
	match := apps
	if len(match) == 0 {
		match = []string{""}
	}
	best := -1
	for _, p := range match {
		q := routing.Request{App: p, Host: c.Host, Addr: c.Addr, Time: t}
		if i := routing.Match(ix.s.Rules, q); i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	if best >= 0 {
		r := ix.s.Rules.Rules[best]
		d.Wanted, d.Rule, d.Index, d.Source = r.Exit, r.ID, best, SourceRule
	} else {
		d.Wanted, d.Source = ix.appDefault(apps)
	}
	d.Strict = slices.ContainsFunc(apps, ix.isStrict)
	d.Exit = d.Wanted
	if d.Exit != routing.ExitDirect && d.Exit != routing.ExitBlock && !ix.ok[d.Exit] {
		d.Reason = ReasonMissing
		d.Exit = ix.Refused(d, ReasonMissing)
	}
	return d
}

func (ix *Index) Unavailable() string {
	if ix.s.KillSwitch {
		return routing.ExitBlock
	}
	return routing.ExitDirect
}

func (ix *Index) AfterRefusal(reason string) string {
	switch reason {
	case ReasonExit, ReasonDown, ReasonMissing:
		return ix.Unavailable()
	}
	return routing.ExitBlock
}

// Refused is where a connection goes when its exit did not take it. A strict app goes nowhere.
func (ix *Index) Refused(d Decision, reason string) string {
	if d.Strict {
		return routing.ExitBlock
	}
	return ix.AfterRefusal(reason)
}

func (ix *Index) isStrict(p string) bool {
	base, _, _ := deviceapi.ParseAppTarget(p)
	_, own := ix.apps[p]
	return ix.strict[p] || !own && ix.strict[base]
}

func (ix *Index) rulesDefault() string {
	if ix.s.Rules.Default == "" {
		return routing.ExitDirect
	}
	return ix.s.Rules.Default
}

func restrictiveness(e string) int {
	switch e {
	case routing.ExitBlock:
		return 2
	case routing.ExitDirect:
		return 0
	}
	return 1
}

func (ix *Index) lookupAppExit(p string) (string, bool) {
	if e, ok := ix.apps[p]; ok {
		return e, true
	}
	if base, u, ok := deviceapi.ParseAppTarget(p); ok && u > 0 {
		e, ok := ix.apps[base]
		return e, ok
	}
	return "", false
}

func (ix *Index) appDefault(pkgs []string) (string, string) {
	best, source := "", SourceDefault
	consider := func(e, src string) {
		r, rb := restrictiveness(e), restrictiveness(best)
		if best == "" || r > rb || (r == rb && e < best) {
			best, source = e, src
		}
	}
	for _, p := range pkgs {
		if e, ok := ix.lookupAppExit(p); ok {
			consider(e, SourceApp)
		} else {
			consider(ix.rulesDefault(), SourceDefault)
		}
	}
	if best == "" {
		return ix.rulesDefault(), SourceDefault
	}
	return best, source
}

func (ix *Index) MayLeaveDirect(pkgs []string) bool {
	if len(pkgs) == 0 && ix.rulesDefault() != routing.ExitDirect {
		return true
	}
	for _, p := range pkgs {
		e, ok := ix.lookupAppExit(p)
		if !ok {
			e = ix.rulesDefault()
		}
		if e != routing.ExitDirect {
			return true
		}
	}
	for _, r := range ix.s.Rules.Rules {
		if r.Enabled && r.Exit != routing.ExitDirect && ix.couldMatch(r, pkgs) {
			return true
		}
	}
	return false
}

func appMatches(rulePkg string, pkgs []string) bool {
	if slices.Contains(pkgs, rulePkg) {
		return true
	}
	cp, cu, cok := deviceapi.ParseAppTarget(rulePkg)
	if !cok || cu != 0 {
		return false
	}
	for _, p := range pkgs {
		if pp, _, pok := deviceapi.ParseAppTarget(p); pok && pp == cp {
			return true
		}
	}
	return false
}

func (ix *Index) couldMatch(r routing.Rule, pkgs []string) bool {
	for _, c := range r.Conditions {
		if c.Kind == "app" && !appMatches(c.Value, pkgs) {
			return false
		}
	}
	return true
}
