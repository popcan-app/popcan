package tasks

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/schedule"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/workspace"
)

var (
	ErrDenied  = errors.New("tasks: the token lacks a scope this task needs")
	ErrNoToken = errors.New("tasks: the token that made this task is gone")
	// ErrAgentDenied: the agent that made the task is off or lacks a scope it needs.
	ErrAgentDenied = errors.New("tasks: the agent lacks a scope this task needs")
	// ErrHookNeed: the function a hook starts does not need the right to read the events.
	ErrHookNeed = errors.New("tasks: the function lacks the need that reads what starts it")
)

const scopeAgent = "agent.chat"

type Skills interface {
	Authorize(ctx context.Context, c skills.Caller, slug, name string) (skills.Grant, error)
	// Ready refuses a run when an app it drives is not installed on the phone.
	Ready(ctx context.Context, c skills.Caller, ref string) error
	// EditedBy says who edits a skill now.
	EditedBy(slug string) (workspace.Lease, bool)
}

type Tokens interface {
	TokenPrincipal(ctx context.Context, id string) (auth.Principal, error)
}

type Access struct {
	Skills Skills
	Tokens Tokens
	// Agent answers the scopes the built-in agent holds now, nil while it is off.
	Agent func(ctx context.Context) []string
}

func tokenOf(by auth.Principal) (string, error) {
	if by.Kind == "owner" {
		return "", nil
	}
	if by.TokenID == "" {
		return "", ErrDenied
	}
	return by.TokenID, nil
}

func (s *Service) caller(ctx context.Context, t Task, starter string) (skills.Caller, error) {
	c := skills.Caller{Kind: "task", ID: cmp.Or(starter, t.TokenID, t.ID)}
	var tokens []string
	for _, id := range []string{t.TokenID, starter} {
		if id != "" {
			tokens = append(tokens, id)
		}
	}
	if len(tokens) == 0 && t.Agent == "" {
		return c, nil
	}
	if t.Agent != "" && s.agentScopes(ctx) == nil {
		return c, ErrAgentDenied
	}
	if len(tokens) > 0 && s.access.Tokens == nil || t.Kind == KindScript && s.access.Skills == nil {
		return c, ErrDenied
	}
	for _, id := range tokens {
		p, err := s.access.Tokens.TokenPrincipal(ctx, id)
		if errors.Is(err, auth.ErrUnauthorized) {
			return c, ErrNoToken
		}
		if err != nil {
			return c, err
		}
		// A lite token talks to the agent only in chats of its own, which keep its name on every message and to its rights.
		if t.Kind == KindAgent && (p.Lite() || !p.Can(scopeAgent)) {
			return c, ErrDenied
		}
		if t.Hook != nil && !skills.CallerFor(p).Allow(hooks.Need(t.Hook.On)) {
			return c, ErrDenied
		}
	}
	if t.Kind != KindScript {
		return c, nil
	}
	live := context.WithoutCancel(ctx)
	c.Allow = func(need string) bool {
		for _, id := range tokens {
			p, err := s.access.Tokens.TokenPrincipal(live, id)
			if err != nil || !skills.CallerFor(p).Allow(need) {
				return false
			}
		}
		if t.Agent == "" {
			return true
		}
		sc := skills.NeedScope(need)
		return sc == "" || slices.Contains(s.agentScopes(live), sc)
	}
	slug, fn, err := skills.ParseRef(t.Ref)
	if err != nil {
		return c, ErrInvalid
	}
	_, err = s.access.Skills.Authorize(ctx, c, slug, fn)
	if t.Agent != "" && errors.Is(err, skills.ErrDenied) {
		return c, fmt.Errorf("%w: %w", ErrAgentDenied, err)
	}
	return c, err
}

// hookAllowed holds the function a hook starts to the right its event needs: the owner approved what the function reads,
// and the text of the event is part of that.
func (s *Service) hookAllowed(ctx context.Context, t Task, c skills.Caller) error {
	if t.Hook == nil || t.Kind != KindScript {
		return nil
	}
	if s.access.Skills == nil {
		return ErrDenied
	}
	slug, fn, err := skills.ParseRef(t.Ref)
	if err != nil {
		return ErrInvalid
	}
	g, err := s.access.Skills.Authorize(ctx, c, slug, fn)
	if err != nil {
		return err
	}
	if !slices.Contains(g.Needs, hooks.Need(t.Hook.On)) {
		return ErrHookNeed
	}
	return nil
}

func (s *Service) agentScopes(ctx context.Context) []string {
	if s.access.Agent == nil {
		return nil
	}
	return s.access.Agent(ctx)
}

func (s *Service) allowed(ctx context.Context, by saver, in Input) error {
	if by.agent != "" && in.Cron != "" {
		c, err := ParseCron(in.Cron)
		if err != nil {
			return err
		}
		if c.Gap() < MinAgentGap {
			return ErrTooOften
		}
	}
	if by.agent != "" && in.Every != "" {
		e, err := schedule.ParseEvery(in.Every)
		if err != nil {
			return ErrInvalid
		}
		if e.Gap() < MinAgentGap {
			return ErrTooOften
		}
	}
	t := Task{Kind: in.Kind, Ref: in.Ref, Hook: in.Hook, TokenID: by.token, Agent: by.agent}
	c, err := s.caller(ctx, t, "")
	if err != nil {
		return err
	}
	return s.hookAllowed(ctx, t, c)
}

func refusal(err error) string {
	switch {
	case errors.Is(err, ErrAgentDenied):
		return "the agent that made it is turned off or lacks a scope it needs"
	case errors.Is(err, ErrNoToken):
		return "the API token that made it was revoked or has expired"
	case errors.Is(err, ErrDenied), errors.Is(err, skills.ErrDenied):
		return "the API token that made it lacks a scope it needs"
	case errors.Is(err, ErrHookNeed):
		return "its function does not ask for the right to read what starts it"
	case errors.Is(err, skills.ErrNotApproved):
		return "its function waits for your approval"
	case errors.Is(err, skills.ErrAppMissing):
		return "its app is not installed"
	case errors.Is(err, skills.ErrNotFound):
		return "its function no longer exists"
	}
	return "its rights could not be checked"
}
