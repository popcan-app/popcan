package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/closedlist"
	"github.com/popcan-app/popcan/internal/mcp"
	"github.com/popcan-app/popcan/internal/mcpservices"
)

func (a *App) wireMCPServices(ctx context.Context, now func() time.Time) {
	ag := &a.Agents
	lists := closedlist.New(closedlist.Deps{Functions: ag.Skills, Runs: ag.Runs, Ready: ag.Box, Days: closedlist.Counted{Q: a.Store.Q}, Now: now})
	ag.Services = mcpservices.New(mcpservices.Deps{
		Q: a.Store.Q, Functions: ag.Skills, Box: ag.Box, Lists: lists, Limits: a.Surfaces.SendLimits, MaxIdle: a.Auth.TokenMaxAge, Now: now,
		Files: ag.Skills, Runs: ag.Runs,
	})
	ag.Skills.OnDeclared(a.syncServices)
	a.background(ctx, a.keepServices)
	mcpservices.Register(a.API, ag.Services)
	a.API.Mux.Handle(mcp.ServicePath, mcp.ServiceHandler(mcp.ServiceConfig{
		Version: Version,
		Enabled: func(ctx context.Context) bool { return a.Settings.Bool(ctx, "mcp.enabled") },
		Open: func(ctx context.Context, service, key string) (mcp.Opened, error) {
			d, err := ag.Services.Open(ctx, service, key)
			if err != nil {
				return nil, err
			}
			return d, nil
		},
		OnCall: func(ctx context.Context, id, label string) { _ = ag.Usage.RecordClient(ctx, id, label) },
	}))
}
