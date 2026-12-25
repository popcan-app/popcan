package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
)

func (a *App) sendLimits(ctx context.Context) sendlimits.SendLimitSet {
	return sendlimits.FromSettings(func(key string) string { return a.Settings.Get(ctx, key) })
}

// sendsAlone: a skill run that was agreed to as a whole sends, a chat of an API client or one that a message started
// always waits, everybody else follows the owner's answer and the rules of the apps the run is in. always says whether
// the owner may allow the same for good.
func (a *App) sendsAlone(ctx context.Context, run string, apps []string) (alone, always bool) {
	if asks.IsGranted(ctx) {
		return true, false
	}
	level, byApp := a.Surfaces.Asks.Decide(ctx, apps, []asks.Act{asks.Send})
	own := !a.steered(ctx, run) && !chatref.Assist(ctx)
	return own && level == agentpolicy.Go, own && !byApp
}

// alwaysSends is what the owner allows with "always": one skill, one recipient.
func alwaysSends(skill string, m sendlimits.Message) string {
	if len(m.To) != 1 {
		return ""
	}
	sum := sha256.Sum256([]byte(m.Channel + "\n" + strings.ToLower(m.To[0])))
	return sendGrants(skill) + hex.EncodeToString(sum[:])
}

func sendGrants(skill string) string { return "send:" + skill + ":" }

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

func (a *App) taskOfChat(ctx context.Context) string {
	id, _ := a.chatTask(ctx)
	return id
}

// sendGate lets SMS and mail go as the owner's answers and limits say. When they have to be asked, a skill run ends here and goes on after the answer,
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
		if c, ok := outsideCaller(ctx); ok {
			p.Task = c.List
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
	var apps []string
	if inRun {
		apps = g.a.runApps(ctx, run.Skill)
	}
	alone, always := g.a.sendsAlone(ctx, run.ID, apps)
	req := asks.Request{Kind: asks.KindConfirm, Acts: []asks.Act{asks.Send}, Apps: apps, To: strings.Join(m.To, ", "), Action: "send " + m.Channel + "\n" + m.Key, Title: m.Title, Effect: m.Effect(), Body: m.Body, Details: m.Details, Once: true, Task: task, Rechecked: !g.a.steered(ctx, run.ID) && !chatref.Assist(ctx)}
	if kept {
		if t, ok := g.a.Surfaces.Asks.Answered(ctx, caller, req); ok {
			p.Item = t.Item
			return p, sendAnswer(t)
		}
	}
	if !alone {
		if kept && always && caller.List == "" {
			p.Grant = alwaysSends(run.Skill, m)
		}
		if p.Grant == "" || !g.a.Surfaces.Inbox.Granted(ctx, p.Grant) {
			if byVisitor(ctx) {
				return p, skills.ErrCommVisitor
			}
			p.Ask = true
			if !waits {
				return p, nil
			}
			req.Grant = p.Grant
			return g.wait(ctx, caller, req, p)
		}
	}
	if p.Place, p.Stop, err = g.a.Surfaces.SendLimits.Take(ctx, m.Channel, m.Count, p.Task); err != nil || p.Stop == nil {
		return p, err
	}
	if byVisitor(ctx) {
		return sendlimits.Pass{Task: p.Task}, skills.ErrCommLimit
	}
	if !waits {
		return p, nil
	}
	req.Limit = p.Stop
	return g.wait(ctx, caller, req, p)
}

// wait puts the message to the owner and ends the run here until they answer.
func (g sendGate) wait(ctx context.Context, caller asks.Caller, req asks.Request, p sendlimits.Pass) (sendlimits.Pass, error) {
	caller.OnlyOwner = caller.OnlyOwner || req.Grant == ""
	t, err := g.a.Surfaces.Asks.Request(ctx, caller, req)
	if errors.Is(err, asks.ErrFull) && caller.List == "" {
		return p, nil
	}
	p.Ask, p.Stop = false, nil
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
	if p.Item != "" {
		res := inbox.InboxResult{State: inbox.ResultDone, Thread: m.Thread, Mail: m.Mail}
		if !left {
			res.State = inbox.ResultFailed
		}
		if m.Failure != "" {
			res.State, res.Reason = inbox.ResultFailed, m.Failure
		}
		g.a.Surfaces.Inbox.Report(ctx, p.Item, res)
	}
	if p.Place == "" {
		return
	}
	if !left {
		if err := g.a.Surfaces.SendLimits.Release(ctx, p.Place); err != nil {
			g.a.Log.Warn("a message that did not leave still counts", "place", p.Place)
		}
		return
	}
	if _, inRun := runs.From(ctx); inRun || asks.IsGranted(ctx) {
		return
	}
	who, _ := api.PrincipalFrom(ctx)
	label := m.Sender
	if n, err := g.a.Store.Q.MailTokenName(context.WithoutCancel(ctx), who.TokenID); err == nil {
		label = n
	}
	g.a.Surfaces.Asks.Passed(ctx, asks.Caller{Key: cmp.Or(who.Kind, "unknown") + ":" + who.TokenID, Label: label}, m.Title, "send-"+m.Channel)
}
