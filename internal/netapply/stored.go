package netapply

import (
	"context"
	"maps"
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
)

type storedCalls struct {
	early, tight, set, late []deviceapi.NetAppChoice
	clear                   bool
}

func routeOnly(pkg string, user int) deviceapi.NetAppChoice {
	route := netplan.RouteID
	return deviceapi.NetAppChoice{Package: pkg, User: user, Route: &route}
}

func loose(route string) bool { return route == "" || route == routing.ExitDirect }

func planStored(st deviceapi.NetState, plan netplan.Plan) storedCalls {
	installed := map[string]bool{}
	users := map[int]bool{0: true}
	for _, u := range plan.Sidecar.UIDs {
		users[u.UID/100000] = true
		for _, p := range u.Packages {
			installed[deviceapi.FormatAppTarget(p, u.UID/100000)] = true
		}
	}
	uids := map[int]bool{}
	have := map[string]deviceapi.NetApp{}
	var out storedCalls
	for _, a := range st.Apps {
		switch {
		case a.UID != 0:
			uids[a.UID] = true
		case a.Package == "":
			out.clear = out.clear || loose(a.Route) == (plan.Default == netplan.RouteID) || a.Mitm || !users[a.User]
		case !installed[a.Target()]:
			have[a.Target()] = a
		}
	}
	want := map[string]deviceapi.NetAppChoice{}
	for _, w := range plan.Pending {
		want[w.Target()] = w
	}
	ix := netplan.NewIndex(&plan.Sidecar)
	added := 0
	for _, target := range slices.Sorted(maps.Keys(have)) {
		a := have[target]
		if w, ok := want[target]; ok {
			if a.Route != netplan.RouteID {
				out.tight = append(out.tight, routeOnly(a.Package, a.User))
			}
			if a.Route != netplan.RouteID || a.Mitm != (w.Mitm != nil && *w.Mitm) {
				out.set = append(out.set, w)
			}
			continue
		}
		protected := users[a.User] && ix.MayLeaveDirect([]string{target})
		switch {
		case loose(a.Route) && protected && plan.Default != netplan.RouteID:
			out.tight = append(out.tight, routeOnly(a.Package, a.User))
			out.set = append(out.set, routeOnly(a.Package, a.User))
		case loose(a.Route):
			out.early = append(out.early, deviceapi.NetAppChoice{Package: a.Package, User: a.User, Remove: true})
		case !protected:
			out.late = append(out.late, deviceapi.NetAppChoice{Package: a.Package, User: a.User, Remove: true})
		}
	}
	for _, w := range plan.Pending {
		if _, ok := have[w.Target()]; !ok {
			out.tight = append(out.tight, routeOnly(w.Package, w.User))
			out.set = append(out.set, w)
			added++
		}
	}
	for _, c := range plan.Apps {
		if !uids[c.UID] {
			added++
		}
	}
	out.clear = out.clear || len(st.Apps)-len(out.early)+added > deviceapi.MaxNetChoices
	return out
}

func unstored(plan netplan.Plan) netplan.Plan {
	if len(plan.Pending) > 0 {
		plan.Default = netplan.RouteID
	}
	plan.Stored, plan.Pending = false, nil
	return plan
}

func refused(err error) bool { return ErrorCode(err) == "net.apps.set:bad_params" }

// clearStored drops every choice. Nothing is let out by it: either the default is the route meanwhile, or the plan has
// every app direct and the sidecar knows it.
func clearStored(ctx context.Context, c *deviceapi.Client, st deviceapi.NetState, plan netplan.Plan) error {
	if !allDirect(plan) {
		_, err := clearUnderRoute(ctx, c, st)
		return err
	}
	_, err := c.NetAppsClear(ctx)
	return step("net.apps.clear", err)
}

func clearUnderRoute(ctx context.Context, c *deviceapi.Client, st deviceapi.NetState) (bool, error) {
	flipped := false
	if st.Default.Route != netplan.RouteID {
		if _, err := c.NetDefaultSet(ctx, netplan.RouteID, false); err != nil {
			return false, step("net.default.set", err)
		}
		flipped = true
	}
	if _, err := c.NetAppsClear(ctx); err != nil {
		return flipped, step("net.apps.clear", err)
	}
	return flipped, nil
}

func tightenStored(ctx context.Context, c *deviceapi.Client, plan netplan.Plan, before deviceapi.NetState) error {
	st := before
	flipped, cleared := false, false
	if plan.Default != routing.ExitDirect && before.Default.Route != plan.Default {
		var err error
		if st, err = c.NetDefaultSet(ctx, plan.Default, false); err != nil {
			return step("net.default.set", err)
		}
		flipped = true
	}
	calls := planStored(st, plan)
	if calls.clear {
		f, err := clearUnderRoute(ctx, c, st)
		if err != nil {
			return err
		}
		flipped, cleared = flipped || f, true
		calls = storedCalls{}
		for _, w := range plan.Pending {
			calls.tight = append(calls.tight, routeOnly(w.Package, w.User))
		}
	}
	if err := setApps(ctx, c, calls.early); err != nil {
		return err
	}
	if err := setApps(ctx, c, calls.tight); err != nil {
		return err
	}
	_, err := setInstalled(ctx, c, plan, tightened(before, plan, flipped, cleared))
	return err
}

func steerStored(ctx context.Context, c *deviceapi.Client, plan netplan.Plan, st deviceapi.NetState) ([]deviceapi.NetAppChoice, error) {
	if plan.Default != routing.ExitDirect {
		var err error
		if st, err = c.NetDefaultSet(ctx, plan.Default, false); err != nil {
			return nil, step("net.default.set", err)
		}
	}
	calls := planStored(st, plan)
	if calls.clear {
		if err := clearStored(ctx, c, st, plan); err != nil {
			return nil, err
		}
		calls = storedCalls{set: plan.Pending}
	}
	for _, list := range [][]deviceapi.NetAppChoice{calls.early, calls.set} {
		if err := setApps(ctx, c, list); err != nil {
			return nil, err
		}
	}
	left, err := setInstalled(ctx, c, plan, plan.Apps)
	if err != nil {
		return left, err
	}
	if err := setApps(ctx, c, calls.late); err != nil {
		return left, err
	}
	if plan.Default != routing.ExitDirect || slices.ContainsFunc(left, routed) {
		return left, nil
	}
	st, err = c.NetDefaultSet(ctx, plan.Default, false)
	if err != nil {
		return left, step("net.default.set", err)
	}
	if st.NewApps != deviceapi.NewAppsReject && slices.ContainsFunc(st.Apps, func(a deviceapi.NetApp) bool { return a.UID == 0 && !loose(a.Route) }) {
		if _, err := c.NetDefaultSet(ctx, netplan.RouteID, false); err != nil {
			return left, step("net.default.set", err)
		}
		return left, &stepError{code: "net.default.set:newApps"}
	}
	return left, nil
}
