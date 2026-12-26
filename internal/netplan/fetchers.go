package netplan

import (
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/routing"
)

const (
	DownloadsPackage = "com.android.providers.downloads"

	ReasonStrictest = "strictest-app"
	ReasonMixed     = "several-exits"

	DownloadsWaiting = "waiting"
	DownloadsRefused = "refused"

	WhyApps    = "apps"
	WhyMissing = "missing"
	WhyBlocked = "blocked"
	WhyMixed   = "mixed"
	WhyUnknown = "unknown"
)

// fetchers are system apps that fetch what other apps name, with sockets and lookups of their own.
var fetchers = []string{DownloadsPackage, "com.android.systemui"}

func fetches(pkgs []string) bool {
	return slices.ContainsFunc(pkgs, func(p string) bool {
		base, _, _ := strings.Cut(p, "@")
		return slices.Contains(fetchers, base)
	})
}

// named are the apps with a word of their own, installed or not. Every other app is decided alike.
func named(s *Sidecar) []string {
	out := []string{}
	for _, a := range s.Apps {
		out = append(out, a.Package)
	}
	for _, r := range s.Rules.Rules {
		if !r.Enabled {
			continue
		}
		for _, c := range r.Conditions {
			if c.Kind == "app" {
				out = append(out, c.Value)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (ix *Index) strictest(d Decision, c Conn, t time.Time) Decision {
	d = stricter(d, ix.decide(nil, c, t))
	for _, p := range ix.named {
		if d.Exit == routing.ExitBlock {
			break
		}
		d = stricter(d, ix.decide([]string{p}, c, t))
	}
	return d
}

func stricter(d, o Decision) Decision {
	strict := d.Strict || o.Strict
	rd, ro := restrictiveness(d.Exit), restrictiveness(o.Exit)
	switch {
	case ro > rd:
		d = o
		if d.Reason == "" {
			d.Reason = ReasonStrictest
		}
	case ro == rd && d.Exit != o.Exit:
		d.Exit, d.Wanted, d.Reason = routing.ExitBlock, routing.ExitBlock, ReasonMixed
	}
	d.Strict = strict
	return d
}

// Downloads says why downloads do not go on, and the apps that keep them.
type Downloads struct {
	State string   `json:"state" enum:"waiting,refused" doc:"waiting: the phone holds them and they go on by themselves later; refused: the rules refuse them"`
	Why   string   `json:"why" enum:"apps,missing,blocked,mixed,unknown" doc:"apps: apps have a connection of their own or are blocked; missing: the same of apps that are not installed; blocked: an app, or everything, is blocked; mixed: apps leave through different connections"`
	Apps  []string `json:"apps" doc:"The apps that keep downloads, with @user for a copy"`
}

func (ix *Index) Downloads(held bool, now time.Time) *Downloads {
	if held {
		return ix.waiting()
	}
	if !ix.MayLeaveDirect([]string{DownloadsPackage}) {
		return nil
	}
	c := Conn{Packages: []string{DownloadsPackage}, Time: now}
	d := ix.Decide(c)
	if d.Exit != routing.ExitBlock {
		return nil
	}
	out := &Downloads{State: DownloadsRefused, Why: WhyBlocked, Apps: []string{}}
	t := now.In(ix.loc)
	if ix.decide(nil, c, t).Exit == routing.ExitBlock {
		return out
	}
	others := []string{}
	for _, p := range ix.named {
		switch ix.decide([]string{p}, c, t).Exit {
		case routing.ExitBlock:
			out.Apps = append(out.Apps, p)
		case routing.ExitDirect:
		default:
			others = append(others, p)
		}
	}
	if len(out.Apps) == 0 {
		out.Why, out.Apps = WhyMixed, others
	}
	return out
}

func (ix *Index) waiting() *Downloads {
	there := map[string]bool{}
	for t := range ix.s.targets() {
		base, _, _ := strings.Cut(t, "@")
		there[t], there[base] = true, true
	}
	here, missing := []string{}, []string{}
	for _, p := range ix.named {
		if !ix.MayLeaveDirect([]string{p}) {
			continue
		}
		if there[p] {
			here = append(here, p)
		} else {
			missing = append(missing, p)
		}
	}
	switch {
	case len(here) > 0:
		return &Downloads{State: DownloadsWaiting, Why: WhyApps, Apps: here}
	case len(missing) > 0:
		return &Downloads{State: DownloadsWaiting, Why: WhyMissing, Apps: missing}
	}
	return &Downloads{State: DownloadsWaiting, Why: WhyUnknown, Apps: []string{}}
}
