package tasks

import (
	"cmp"
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/skills"
)

var (
	ErrDenied  = errors.New("tasks: the token lacks a scope this task needs")
	ErrNoToken = errors.New("tasks: the token that made this task is gone")
)

const scopeAgent = "agent.chat"

type Skills interface {
	Authorize(ctx context.Context, c skills.Caller, slug, name string) (skills.Grant, error)
}

type Tokens interface {
	TokenPrincipal(ctx context.Context, id string) (auth.Principal, error)
}

type Access struct {
	Skills Skills
	Tokens Tokens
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
	if len(tokens) == 0 {
		return c, nil
	}
	if s.access.Skills == nil || s.access.Tokens == nil {
		return c, ErrDenied
	}
	for _, id := range tokens {
		p, err := s.access.Tokens.TokenPrincipal(ctx, id)
		if err != nil {
			return c, ErrNoToken
		}
		if t.Kind == KindAgent && !p.Can(scopeAgent) {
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
		return true
	}
	slug, fn, err := skills.ParseRef(t.Ref)
	if err != nil {
		return c, ErrInvalid
	}
	_, err = s.access.Skills.Authorize(ctx, c, slug, fn)
	return c, err
}

func (s *Service) allowed(ctx context.Context, by auth.Principal, in Input) (string, error) {
	token, err := tokenOf(by)
	if err != nil {
		return "", err
	}
	_, err = s.caller(ctx, Task{Kind: in.Kind, Ref: in.Ref, TokenID: token}, "")
	return token, err
}

func refusal(err error) string {
	switch {
	case errors.Is(err, ErrNoToken):
		return "the API token that made it was revoked or has expired"
	case errors.Is(err, ErrDenied), errors.Is(err, skills.ErrDenied):
		return "the API token that made it lacks a scope it needs"
	case errors.Is(err, skills.ErrNotApproved):
		return "its function waits for your approval"
	case errors.Is(err, skills.ErrNotFound):
		return "its function no longer exists"
	}
	return "its rights could not be checked"
}
