package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func (a *App) agentPolicy(ctx context.Context) agentpolicy.Policy {
	return agentpolicy.From(func(key string) string { return a.Settings.Get(ctx, key) })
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
	case need == "mail.send" || need == "sms.send":
		return p.May(agentpolicy.Send)
	}
	return p.MayScope(skills.NeedScope(need))
}

func (r agentRules) Step(ctx context.Context, c toolbox.Caller, tool string, args json.RawMessage) error {
	return r.step(ctx, asker(ctx, c), tool, "use "+tool, string(args))
}

var stepActs = map[agentpolicy.Act]asks.Act{agentpolicy.Delete: asks.Delete, agentpolicy.SignIn: asks.SignIn}

func (r agentRules) step(ctx context.Context, c asks.Caller, name, does, details string) error {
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
	t, err := r.a.Surfaces.Asks.Request(ctx, c, asks.Request{
		Kind: asks.KindConfirm, Action: name + "\n" + details, Title: c.Label + " wants to " + does, Details: details, Acts: []asks.Act{stepActs[act]}, Once: true,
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
		err = r.step(ctx, asks.Caller{Key: p.Kind + ":" + p.TokenID, Label: label}, operation, "use "+operation, details)
	}
	switch {
	case err == nil:
		return 0, ""
	case errors.Is(err, asks.ErrFull):
		return http.StatusTooManyRequests, err.Error()
	}
	return http.StatusForbidden, err.Error()
}

// pauseAgents ends what agents do now once the owner turns their work off. What they start later is refused.
// Any changed answer also closes the open streams of tokens it no longer allows.
func (a *App) pauseAgents(ctx context.Context) {
	a.Settings.Subscribe(func(key, _ string) {
		if strings.HasPrefix(key, "agents.") {
			a.API.Recheck(ctx)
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

func (a *App) agentsHeld(ctx context.Context) func() bool {
	return func() bool { return a.Upkeep.Holding() || !a.agentPolicy(ctx).Working }
}
