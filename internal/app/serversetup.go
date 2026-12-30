package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/toolbox"
)

// setupChats are the chats of the built-in agent that set apps up. The owner began each of them, so what Popcan writes there
// counts as sent by them.
type setupChats struct{ a *App }

func (a *App) setupChats() serverapps.SetupChats {
	if a.Agents.Agent == nil {
		return nil
	}
	return setupChats{a}
}

func forSetup(ctx context.Context) context.Context { return agent.AsPopcan(agent.AsOwner(ctx)) }

func (s setupChats) Can(ctx context.Context) serverapps.SetupWhy {
	p := s.a.agentPolicy(ctx)
	if !p.Working {
		return serverapps.WhyAgent
	}
	if err := s.a.Agents.Agent.Check(forSetup(ctx), ""); errors.Is(err, agent.ErrBudget) {
		return serverapps.WhyBudget
	} else if err != nil {
		return serverapps.WhyAgent
	}
	has := s.a.agentScopes(ctx)
	if p.May(agentpolicy.Step) != nil || slices.ContainsFunc(toolbox.AppScopes, func(x string) bool { return !slices.Contains(has, x) }) {
		return serverapps.WhyRights
	}
	return ""
}

func (s setupChats) Begin(ctx context.Context, app, title string, kind serverapps.SetupKind, wish string, keep func(chat string) error) error {
	svc := s.a.Agents.Agent
	c, err := svc.CreateForApp(ctx, app, title)
	if err != nil {
		return err
	}
	if err = keep(c.ID); err == nil {
		_, err = svc.Send(forSetup(ctx), c.ID, agent.SetupFirst(title, kind == serverapps.SetupFurther, wish))
	}
	if err != nil {
		return errors.Join(setupErr(err), svc.Delete(context.WithoutCancel(ctx), c.ID))
	}
	return nil
}

func (s setupChats) Open(ctx context.Context, app, title string, kind serverapps.SetupKind, keep func(chat string) error) error {
	svc := s.a.Agents.Agent
	c, err := svc.OpenForApp(ctx, app, title, kind == serverapps.SetupFurther)
	if err != nil {
		return err
	}
	if err := keep(c.ID); err != nil {
		return errors.Join(err, svc.Delete(context.WithoutCancel(ctx), c.ID))
	}
	return nil
}

func (s setupChats) Note(ctx context.Context, chat string, said serverapps.SetupWord, code string, owner bool) error {
	return setupErr(s.a.Agents.Agent.NoteSetup(ctx, chat, said, code, owner))
}

// aboutApp is what goes with each message to the agent of a setup.
func (a *App) aboutApp(ctx context.Context, c agent.Chat, said, code string) string {
	if a.setupsOf() == nil || c.App == "" {
		return ""
	}
	ctx = chatref.With(ctx, chatref.Ref{Chat: c.ID, Agent: agent.CallerLabel, Source: c.Source})
	return a.Agents.Box.AboutApp(ctx, toolbox.Caller{Kind: "agent", ID: agent.CallerID, Label: agent.CallerLabel, App: c.App, Draft: c.ID, Can: func(scope string) bool { return slices.Contains(toolbox.AppScopes, scope) }}, said, code)
}

func (s setupChats) GoOn(ctx context.Context, chat string, said serverapps.SetupWord, code string, owner bool) error {
	_, err := s.a.Agents.Agent.SaySetup(forSetup(ctx), chat, said, code, owner)
	return setupErr(err)
}

func (s setupChats) Wish(ctx context.Context, chat, wish string) error {
	_, err := s.a.Agents.Agent.Send(agent.OwnerWrote(ctx), chat, wish)
	return setupErr(err)
}

