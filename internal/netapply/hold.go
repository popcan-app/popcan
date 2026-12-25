package netapply

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
)

func routed(c deviceapi.NetAppChoice) bool { return c.Route != nil && *c.Route != routing.ExitDirect }

func (a *Applier) tighten(ctx context.Context, plan netplan.Plan) error {
	if plan.Default == routing.ExitDirect && !slices.ContainsFunc(plan.Apps, routed) && len(plan.Pending) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, TightenWait)
	defer cancel()
	return a.o.Fleet.Do(ctx, func(c *deviceapi.Client) error { return tighten(ctx, c, plan) })
}

func tighten(ctx context.Context, c *deviceapi.Client, plan netplan.Plan) error {
	before, err := c.NetState(ctx)
	if err != nil {
		return step("net.state", err)
	}
	if !slices.Equal(before.Routes, plan.Routes) || before.Mitm == nil {
		if _, err := c.NetRoutesSet(ctx, plan.Routes, &plan.Mitm); err != nil {
			return step("net.routes.set", err)
		}
	}
	if plan.Stored {
		if err := tightenStored(ctx, c, plan, before); !refused(err) {
			return err
		}
		plan = unstored(plan)
		if before, err = c.NetState(ctx); err != nil {
			return step("net.state", err)
		}
	}
	flipped, cleared := false, false
	if plan.Default != routing.ExitDirect {
		now := before
		if before.Default.Route != plan.Default {
			if now, err = c.NetDefaultSet(ctx, plan.Default, false); err != nil {
				return step("net.default.set", err)
			}
			flipped = true
		}
		if hasLooseLeftover(now, plan) || (c.Hello().Has("pendingChoices") && crowded(now, plan)) {
			if _, err := c.NetAppsClear(ctx); err != nil {
				return step("net.apps.clear", err)
			}
			cleared = true
		}
	}
	_, err = setInstalled(ctx, c, plan, tightened(before, plan, flipped, cleared))
	return err
}

// setInstalled sends the choices of installed apps, the routed ones first, and returns those the phone refused. A
// refused app that must not leave directly follows the default, which then goes to the sidecar.
func setInstalled(ctx context.Context, c *deviceapi.Client, plan netplan.Plan, choices []deviceapi.NetAppChoice) ([]deviceapi.NetAppChoice, error) {
	left, err := setEach(ctx, c, steeredFirst(choices))
	if err != nil || !slices.ContainsFunc(left, routed) {
		return left, err
	}
	st, err := c.NetState(ctx)
	if err != nil {
		return left, step("net.state", err)
	}
	out := map[int]bool{}
	for _, x := range left {
		out[x.UID] = true
	}
	open := slices.ContainsFunc(left, func(x deviceapi.NetAppChoice) bool {
		return routed(x) && slices.ContainsFunc(st.Apps, func(a deviceapi.NetApp) bool {
			return loose(a.Route) && (a.UID == x.UID || a.User == x.User && (a.Package == x.Package || slices.Contains(a.Packages, x.Package)))
		})
	})
	flipped := st.Default.Route != netplan.RouteID
	switch {
	case open:
		if _, err := clearUnderRoute(ctx, c, st); err != nil {
			return left, err
		}
	case flipped:
		if _, err := c.NetDefaultSet(ctx, netplan.RouteID, false); err != nil {
			return left, step("net.default.set", err)
		}
	default:
		return left, nil
	}
	again := slices.DeleteFunc(tightened(st, plan, flipped, open), func(x deviceapi.NetAppChoice) bool { return out[x.UID] })
	more, err := setEach(ctx, c, steeredFirst(again))
	return append(left, more...), err
}

func setEach(ctx context.Context, c *deviceapi.Client, choices []deviceapi.NetAppChoice) ([]deviceapi.NetAppChoice, error) {
	left := []deviceapi.NetAppChoice{}
	splits := MaxSplits
	var send func([]deviceapi.NetAppChoice) error
	send = func(list []deviceapi.NetAppChoice) error {
		_, err := c.NetAppsSet(ctx, list)
		if err == nil {
			return nil
		}
		if code := deviceapi.Code(err); code != "bad_params" && code != "not_found" {
			return step("net.apps.set", err)
		}
		if len(list) == 1 || splits == 0 {
			left = append(left, list...)
			return nil
		}
		splits--
		if err := send(list[:len(list)/2]); err != nil {
			return err
		}
		return send(list[len(list)/2:])
	}
	for chunk := range slices.Chunk(choices, AppsChunk) {
		if err := send(chunk); err != nil {
			return left, err
		}
	}
	return left, nil
}

func targetsOf(choices []deviceapi.NetAppChoice) []string {
	out := []string{}
	for _, x := range choices {
		out = append(out, x.Target())
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func setApps(ctx context.Context, c *deviceapi.Client, choices []deviceapi.NetAppChoice) error {
	for chunk := range slices.Chunk(choices, AppsChunk) {
		if _, err := c.NetAppsSet(ctx, chunk); err != nil {
			return step("net.apps.set", err)
		}
	}
	return nil
}

func hasLooseLeftover(st deviceapi.NetState, plan netplan.Plan) bool {
	ix := netplan.NewIndex(&plan.Sidecar)
	return slices.ContainsFunc(st.Apps, func(a deviceapi.NetApp) bool {
		return a.UID == 0 && a.Route == routing.ExitDirect && (a.Package == "" || ix.MayLeaveDirect([]string{a.Target()}))
	})
}

func crowded(st deviceapi.NetState, plan netplan.Plan) bool {
	missing := 0
	for _, a := range st.Apps {
		if a.UID == 0 {
			missing++
		}
	}
	return missing+len(plan.Apps) > deviceapi.MaxNetChoices
}

func tightened(st deviceapi.NetState, plan netplan.Plan, flipped, cleared bool) []deviceapi.NetAppChoice {
	stored := map[int]deviceapi.NetApp{}
	for _, a := range st.Apps {
		if a.UID != 0 {
			stored[a.UID] = a
		}
	}
	out := []deviceapi.NetAppChoice{}
	for _, want := range plan.Apps {
		cur, known := stored[want.UID]
		if !known {
			cur.Route = st.Default.Route
		}
		if cur.Route == "" {
			cur.Route = routing.ExitDirect
		}
		route := routing.ExitDirect
		if routed(want) || cur.Route != routing.ExitDirect {
			route = netplan.RouteID
		}
		if !cleared && cur.Route == route && (known || !flipped) {
			continue
		}
		c := deviceapi.NetAppChoice{Package: want.Package, User: want.User, UID: want.UID, Route: &route}
		if cleared && cur.Mitm {
			c.Mitm = &cur.Mitm
			if cur.Decrypt != "" {
				c.Decrypt = &cur.Decrypt
			}
		}
		out = append(out, c)
	}
	return out
}
