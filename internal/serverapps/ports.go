package serverapps

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// givePorts gives every page of an app that has none the smallest free port, the main page first. When none is left a page
// opens by its name alone.
func givePorts(ctx context.Context, q *db.Queries, app string, p spec.Plan) error {
	if p.Web == nil {
		return nil
	}
	rows, err := q.ServerAppList(ctx)
	if err != nil {
		return err
	}
	pages, err := q.PagePorts(ctx)
	if err != nil {
		return err
	}
	taken := map[int64]bool{}
	for _, r := range rows {
		taken[r.Port] = true
	}
	for _, x := range pages {
		taken[x.Port] = true
	}
	next := func() int64 {
		for port := int64(config.FirstAppPort); port <= config.LastAppPort; port++ {
			if !taken[port] {
				taken[port] = true
				return port
			}
		}
		return 0
	}
	if !slices.ContainsFunc(rows, func(r db.ServerApp) bool { return r.ID == app && r.Port > 0 }) {
		if port := next(); port > 0 {
			if _, err := q.ServerAppPortSet(ctx, db.ServerAppPortSetParams{Port: port, ID: app}); err != nil {
				return err
			}
		}
	}
	for _, x := range p.Pages {
		if slices.ContainsFunc(pages, func(had db.ServerAppPagePort) bool { return had.App == app && had.Service == x.Service }) {
			continue
		}
		port := next()
		if port == 0 {
			return nil
		}
		if err := q.PagePortPut(ctx, db.PagePortPutParams{App: app, Service: x.Service, Port: port}); err != nil {
			return err
		}
	}
	return nil
}

// portsBack gives an app that was put away the ports it had, and others where somebody has them now.
func portsBack(ctx context.Context, q *db.Queries, k awayKept) error {
	rows, err := q.ServerAppList(ctx)
	if err != nil {
		return err
	}
	pages, err := q.PagePorts(ctx)
	if err != nil {
		return err
	}
	free := func(port int64) bool {
		return port > 0 && !slices.ContainsFunc(rows, func(r db.ServerApp) bool { return r.Port == port }) &&
			!slices.ContainsFunc(pages, func(x db.ServerAppPagePort) bool { return x.Port == port })
	}
	if free(k.App.Port) {
		if _, err := q.ServerAppPortSet(ctx, db.ServerAppPortSetParams{Port: k.App.Port, ID: k.App.ID}); err != nil {
			return err
		}
	}
	for _, x := range k.Ports {
		if free(x.Port) {
			if err := q.PagePortPut(ctx, db.PagePortPutParams(x)); err != nil {
				return err
			}
		}
	}
	p := spec.Plan{}
	if runs := k.runs(); runs != nil {
		p = runs.plan
	}
	if p.Web == nil && k.App.Port > 0 {
		p.Web = &spec.Web{}
	}
	p.Pages = slices.Clone(p.Pages)
	for _, x := range k.Ports {
		if !slices.ContainsFunc(p.Pages, func(had spec.Page) bool { return had.Service == x.Service }) {
			p.Pages = append(p.Pages, spec.Page{Service: x.Service})
		}
	}
	return givePorts(ctx, q, k.App.ID, p)
}

// switchPlan says which plan of an app runs from now on. It is false when nobody agreed to that one.
func switchPlan(ctx context.Context, q *db.Queries, app, hash string, p spec.Plan) (bool, error) {
	n, err := q.ServerAppPlanSwitch(ctx, db.ServerAppPlanSwitchParams{Plan: hash, Title: p.Title, ID: app})
	if err != nil || n == 0 {
		return false, err
	}
	return true, givePorts(ctx, q, app, p)
}
