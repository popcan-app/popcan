package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func (a *App) agentPolicy(ctx context.Context) agentpolicy.Policy {
	return agentpolicy.From(func(key string) string { return a.Settings.Get(ctx, key) })
}

// agentsNotice is a notification of the phone as anybody but the owner may see it, or false.
func (a *App) agentsNotice(ctx context.Context, n deviceapi.Notification) (deviceapi.Notification, bool) {
	if app, _, ok := deviceapi.ParseAppTarget(n.Package); !ok || slices.Contains(a.keptApps(ctx), app) {
		return n, false
	}
	text := []string{n.Title, n.Text, n.BigText, n.SubText, n.ConversationTitle}
	for _, m := range n.Messages {
		text = append(text, m.Text)
	}
	listed, words := a.agentPolicy(ctx).Notice(msgscan.Secretive(strings.Join(text, "\n")))
	if listed && !words {
		n = deviceapi.Notification{Key: n.Key, Package: n.Package, User: n.User, AppLabel: n.AppLabel, ID: n.ID, PostTime: n.PostTime, Clearable: n.Clearable}
	}
	return n, listed
}

// agentRules is where every path of an agent meets the owner's answers: the tools, the calls of skills and the API of tokens.
type agentRules struct{ a *App }

func (r agentRules) May(ctx context.Context, scope string) error {
	return r.a.agentPolicy(ctx).MayScope(scope)
}

// Need holds a run of a skill to the answers. One the owner started themselves reads what they can read.
func (r agentRules) Need(ctx context.Context, own bool, need string) error {
	p := r.a.agentPolicy(ctx)
	if own {
		p.Read = agentpolicy.ReadAll
	}
	switch {
	case need == "" || strings.HasPrefix(need, skills.MCPNeed):
		return p.May(agentpolicy.Work)
	case need == "notifications":
		return p.May(agentpolicy.ReadSome)
	case need == "mail.send" || need == "sms.send":
		return p.May(agentpolicy.Send)
	}
	return p.MayScope(skills.NeedScope(need))
}

func (r agentRules) Step(ctx context.Context, c toolbox.Caller, tool string, args json.RawMessage) error {
	if r.a.planAsks(ctx, c, tool, args) {
		return r.a.agentPolicy(ctx).May(agentpolicy.Step)
	}
	return r.step(ctx, asker(ctx, c), tool, stepCall{kind: c.Kind, owner: askerKey(c), args: args}, string(args))
}

// stepActs are the acts a step asks about. One without an act of asks is a step no question names.
var stepActs = map[agentpolicy.Act][]asks.Act{agentpolicy.Delete: {asks.Delete}, agentpolicy.SignIn: {asks.SignIn}, agentpolicy.Step: nil}

func (r agentRules) step(ctx context.Context, c asks.Caller, name string, call stepCall, details string) error {
	act, listed := agentpolicy.OfStep(name)
	if !listed || act == agentpolicy.Work {
		return nil
	}
	if err := r.a.agentPolicy(ctx).May(act); err != nil {
		return err
	}
	if r.a.Surfaces.Asks == nil {
		return agentpolicy.ErrRefused
	}
	if len(details) > asks.MaxDetails {
		return agentpolicy.ErrRefused
	}
	text, err := r.a.stepText(ctx, name, call)
	if err != nil {
		if r.a.agentPolicy(ctx).Decide(act) != agentpolicy.Go {
			return err
		}
		text = stepText{does: "use " + name}
	}
	t, err := r.a.Surfaces.Asks.Request(ctx, c, asks.Request{
		Kind: asks.KindConfirm, Action: name + "\n" + details, Title: textcap.Line(c.Label, maxNamed) + " wants to " + text.does, Body: text.body, Details: details, Acts: stepActs[act], Once: true,
	})
	switch {
	case errors.Is(err, asks.ErrFull):
		return asks.ErrFull
	case err != nil:
		return agentpolicy.ErrRefused
	case t.Status == asks.StatusAllowed:
		return nil
	case t.Status == asks.StatusPending:
		return agentpolicy.ErrAsked
	}
	return agentpolicy.ErrDenied
}

// token holds a program with a token to the same answers as an agent.
func (r agentRules) token(ctx context.Context, p auth.Principal, operation, scope string, what func() (string, bool)) (int, string) {
	err := r.May(ctx, scope)
	if act, listed := agentpolicy.OfStep(operation); err == nil && listed && act != agentpolicy.Work {
		details, whole := what()
		if !whole {
			return http.StatusForbidden, agentpolicy.ErrRefused.Error()
		}
		label := p.Name
		if label == "" {
			label = "An API token"
		}
		by := asks.Caller{Key: p.Kind + ":" + p.TokenID, Label: label}
		var call stepCall
		if call, err = requestCall(p.Kind, by.Key, details); err == nil {
			err = r.step(ctx, by, operation, call, details)
		}
	}
	switch {
	case err == nil:
		return 0, ""
	case errors.Is(err, asks.ErrFull):
		return http.StatusTooManyRequests, errtext.Of(err)
	}
	return http.StatusForbidden, err.Error()
}

// pauseAgents ends what agents do now once the owner turns their work off. What they start later is refused.
// Any changed answer also closes the open streams of tokens it no longer allows.
func (a *App) pauseAgents(ctx context.Context) {
	a.Settings.Subscribe(func(key, _ string) {
		if strings.HasPrefix(key, "agents.") {
			a.API.Recheck(ctx)
			a.followAnswers(ctx)
		}
		if key != agentpolicy.KeyWork || a.agentPolicy(ctx).Working {
			return
		}
		if ag := a.Agents.Agent; ag != nil {
			for _, c := range ag.Live() {
				ag.Cancel(c.Chat.ID)
			}
		}
		a.Agents.Runs.CancelAll(ctx)
		a.Agents.VisitorRuns.CancelAll(ctx)
	})
}

// followAnswers settles the open questions that a changed answer decides.
func (a *App) followAnswers(ctx context.Context) {
	p := a.agentPolicy(ctx)
	if !p.Working || a.Surfaces.Asks == nil {
		return
	}
	a.Surfaces.Asks.Follow(ctx)
	if p.Decide(agentpolicy.Step) == agentpolicy.Go {
		a.Surfaces.Inbox.Follow(ctx, agent.ApprovalAsker, func(it inbox.InboxItem) inbox.Decision {
			if it.CanAlways {
				return inbox.AllowOnce
			}
			return ""
		})
	}
	if p.Decide(agentpolicy.Send) == agentpolicy.Refuse {
		for _, asker := range []string{mail.ApprovalAsker, numbers.Asker} {
			a.Surfaces.Inbox.Follow(ctx, asker, func(inbox.InboxItem) inbox.Decision { return inbox.Deny })
		}
	}
}

func (a *App) agentsHeld(ctx context.Context) func() bool {
	return func() bool { return a.Upkeep.Holding() || !a.agentPolicy(ctx).Working }
}
