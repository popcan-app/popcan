package app

import (
	"context"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/closedlist"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/publish"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

const (
	visitorWorkers = 4
	visitorQueue   = 20
)

// wireVisitors lets visitors call the functions of published pages. Their runs have an engine, workers and a queue apart
// from everybody else's, take no lease of the phone and are heard by nothing that repairs skills or talks to agents.
func (a *App) wireVisitors(engine scripthost.Engine, now func() time.Time) {
	ag := &a.Agents
	ag.Skills.SetVisitors(skills.Visitors{Engine: engine, Program: a.published.Program})
	lists := closedlist.New(closedlist.Deps{Functions: ag.Skills, Runs: ag.VisitorRuns, Ready: ag.Box, Days: closedlist.Counted{Q: a.Store.Q}, Now: now, Wait: publish.CallWait})
	var limits publish.SendLimits
	if a.Surfaces.SendLimits != nil {
		limits = a.Surfaces.SendLimits
	}
	a.published.Open(lists, limits)
}

func byVisitor(ctx context.Context) bool {
	if c, ok := outsideCaller(ctx); ok {
		return c.Kind == skills.CallerVisitor
	}
	run, ok := runs.From(ctx)
	return ok && run.Caller == skills.CallerVisitor
}

// sendApprovals asks the owner about a message, but never for a visitor: strangers could fill the Inbox with questions.
type sendApprovals struct{ *inbox.Service }

func (s sendApprovals) RequestApproval(ctx context.Context, r inbox.ApprovalRequest) (inbox.Ticket, error) {
	if byVisitor(ctx) {
		return inbox.Ticket{}, inbox.ErrFull
	}
	return s.Service.RequestApproval(ctx, r)
}

// pageOf names the page for visitors that a notice comes from.
func pageOf(sender string) (string, bool) { return strings.CutPrefix(sender, agentdata.KindPage+":") }
