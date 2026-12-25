package app

import (
	"context"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/closedlist"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mcp"
	"github.com/popcan-app/popcan/internal/mcpservices"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/sources"
)

func (a *App) wireMCPServices(ctx context.Context, now func() time.Time) {
	ag := &a.Agents
	lists := closedlist.New(closedlist.Deps{Functions: ag.Skills, Runs: ag.Runs, Ready: ag.Box, Days: closedlist.Counted{Q: a.Store.Q}, Now: now})
	ag.Services = mcpservices.New(mcpservices.Deps{
		Q: a.Store.Q, Functions: ag.Skills, Box: ag.Box, Lists: lists, Limits: a.Surfaces.SendLimits, MaxIdle: a.Auth.TokenMaxAge, Now: now,
		Files: ag.Skills, Runs: ag.Runs, Schedules: serviceSchedules{a}, ChatOf: a.draftChat, Ending: a.keyEnds,
		RequestOf: a.requestOf, Ended: a.endAsks,
		Repairing: func(ctx context.Context, ref string) bool { return ag.Repairs != nil && ag.Repairs.Repairing(ctx, ref) },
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

// requestOf is the Inbox item a run waits for: a question, an approval or a sign-in.
func (a *App) requestOf(ctx context.Context, run string) string {
	if run == "" {
		return ""
	}
	if a.Surfaces.Asks != nil {
		for _, q := range a.Surfaces.Asks.OfRun(ctx, run) {
			if q.Status == asks.StatusPending && q.Item != "" {
				return q.Item
			}
		}
	}
	if a.Surfaces.SignIn != nil {
		for _, t := range a.Surfaces.SignIn.OfRun(ctx, run) {
			if t.Status == signin.StatusPending && t.Item() != "" {
				return t.Item()
			}
		}
	}
	return ""
}

// serviceSchedules reaches the sources, which are wired after the services.
type serviceSchedules struct{ a *App }

func (x serviceSchedules) List(ctx context.Context, slug string) ([]sources.SourceStatus, error) {
	if x.a.Agents.Sources == nil {
		return nil, nil
	}
	return x.a.Agents.Sources.List(ctx, slug)
}

// draftChat finds the chat of the built-in agent whose drafts an actor holds. An actor is written with dashes only.
func (a *App) draftChat(ctx context.Context, actor string) string {
	id, ok := strings.CutPrefix(actor, skills.ActorOf(skills.Caller{Kind: "agent", ID: agent.CallerID})+"-chat-")
	if !ok {
		return ""
	}
	c, err := a.Store.Q.GetAgentChat(ctx, "chat_"+id)
	if err != nil {
		return ""
	}
	return c.ID
}

func (a *App) keyEnds(ctx context.Context, service, program string, at time.Time) error {
	_, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{
		Kind: inbox.KindInfo, Source: "system", Sender: "Your services", SenderKey: "mcp-services", Title: "The key of " + program + " for " + service + " ends soon",
		Body: "The program has not used it for a while. Without a call before " + at.In(a.Settings.Location(ctx)).Format("2 January, 15:04") + " it stops working, and the program needs a new key.",
	})
	return err
}
