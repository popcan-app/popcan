package app

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/api"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/tunnel"
)

// appLabels are the names apps should have, none while the part is off.
func (a *App) appLabels(ctx context.Context) (map[string]string, error) {
	if !a.serverAppsOn(ctx) {
		return nil, nil
	}
	if a.serverSide.names == nil {
		return nil, errors.New("the door is not there yet")
	}
	return a.serverSide.names.Labels(ctx)
}

func (a *App) appAddress(ctx context.Context, app string) string {
	d := a.theDoor()
	if d == nil || app == "" || !a.serverAppsOn(ctx) {
		return ""
	}
	at, _ := d.AddressOf(ctx, app)
	return at
}

// appsPortClosed says that the machine does not hand the port for apps to this container.
func (a *App) appsPortClosed(ctx context.Context) bool {
	at, err := a.Config.AppsListen()
	if err != nil {
		return true
	}
	own, err := a.ownContainer(ctx)
	return err == nil && !own.HostNetwork && a.placeOf(ctx, at).Port == 0
}

func (a *App) appsNow(ctx context.Context) (reach.AppsNow, error) {
	names, err := a.tunnel.AppNames(ctx)
	if err != nil {
		return reach.AppsNow{}, err
	}
	labels, err := a.serverSide.names.Labels(ctx)
	if err != nil {
		return reach.AppsNow{}, err
	}
	list, err := a.Store.Q.ServerAppList(ctx)
	if err != nil {
		return reach.AppsNow{}, err
	}
	below := a.serverSide.names.Zone(ctx)
	out := reach.AppsNow{Way: reach.WayNone, Below: api.NameOf(below), Zone: names.Zone, Leaving: names.Leaving, Secure: a.appsSecure(ctx), Starting: a.serverSide.engine != nil && a.serverSide.engine.starting(ctx), Problems: []string{}, Apps: []reach.OneAppAddress{}}
	switch {
	case names.On:
		out.Way = reach.WayCloudflare
	case out.Below == appsHereName:
		out.Way = reach.WayHere
	case out.Below != "":
		out.Way = reach.WayOwn
	case a.serverSide.names.Home(ctx).On:
		out.Way = reach.WayPorts
	}
	if at, err := a.Config.AppsListen(); err == nil {
		out.Port = a.placeOf(ctx, at).Port
	}
	switch {
	case names.On:
		st, err := a.tunnel.Status(ctx)
		if err != nil {
			return reach.AppsNow{}, err
		}
		if st.State != tunnel.StateConnected {
			out.Problems = append(out.Problems, reach.NoTunnel)
		}
	case out.Way == reach.WayPorts:
		if err := a.portsNow(ctx, &out, list); err != nil {
			return reach.AppsNow{}, err
		}
	case a.appsPortClosed(ctx):
		out.Problems = append(out.Problems, reach.NoPort)
	}
	if out.Way == reach.WayNone && strings.HasPrefix(a.origin(ctx), "http://") && !appdoor.HomeName(api.NameOf(a.origin(ctx))) {
		out.Problems = append(out.Problems, reach.NoSafety)
	}
	if out.Way == reach.WayOwn && a.origin(ctx) == "" {
		out.Problems = append(out.Problems, reach.NoPanel)
	}
	if names.Problem != "" {
		out.Problems = append(out.Problems, names.Problem)
	}
	has, taken := map[string]bool{}, map[string]string{}
	for _, app := range labels {
		has[app] = true
	}
	for _, n := range names.Names {
		if n.Taken && names.On {
			taken[n.App] = n.Host
		}
	}
	for _, r := range list {
		paged, err := a.serverSide.names.HasPage(ctx, r)
		if err != nil {
			return reach.AppsNow{}, err
		}
		if !paged {
			continue
		}
		one := reach.OneAppAddress{App: r.ID, Title: cmp.Or(r.Title, r.ID), State: reach.NameNone, Taken: taken[r.ID]}
		one.Address = a.appAddress(ctx, r.ID)
		switch {
		case one.Address != "":
			one.State, one.Check = reach.NameReady, a.reach.Last(ctx, reach.OneApp+r.ID)
		case has[r.ID]:
			one.State = reach.NameMaking
		case one.Taken != "" || out.Way != reach.WayNone && out.Way != reach.WayPorts:
			one.State = reach.NameTaken
		}
		out.Apps = append(out.Apps, one)
	}
	slices.SortFunc(out.Apps, func(x, y reach.OneAppAddress) int {
		return cmp.Or(strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title)), strings.Compare(x.App, y.App))
	})
	return out, nil
}
