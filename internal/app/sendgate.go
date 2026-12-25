package app

import (
	"cmp"
	"context"
	"database/sql"
	"errors"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
)

func (a *App) sendLimits(ctx context.Context) sendlimits.SendLimitSet {
	return sendlimits.FromSettings(func(key string) string { return a.Settings.Get(ctx, key) })
}

// sendsAlone: a skill run was agreed to as a whole before it sends, a chat of an API client or one that a message
// started always waits, everybody else follows the switch.
func (a *App) sendsAlone(ctx context.Context) bool {
	return asks.IsGranted(ctx) || chatref.Client(ctx) == "" && chatref.Event(ctx) == "" && !chatref.Assist(ctx) && a.Settings.Bool(ctx, "approvals.auto")
}

// chatTask is the task whose agent chat makes this call.
func (a *App) chatTask(ctx context.Context) (string, error) {
	id := chatref.Chat(ctx)
	if id == "" {
		return "", nil
	}
	c, err := a.Store.Q.GetAgentChat(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", sendlimits.ErrStorage
	}
	return c.TaskID, nil
}

// sendGate lets SMS and mail go within the owner's limits. Above one a skill run ends here and goes on after the answer,
// when its step can be made again; any other message is kept by its own package and waits in the Inbox.
type sendGate struct{ a *App }

func (g sendGate) Pass(ctx context.Context, m sendlimits.Message) (sendlimits.Pass, error) {
	run, inRun := runs.From(ctx)
	p := sendlimits.Pass{Task: run.Task}
	var err error
	if !inRun {
		if p.Task, err = g.a.chatTask(ctx); err != nil {
			return p, err
		}
	}
	kept := inRun && !run.Draft
	waits := kept && skills.Untouched(ctx)
	caller := asks.Caller{Key: "skill:" + run.Skill, Label: "Skill " + run.Skill, Run: run.ID, After: run.After, Chat: chatref.Chat(ctx), Unattended: true}
	task := p.Task
	if inRun && skills.Outside(run.Caller) {
		// A list counts like a task and is none the owner could open.
		who, list := g.a.forWhom(ctx, run.ID)
		task, caller.Label, caller.List = "", caller.Label+who, list
	}
	req := asks.Request{Kind: asks.KindConfirm, Action: "send " + m.Channel + "\n" + m.Key, Title: m.Title, Body: m.Body, Details: m.Details, Once: true, Task: task}
	if kept {
		if t, ok := g.a.Surfaces.Asks.Answered(ctx, caller, req); ok {
			return p, sendAnswer(t)
		}
	}
	if p.Place, p.Stop, err = g.a.Surfaces.SendLimits.Take(ctx, m.Channel, m.Count, p.Task); err != nil || p.Stop == nil {
		return p, err
	}
	if inRun && run.Caller == skills.CallerVisitor {
		return sendlimits.Pass{Task: p.Task}, asks.ErrFull
	}
	if !waits {
		return p, nil
	}
	req.Limit, req.Apps = p.Stop, g.a.runApps(ctx, run.Skill)
	t, err := g.a.Surfaces.Asks.Request(ctx, caller, req)
	if errors.Is(err, asks.ErrFull) && caller.List == "" {
		return p, nil
	}
	p.Stop = nil
	if err != nil {
		return p, err
	}
	return p, sendAnswer(t)
}

// runApps is the app a run is in, for a request that no rule of an app is about but that should show there.
func (a *App) runApps(ctx context.Context, skill string) []string {
	if held := a.heldApp(ctx); len(held) > 0 {
		return held
	}
	if sk, err := a.Agents.Skills.Get(ctx, skill); err == nil && sk.Meta.App != "" {
		return []string{sk.Meta.App}
	}
	return nil
}

func sendAnswer(t asks.Ask) error {
	switch t.Status {
	case asks.StatusAllowed:
		return nil
	case asks.StatusPending:
		return skills.ErrWaiting
	}
	return skills.ErrRefused
}

// Done gives the place of a message back that never left, and keeps a record of one nobody was asked about. What a
// skill run sends is on record with the run.
func (g sendGate) Done(ctx context.Context, m sendlimits.Message, p sendlimits.Pass, left bool) {
	if p.Place == "" {
		return
	}
	if !left {
		if err := g.a.Surfaces.SendLimits.Release(ctx, p.Place); err != nil {
			g.a.Log.Warn("a message that did not leave still counts", "place", p.Place)
		}
		return
	}
	if asks.IsGranted(ctx) {
		return
	}
	who, _ := api.PrincipalFrom(ctx)
	label := m.Sender
	if n, err := g.a.Store.Q.MailTokenName(context.WithoutCancel(ctx), who.TokenID); err == nil {
		label = n
	}
	g.a.Surfaces.Asks.Passed(ctx, asks.Caller{Key: cmp.Or(who.Kind, "unknown") + ":" + who.TokenID, Label: label}, m.Title, "send-"+m.Channel)
}
