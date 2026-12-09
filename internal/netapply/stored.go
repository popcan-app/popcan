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

func routeOnly(pkg string) deviceapi.NetAppChoice {
	route := netplan.RouteID
	return deviceapi.NetAppChoice{Package: pkg, Route: &route}
}

func loose(route string) bool { return route == "" || route == routing.ExitDirect }

func planStored(st deviceapi.NetState, plan netplan.Plan) storedCalls {
	installed := map[string]bool{}
	for _, u := range plan.Sidecar.UIDs {
		for _, p := range u.Packages {
			installed[p] = true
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
			out.clear = out.clear || loose(a.Route) == (plan.Default == netplan.RouteID)
		case !installed[a.Package]:
			have[a.Package] = a
		}
	}
	want := map[string]deviceapi.NetAppChoice{}
	for _, w := range plan.Pending {
		want[w.Package] = w
	}
	ix := netplan.NewIndex(&plan.Sidecar)
	added := 0
	for _, pkg := range slices.Sorted(maps.Keys(have)) {
		a := have[pkg]
		if w, ok := want[pkg]; ok {
			if a.Route != netplan.RouteID {
				out.tight = append(out.tight, routeOnly(pkg))
			}
			if a.Route != netplan.RouteID || a.Mitm != (w.Mitm != nil && *w.Mitm) {
				out.set = append(out.set, w)
			}
			continue
		}
		protected := ix.MayLeaveDirect([]string{pkg})
		switch {
		case loose(a.Route) && protected && plan.Default != netplan.RouteID:
			out.tight = append(out.tight, routeOnly(pkg))
			out.set = append(out.set, routeOnly(pkg))
		case loose(a.Route):
			out.early = append(out.early, deviceapi.NetAppChoice{Package: pkg, Remove: true})
		case !protected:
			out.late = append(out.late, deviceapi.NetAppChoice{Package: pkg, Remove: true})
		}
	}
	for _, w := range plan.Pending {
		if _, ok := have[w.Package]; !ok {
			out.tight = append(out.tight, routeOnly(w.Package))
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
			calls.tight = append(calls.tight, routeOnly(w.Package))
		}
	}
	if err := setApps(ctx, c, calls.early); err != nil {
		return err
	}
	if err := setApps(ctx, c, calls.tight); err != nil {
		return err
	}
	choices := tightened(before, plan, flipped, cleared)
	if err := setApps(ctx, c, slices.DeleteFunc(slices.Clone(choices), func(x deviceapi.NetAppChoice) bool { return !routed(x) })); err != nil {
		return err
	}
	return setApps(ctx, c, slices.DeleteFunc(choices, routed))
}

func steerStored(ctx context.Context, c *deviceapi.Client, plan netplan.Plan, st deviceapi.NetState) error {
	if plan.Default != routing.ExitDirect {
		var err error
		if st, err = c.NetDefaultSet(ctx, plan.Default, false); err != nil {
			return step("net.default.set", err)
		}
	}
	calls := planStored(st, plan)
	if calls.clear {
		if _, err := clearUnderRoute(ctx, c, st); err != nil {
			return err
		}
		calls = storedCalls{set: plan.Pending}
	}
	for _, list := range [][]deviceapi.NetAppChoice{calls.early, calls.set, steeredFirst(plan.Apps), calls.late} {
		if err := setApps(ctx, c, list); err != nil {
			return err
		}
	}
	if plan.Default != routing.ExitDirect {
		return nil
	}
	st, err := c.NetDefaultSet(ctx, plan.Default, false)
	if err != nil {
		return step("net.default.set", err)
	}
	if st.NewApps != deviceapi.NewAppsReject && slices.ContainsFunc(st.Apps, func(a deviceapi.NetApp) bool { return a.UID == 0 && !loose(a.Route) }) {
		if _, err := c.NetDefaultSet(ctx, netplan.RouteID, false); err != nil {
			return step("net.default.set", err)
		}
		return &stepError{code: "net.default.set:newApps"}
	}
	return nil
}