func setupErr(err error) error {
	for _, x := range []struct{ is, as error }{
		{agent.ErrNotFound, serverapps.ErrNotFound},
		{agent.ErrChatFull, serverapps.ErrNotFound},
		{agent.ErrRunning, serverapps.ErrBusy},
		{agent.ErrStopped, serverapps.ErrBusy},
		{agent.ErrBusy, &serverapps.SetupError{Why: serverapps.WhyFull}},
		{agent.ErrBudget, &serverapps.SetupError{Why: serverapps.WhyBudget}},
		{agent.ErrDisabled, &serverapps.SetupError{Why: serverapps.WhyAgent}},
		{agent.ErrNoConsent, &serverapps.SetupError{Why: serverapps.WhyAgent}},
		{agent.ErrNoProvider, &serverapps.SetupError{Why: serverapps.WhyAgent}},
		{agent.ErrNoKey, &serverapps.SetupError{Why: serverapps.WhyAgent}},
		{agent.ErrConnNotFound, &serverapps.SetupError{Why: serverapps.WhyAgent}},
	} {
		if errors.Is(err, x.is) {
			return x.as
		}
	}
	return err
}

func (s setupChats) State(ctx context.Context, chat string) (serverapps.ChatState, error) {
	c, err := s.a.Agents.Agent.Get(ctx, chat)
	if errors.Is(err, agent.ErrNotFound) {
		return serverapps.ChatState{}, serverapps.ErrNotFound
	}
	if err != nil {
		return serverapps.ChatState{}, err
	}
	x := s.a.Surfaces
	waits := x.Asks != nil && x.Asks.Waiting(ctx, chat) || x.SignIn != nil && x.SignIn.Waiting(ctx, chat)
	if !waits && x.Inbox != nil {
		p, err := x.Inbox.PendingForChat(ctx, chat)
		if err != nil {
			return serverapps.ChatState{}, err
		}
		waits = len(p) > 0
	}
	switch {
	case waits && !c.Stopped():
		// An answer lets a chat go on that a restart or an error cut.
		return serverapps.ChatState{State: serverapps.SetupWaits}, nil
	case c.Status == agent.StatusFailed:
		why := serverapps.WhyError
		switch c.Error {
		case errtext.Of(agent.ErrBudget):
			why = serverapps.WhyBudget
		case errtext.Of(agent.ErrSteps):
			why = serverapps.WhySteps
		}
		return serverapps.ChatState{State: serverapps.SetupStopped, Why: why}, nil
	case c.Stopped():
		return serverapps.ChatState{State: serverapps.SetupStopped, Why: serverapps.WhyOwner}, nil
	case c.Status == agent.StatusRunning, x.Asks != nil && x.Asks.Unread(ctx, chat):
		return serverapps.ChatState{State: serverapps.SetupWorking}, nil
	}
	return serverapps.ChatState{State: serverapps.SetupNone}, nil
}

// setupsOf is nil until the apps are there, which is after the first chats may go on.
func (a *App) setupsOf() *serverapps.Manager {
	if a.serverSide.ready.Load() == nil {
		return nil
	}
	return a.serverSide.manager
}

// setupRests lets a setup go on once its chat rests.
func (a *App) setupRests(c agent.Chat) {
	if m := a.setupsOf(); m != nil && c.Source == agent.SourceApp {
		m.SetupRests()
	}
}

// setupHeard counts a word of the owner in the chat of a setup.
func (a *App) setupHeard(ctx context.Context, c agent.Chat) {
	m := a.setupsOf()
	if m == nil || c.Source != agent.SourceApp || c.App == "" {
		return
	}
	if err := m.SetupWrote(ctx, c.App, c.ID); err != nil {
		a.Log.Warn("a word of the owner was not counted for a setup", "app", c.App, "err", err)
	}
	m.SetupRests()
}

// planAsks says whether this step puts a plan to the owner by itself, who then agrees to the plan and not to the step too.
func (a *App) planAsks(ctx context.Context, c toolbox.Caller, tool string, args json.RawMessage) bool {
	m := a.setupsOf()
	if m == nil || c.App == "" || tool != "server_app_apply" {
		return false
	}
	var in struct{ App, Plan string }
	if json.Unmarshal(args, &in) != nil || in.App != c.App {
		return false
	}
	is, err := m.Get(ctx, c.App)
	return err == nil && is.Draft != nil && is.Draft.Hash == in.Plan && (is.Draft.NeedsMe || is.Plan == "")
}
