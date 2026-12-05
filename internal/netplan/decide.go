package netplan

import (
	"net/netip"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/routing"
)

const (
	SourceRule    = "rule"
	SourceApp     = "app"
	SourceDefault = "default"

	ReasonMissing    = "exit-missing"
	ReasonKillSwitch = "kill-switch"
)

type Conn struct {
	UID  int
	Addr netip.Addr
	Host string
	Time time.Time
}

type Decision struct {
	Exit     string   `json:"exit"`
	Wanted   string   `json:"wanted"`
	Rule     string   `json:"rule,omitempty"`
	Index    int      `json:"index"`
	Source   string   `json:"source"`
	Packages []string `json:"packages"`
	Reason   string   `json:"reason,omitempty"`
}

type Index struct {
	s    *Sidecar
	uids map[int][]string
	apps map[string]string
	ok   map[string]bool
}

func NewIndex(s *Sidecar) *Index {
	ix := &Index{s: s, uids: map[int][]string{}, apps: map[string]string{}, ok: map[string]bool{}}
	for _, u := range s.UIDs {
		ix.uids[u.UID] = u.Packages
	}
	for _, a := range s.Apps {
		ix.apps[a.Package] = a.Exit
	}
	for _, e := range s.Exits {
		ix.ok[e] = true
	}
	return ix
}

func (ix *Index) Packages(uid int) ([]string, bool) {
	p, ok := ix.uids[uid]
	return p, ok
}

func (ix *Index) Decide(c Conn) Decision {
	pkgs := ix.uids[c.UID]
	d := Decision{Index: -1, Packages: slices.Clone(pkgs)}
	if d.Packages == nil {
		d.Packages = []string{}
	}
	apps := pkgs
	if len(apps) == 0 {
		apps = []string{""}
	}
	best := -1
	for _, p := range apps {
		q := routing.Request{Device: ix.s.Device, App: p, Host: c.Host, Addr: c.Addr, Time: c.Time}
		if i := routing.Match(ix.s.Rules, q); i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	switch {
	case best >= 0:
		r := ix.s.Rules.Rules[best]
		d.Wanted, d.Rule, d.Index, d.Source = r.Exit, r.ID, best, SourceRule
	default:
		d.Wanted, d.Source = ix.appDefault(pkgs), SourceApp
		if d.Wanted == "" {
			d.Wanted, d.Source = ix.s.Rules.Default, SourceDefault
			if d.Wanted == "" {
				d.Wanted = routing.ExitDirect
			}
		}
	}
	d.Exit = d.Wanted
	if d.Exit != routing.ExitDirect && d.Exit != routing.ExitBlock && !ix.ok[d.Exit] {
		d.Reason = ReasonMissing
		d.Exit = ix.Unavailable()
	}
	return d
}

func (ix *Index) Unavailable() string {
	if ix.s.KillSwitch {
		return routing.ExitBlock
	}
	return routing.ExitDirect
}

func (ix *Index) appDefault(pkgs []string) string {
	for _, p := range pkgs {
		if e, ok := ix.apps[p]; ok {
			return e
		}
	}
	return ""
}

func (ix *Index) MayLeaveDirect(pkgs []string) bool {
	def := ix.appDefault(pkgs)
	if def == "" {
		def = ix.s.Rules.Default
	}
	if def != "" && def != routing.ExitDirect {
		return true
	}
	for _, r := range ix.s.Rules.Rules {
		if r.Enabled && r.Exit != routing.ExitDirect && ix.couldMatch(r, pkgs) {
			return true
		}
	}
	return false
}

func (ix *Index) couldMatch(r routing.Rule, pkgs []string) bool {
	for _, c := range r.Conditions {
		switch c.Kind {
		case "device":
			if c.Value != ix.s.Device {
				return false
			}
		case "app":
			if !slices.Contains(pkgs, c.Value) {
				return false
			}
		}
	}
	return true
}
