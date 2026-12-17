package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/work"
)

// enterApp lets an agent into an app whose rule says to ask first. A skill run asked before it started, so its yes is
// already there; a chat or a client is told to try again after the owner's answer.
func (a *App) enterApp(ctx context.Context, target string, act asks.Act) error {
	if a.Surfaces.Asks == nil {
		return nil
	}
	if l, err := a.appRule(ctx, target, act); err == nil && (l == asks.Default || l == asks.Allow) {
		return nil
	}
	c, err := a.appCaller(ctx)
	if err != nil {
		return err
	}
	t, err := a.Surfaces.Asks.Enter(ctx, c, target, a.appName(ctx, target), act)
	if err != nil {
		return fmt.Errorf("%w: the owner has to allow this app first and could not be asked", agenttools.ErrDenied)
	}
	switch t.Status {
	case asks.StatusAllowed:
		return nil
	case asks.StatusPending:
		return fmt.Errorf("%w: the owner is asked in the Inbox to let you use this app; try again after they answer", agenttools.ErrDenied)
	}
	return fmt.Errorf("%w: the owner did not allow this in the app", agenttools.ErrDenied)
}

func (a *App) appCaller(ctx context.Context) (asks.Caller, error) {
	if r, ok := runs.From(ctx); ok {
		return skillAsks{a}.caller(ctx, skills.AskCaller{Skill: r.Skill, Run: r.ID, After: r.After, Draft: r.Draft}), nil
	}
	w, ok := work.From(ctx)
	if !ok {
		return asks.Caller{}, agenttools.ErrDenied
	}
	ref, _ := chatref.From(ctx)
	c := asks.Caller{Key: w.Owner, Label: cmp.Or(ref.Agent, w.Label), Chat: ref.Chat}
	task, err := a.chatTask(ctx)
	if err != nil {
		return asks.Caller{}, errors.Join(agenttools.ErrUnavailable, err)
	}
	c.Unattended = task != ""
	return c, nil
}

func (a *App) appName(ctx context.Context, target string) string {
	if a.Workspaces == nil {
		return target
	}
	return a.Workspaces.Label(ctx, target)
}
