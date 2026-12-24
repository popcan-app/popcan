package netapply

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

// Wish is what the approved declaration of an app asks for. The owner's own choice for the app always comes first.
type Wish struct {
	routing.Wish
	// Private keeps the app's traffic from being decrypted.
	Private bool
}

func (a *Applier) offers(list []network.Exit) []routing.Offer {
	up := map[string]bool{}
	for _, h := range a.Health() {
		up[h.ID] = h.State == exits.Up
	}
	out := make([]routing.Offer, 0, len(list))
	for _, e := range list {
		if e.Enabled {
			out = append(out, routing.Offer{ID: e.ID, Country: e.Country, Tags: e.Tags, Up: a.o.Pool == nil || up[e.ID]})
		}
	}
	return out
}

func (a *Applier) wishes() map[string]Wish {
	if a.o.Declared == nil {
		return nil
	}
	return a.o.Declared()
}

// choices are what the declarations come to now, without the apps the owner chose an exit for.
func (a *Applier) choices(list []network.Exit, owner map[string]string) map[string]routing.Choice {
	out := map[string]routing.Choice{}
	var offers []routing.Offer
	for pkg, w := range a.wishes() {
		if _, chosen := owner[pkg]; chosen || !deviceapi.ValidPackage(pkg) {
			continue
		}
		if offers == nil {
			offers = a.offers(list)
		}
		if c := routing.Choose(w.Wish, offers); c.State != routing.ChosenNone {
			out[pkg] = c
		}
	}
	return out
}

func (a *Applier) allow(choices map[string]routing.Choice) {
	ids := []string{}
	for _, c := range choices {
		if c.State == routing.ChosenExit {
			ids = append(ids, c.Exit)
		}
	}
	a.o.Network.AllowDeclared(ids)
}

// declare adds the declarations to the plan under the owner's choices.
func (a *Applier) declare(in *netplan.Input, list []network.Exit) {
	choices := a.choices(list, in.AppExits)
	a.allow(choices)
	for pkg, c := range choices {
		if len(in.AppExits) >= netplan.MaxAppExits {
			a.o.Log.Warn("too many apps have an exit of their own; a declared one is left out", "app", pkg)
			continue
		}
		in.AppExits[pkg] = c.Exit
		if c.Strict {
			if in.Strict == nil {
				in.Strict = map[string]bool{}
			}
			in.Strict[pkg] = true
		}
	}
}

// private keeps the traffic of an app undecrypted when its declaration asks and the owner set nothing for it.
func (a *Applier) private(in []traffic.AppPolicy) []traffic.AppPolicy {
	wishes := a.wishes()
	for _, pkg := range slices.Sorted(maps.Keys(wishes)) {
		if !wishes[pkg].Private || slices.ContainsFunc(in, func(p traffic.AppPolicy) bool { return p.Package == pkg && !p.Default }) {
			continue
		}
		if len(in) >= netplan.MaxAppExits {
			a.o.Log.Warn("too many apps have a capture setting of their own; a declared one is left out", "app", pkg)
			break
		}
		in = append(in, traffic.AppPolicy{Package: pkg, Mode: traffic.Never})
	}
	return in
}

// Choices are where the declared apps go now; the owner's choices are left out.
func (a *Applier) Choices(ctx context.Context) (map[string]routing.Choice, error) {
	list, err := a.o.Network.Exits(ctx)
	if err != nil {
		return nil, err
	}
	owner, err := a.o.Network.AppExits(ctx)
	if err != nil {
		return nil, err
	}
	return a.choices(list, owner), nil
}

func (a *Applier) openChoices(ctx context.Context) (map[string]routing.Choice, error) {
	a.gate.Lock()
	defer a.gate.Unlock()
	now, err := a.Choices(ctx)
	if err == nil {
		a.allow(now)
	}
	return now, err
}

// WatchChoices applies the plan again when an exit coming up or going down moves a declared app, and keeps the gate to
// the exits in step also while no phone is there to apply to.
func (a *Applier) WatchChoices(ctx context.Context, every time.Duration) {
	var last map[string]routing.Choice
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if now, err := a.openChoices(ctx); err == nil {
			if last != nil && !maps.Equal(now, last) {
				a.Kick()
			}
			last = now
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
