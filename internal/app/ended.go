package app

import (
	"context"
	"errors"
	"strings"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mcpservices"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/tasks"
)

// endedError says why nobody goes on with what a caller started.
type endedError struct{ why string }

func (e endedError) Error() string { return e.why }

const (
	// draftRun and the skill is what a draft asks for in place of a run.
	draftRun    = "draft:"
	cannotGoOn  = "the owner answered, but the run could not go on: "
	stoppedChat = "The chat that asked was stopped."
	goneChat    = "The chat that asked was deleted."
	lostToken   = "the API token that started it was revoked or has expired"
	goneProgram = "The program that asked has no access any more."
)

// runAsked is why an answer cannot reach the run id, or nothing. A waiting run whose caller or skill is gone ends here.
func (a *App) runAsked(ctx context.Context, id string) string {
	r, err := a.Agents.Runs.Get(ctx, id)
	if errors.Is(err, runs.ErrNotFound) {
		return "The run that asked is gone."
	}
	if err != nil {
		return ""
	}
	if r.Status == runs.StatusWaiting {
		if why := a.runLost(ctx, r); why != "" {
			if r, err = a.Agents.Runs.Settle(ctx, id, runs.StatusCancelled, why, ""); err != nil {
				return ""
			}
		}
	}
	return runEnded(r)
}

func runEnded(r runs.SkillRun) string {
	switch r.Status {
	case runs.StatusCancelled:
		if r.Error != "" && r.Error != "cancelled" {
			return "The run that asked was stopped: " + r.Error + "."
		}
		return "The run that asked was stopped."
	case runs.StatusFailed, runs.StatusTimedOut:
		return "The run that asked failed."
	case runs.StatusDone, runs.StatusContinued:
		return "The run that asked has ended."
	}
	return ""
}

// runLost is why a waiting run can never go on: whoever started it, or its skill, is gone.
func (a *App) runLost(ctx context.Context, r runs.SkillRun) string {
	if _, err := a.Agents.Skills.Get(ctx, r.Skill); errors.Is(err, skills.ErrNotFound) {
		return "the skill was deleted"
	}
	_, err := a.runCaller(ctx, r)
	if lost, ok := errors.AsType[endedError](err); ok {
		return lost.why
	}
	switch {
	case errors.Is(err, tasks.ErrNotFound):
		return "the task was deleted"
	case errors.Is(err, tasks.ErrNoToken):
		return lostToken
	}
	return ""
}

func (a *App) chatAsked(ctx context.Context, id string) string {
	c, err := a.Agents.Agent.Get(ctx, id)
	switch {
	case errors.Is(err, agent.ErrNotFound):
		return goneChat
	case err != nil:
		return ""
	case c.Cut != "":
		return "A restart of Popcan cut off the chat that asked."
	case c.Status == agent.StatusFailed:
		return "The chat that asked failed."
	case c.Stopped():
		return stoppedChat
	}
	if c.TaskID != "" {
		if _, err := a.Agents.Tasks.Get(ctx, c.TaskID); errors.Is(err, tasks.ErrNotFound) {
			return "The task that asked was deleted."
		}
	}
	if c.Token != "" {
		return a.programAsked(ctx, "token:"+c.Token)
	}
	return ""
}

func (a *App) programAsked(ctx context.Context, key string) string {
	kind, id, _ := strings.Cut(key, ":")
	var err error
	switch kind {
	case "token":
		_, err = a.Auth.TokenPrincipal(ctx, id)
	case skills.CallerService:
		if a.Agents.Services != nil {
			_, err = a.Agents.Services.CallerOf(ctx, id)
		}
	}
	if errors.Is(err, auth.ErrUnauthorized) || errors.Is(err, mcpservices.ErrUnauthorized) {
		return goneProgram
	}
	return ""
}

// asked is why an answer cannot reach whoever asked, or nothing while it can.
func (a *App) asked(ctx context.Context, run, chat, caller string) string {
	if a.Agents.Agent == nil || a.Agents.Runs == nil {
		return ""
	}
	switch {
	case strings.HasPrefix(run, draftRun) && chat == "":
		return ""
	case strings.HasPrefix(run, draftRun):
		return a.chatAsked(ctx, chat)
	case run != "":
		return a.runAsked(ctx, run)
	case chat != "":
		return a.chatAsked(ctx, chat)
	}
	return a.programAsked(ctx, caller)
}

// askedNow is asked at the moment of an answer: a run that could not go on after it ends with the reason.
func (a *App) askedNow(ctx context.Context, run, chat, caller string) string {
	why := a.asked(ctx, run, chat, caller)
	if why != "" || run == "" || strings.HasPrefix(run, draftRun) || a.Agents.Runs == nil {
		return why
	}
	r, err := a.Agents.Runs.Get(ctx, run)
	if err != nil || r.Status != runs.StatusWaiting {
		return ""
	}
	c, err := a.runCaller(ctx, r)
	if err == nil {
		_, err = runs.Resuming(ctx, a.Agents.Skills, c, r.Caller, r, 0)
	}
	if err == nil {
		return ""
	}
	_, _ = a.Agents.Runs.Settle(ctx, run, runs.StatusFailed, cannotGoOn+errtext.Of(err), "")
	return a.couldNot(ctx, "run", err)
}

func (a *App) couldNot(ctx context.Context, what string, err error) string {
	switch {
	case !errors.Is(err, agent.ErrDisabled):
		return "The " + what + " could not go on: " + errtext.Of(err) + "."
	case !a.agentPolicy(ctx).Working:
		return "Agents may not work now, so nothing runs. Let them work in Settings and start it again."
	}
	return "The built-in agent is turned off, so nothing runs. Turn it on in Settings and start it again."
}

// takeBack closes what a run asked, for a reason the owner can read.
func (a *App) takeBack(ctx context.Context, r runs.SkillRun) {
	why := runEnded(r)
	if why == "" {
		return
	}
	a.Surfaces.Asks.EndRun(ctx, r.ID, why)
	a.Surfaces.SignIn.EndRun(ctx, r.ID, why)
}

// endAsks closes every request whose run, chat, task, program or skill is gone, and ends the runs that wait for one.
func (a *App) endAsks(ctx context.Context) {
	if a.Agents.Runs == nil || a.Agents.Agent == nil {
		return
	}
	for _, r := range a.Agents.Runs.Waiting(ctx) {
		_ = a.runAsked(ctx, r.ID)
	}
	a.Surfaces.Asks.EndGone(ctx)
	a.Surfaces.SignIn.EndGone(ctx)
}

// dropAsks closes what the drafts of a deleted skill asked.
func (a *App) dropAsks(ctx context.Context, slug string) {
	a.endAsks(ctx)
	a.Surfaces.Asks.EndRun(ctx, draftRun+slug, "The skill was deleted.")
	a.Surfaces.SignIn.EndRun(ctx, draftRun+slug, "The skill was deleted.")
}

func (a *App) stepAnswered(ag *agent.Service) inbox.CallbackFunc {
	return func(_ context.Context, r inbox.Resolution) error {
		if !ag.Resolved(r.Ref, r.Decision == inbox.AllowOnce || r.Decision == inbox.AllowAlways) && r.Decision != inbox.Expired {
			return &inbox.NothingError{Why: "The chat that asked no longer waits."}
		}
		return nil
	}
}
