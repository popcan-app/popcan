package netapply

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
)

// glanceWait is how long the panel waits for the phone before it is told what was known last.
const glanceWait = 2 * time.Second

// networks are those around the phone. They are not known while its machine did not name both kinds: then there is no plan.
func (a *Applier) networks(ctx context.Context) (wire.Networks, bool) {
	if a.o.Machines != nil {
		site, err := a.o.Machines.Site(ctx)
		if err != nil {
			return wire.Networks{}, false
		}
		if site.Machine != "" {
			return site.Networks, len(site.Networks.Guard) > 0 && len(site.Networks.Home) > 0
		}
	}
	var n wire.Networks
	if a.o.Guard != nil {
		n.Guard = a.o.Guard(ctx)
	}
	if a.o.LAN != nil {
		n.Home = a.o.LAN(ctx)
	}
	return n, true
}

func exitDNS(e network.Exit) []string {
	if e.Kind == exits.KindMachine {
		return []string{wire.Names.Addr().String()}
	}
	return e.DNS
}

// direct is for the exit on the phone's own machine: its traffic would go there and back.
func direct(in *netplan.Input, here string) {
	at := func(exit string) string {
		if exit == here {
			return routing.ExitDirect
		}
		return exit
	}
	in.Rules.Default = at(in.Rules.Default)
	in.Rules.Rules = slices.Clone(in.Rules.Rules)
	for i := range in.Rules.Rules {
		in.Rules.Rules[i].Exit = at(in.Rules.Rules[i].Exit)
	}
	for pkg, exit := range in.AppExits {
		in.AppExits[pkg] = at(exit)
	}
}

// glance is fleetDevice for the panel, which gets an answer also while the phone's machine is about to be called away.
func (a *Applier) glance(ctx context.Context) (fleet.Device, bool) {
	if a.o.Machines == nil {
		return a.fleetDevice(ctx)
	}
	if site, err := a.o.Machines.Site(ctx); err == nil && site.Machine == "" {
		return a.fleetDevice(ctx)
	}
	ctx, stop := context.WithTimeout(ctx, glanceWait)
	defer stop()
	fd, ok := a.fleetDevice(ctx)
	d := &a.d
	d.dmu.Lock()
	defer d.dmu.Unlock()
	if ok {
		d.last = fd
		return fd, true
	}
	return d.last, d.last.ID != ""
}

func (a *Applier) changed() <-chan struct{} {
	if a.o.Machines == nil {
		return nil
	}
	return a.o.Machines.Changed()
}

// back applies everything again at once: the phone is somewhere else, or nobody knows what it did meanwhile.
func (a *Applier) back() {
	d := &a.d
	d.dmu.Lock()
	d.failures, d.retryAt = 0, time.Time{}
	d.dmu.Unlock()
	a.Connected()
}

// Uses are the apps of the phone that lose the internet without the machine. An empty id is every app without an exit of its own.
func (a *Applier) Uses(ctx context.Context, machine string) ([]machines.Use, error) {
	routes, err := a.o.Network.ExitRoutes(ctx)
	if err != nil {
		return nil, err
	}
	choices, err := a.Choices(ctx)
	if err != nil {
		return nil, err
	}
	here, err := a.o.Network.PhoneMachine(ctx)
	if err != nil {
		return nil, err
	}
	for pkg, c := range choices {
		if c.State == routing.ChosenExit {
			routes[c.Exit] = append(routes[c.Exit], network.ExitRoute{Package: pkg})
		}
	}
	own, found := network.ExitOfMachine(machine), map[machines.Use]bool{}
	for exit, list := range routes {
		kind := machines.UseExit
		switch {
		case here == machine && exit != own:
			kind = machines.UseRouted
		case here == machine || exit != own:
			continue
		}
		for _, r := range list {
			found[machines.Use{Kind: kind, ID: r.Package}] = true
		}
	}
	return slices.SortedFunc(maps.Keys(found), func(x, y machines.Use) int { return cmp.Or(cmp.Compare(x.Kind, y.Kind), cmp.Compare(x.ID, y.ID)) }), nil
}
