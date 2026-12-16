package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/notify"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	signInSweep   = 30 * time.Second
	chatPatience  = 15 * time.Minute
	chatRetry     = 5 * time.Second
	noSignIn      = "the owner did not sign in in time"
	refusedSignIn = "the owner refused to sign in"
)

// hide takes the secrets the server typed out of whatever is kept or leaves for an agent.
func (a *App) hide(b []byte) []byte { return a.Surfaces.Secrets.Bytes(b) }

func (a *App) wireSignIn(ctx context.Context, now func() time.Time) {
	a.Surfaces.Secrets = signin.NewMask(now)
	a.API.Hide(a.hide)
	if a.Network != nil {
		a.Network.Ring.Hide(a.Surfaces.Secrets.Flow)
	}
	svc := signin.New(signin.Deps{
		Q: a.Store.Q, Stash: a.Surfaces.Stash, Inbox: a.Surfaces.Inbox, Mask: a.Surfaces.Secrets, Now: now, Log: a.Log,
		Audit: func(ctx context.Context, actor, action, target string) {
			if a.Audit != nil {
				_ = a.Audit.Record(ctx, actor, action, target, http.StatusOK)
			}
		},
	})
	a.Surfaces.SignIn = svc
	a.Surfaces.Inbox.OnResolved(signin.Asker, inbox.CallbackFunc(svc.Resolved))
	signin.Register(a.API, svc)
	svc.Start(ctx)
	a.background(ctx, func(ctx context.Context) {
		t := time.NewTicker(signInSweep)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				svc.Sweep(ctx)
			}
		}
	})
}

type skillSignIns struct{ a *App }

func (s skillSignIns) caller(c skills.SignInCaller) signin.Caller {
	out := signin.Caller{Key: "skill:" + c.Skill, Label: "Skill " + c.Skill, Reader: "skills", Run: c.Run, After: c.After, Adopt: c.Run, Unattended: true}
	if c.Draft {
		out.Run, out.After, out.Unattended = "draft:"+c.Skill, "draft:"+c.Skill, false
	}
	if c.Codes && s.a.Signals != nil {
		out.Code = func(ctx context.Context, app, _ string) string {
			w, ok := work.From(ctx)
			if !ok {
				return ""
			}
			g, err := s.a.Signals.Wait(ctx, w.ID, s.a.codeAccess(ctx, false, nil), signals.Query{Kind: signals.KindOTP, App: app}, 200*time.Millisecond)
			if err != nil || g.Lure {
				return ""
			}
			return g.Code
		}
	}
	return out
}

func scriptErr(text string) error { return fmt.Errorf("%w: %s", scripthost.ErrScript, text) }

func (s skillSignIns) Request(ctx context.Context, c skills.SignInCaller, r skills.SignInAsk) (skills.SignInGiven, error) {
	t, err := s.a.Surfaces.SignIn.Request(ctx, s.caller(c), signin.Request{App: r.App, Site: r.Site, Fields: r.Fields, Reason: r.Reason, Again: r.Again})
	switch {
	case err != nil:
		return skills.SignInGiven{}, scriptErr(toolbox.Message(err))
	case t.Status == signin.StatusAnswered:
		return skills.SignInGiven{Reference: t.Reference, Fields: t.Fields}, nil
	case t.Status == signin.StatusPending && c.Draft:
		return skills.SignInGiven{}, scriptErr("the owner is asked to sign in; run the draft again after they answer")
	case t.Status == signin.StatusPending:
		return skills.SignInGiven{}, skills.ErrWaiting
	}
	return skills.SignInGiven{}, scriptErr(refusedSignIn)
}

func (s skillSignIns) Fill(ctx context.Context, c skills.SignInCaller, f skills.SignInFill) (bool, error) {
	var el *signin.Element
	if e := f.Element; e != nil {
		el = &signin.Element{Text: e.Text, Resource: e.Resource, Desc: e.Desc, Class: e.Class, Index: e.Index}
	}
	moved, err := s.a.Surfaces.SignIn.Fill(ctx, s.caller(c), f.Reference, f.Field, el, &f.Display)
	if err != nil {
		return false, scriptErr(toolbox.Message(err))
	}
	return moved, nil
}

type followAgent interface {
	Get(ctx context.Context, id string) (agent.Chat, error)
	Wait(ctx context.Context, id string, max time.Duration) (agent.Chat, error)
	Send(ctx context.Context, id, text string) (agent.Chat, error)
}

// signInFollow goes on with what waited for the owner: a skill run as a new run from its first unfinished step, a
// scheduled chat with one message. The request is told once, so neither goes on twice.
type signInFollow struct {
	ctx    context.Context
	wg     sync.WaitGroup
	signIn *signin.Service
	runs   *runs.Service
	skills runs.Recorder
	works  *work.Service
	agent  followAgent
	caller func(ctx context.Context, r runs.SkillRun) (skills.Caller, error)
	moved  func(ctx context.Context, taskID, runID, next string)
	failed func(ctx context.Context, chat agent.Chat)
	retry  time.Duration
}

func (f *signInFollow) closed(_ context.Context, t signin.Ticket) {
	switch {
	case t.Run != "":
		f.wg.Go(func() { f.run(f.ctx, t.Run, false) })
	case t.Chat != "" && t.Unattended:
		f.wg.Go(func() { f.chat(f.ctx, t) })
	}
}

func (f *signInFollow) run(ctx context.Context, id string, restarted bool) {
	r, err := f.runs.Get(ctx, id)
	if err != nil || r.Status != runs.StatusWaiting {
		return
	}
	asked := f.signIn.OfRun(ctx, id)
	if slices.ContainsFunc(asked, func(t signin.Ticket) bool { return t.Status == signin.StatusPending }) {
		return
	}
	i := slices.IndexFunc(asked, func(t signin.Ticket) bool { return !t.Told() })
	if i < 0 {
		if restarted {
			_, _ = f.runs.Settle(ctx, id, runs.StatusFailed, "interrupted by a restart", "")
		}
		return
	}
	if !f.signIn.Tell(ctx, asked[i].ID) {
		return
	}
	switch asked[i].Status {
	case signin.StatusDenied:
		_, _ = f.runs.Settle(ctx, id, runs.StatusFailed, refusedSignIn, "")
		return
	case signin.StatusExpired:
		_, _ = f.runs.Settle(ctx, id, runs.StatusFailed, noSignIn, "")
		return
	}
	next, err := f.goOn(ctx, r)
	if err != nil {
		_, _ = f.runs.Settle(ctx, id, runs.StatusFailed, "the owner signed in, but the run could not go on: "+err.Error(), "")
		return
	}
	_, _ = f.runs.Settle(ctx, id, runs.StatusContinued, "", next.ID)
	if r.TaskID != "" {
		f.moved(ctx, r.TaskID, id, next.ID)
	}
}

func (f *signInFollow) goOn(ctx context.Context, r runs.SkillRun) (runs.SkillRun, error) {
	c, err := f.caller(ctx, r)
	if err != nil {
		return runs.SkillRun{}, err
	}
	req, err := runs.Resuming(ctx, f.skills, c, r.Caller, r, 0)
	if err != nil {
		return runs.SkillRun{}, err
	}
	if f.works != nil && r.Work != "" {
		owner := r.CallerID
		if r.CallerKind == "owner" {
			owner = "owner"
		}
		if w, err := f.works.Get(r.Work, callerKey(r.CallerKind, owner)); err == nil {
			if _, held := f.works.DisplayOf(w); held {
				req.Work = w
			}
		}
	}
	return f.runs.Submit(ctx, req)
}

func (f *signInFollow) chat(ctx context.Context, t signin.Ticket) {
	text := "The owner signed in: request " + t.ID + " is answered, reference " + t.Reference + ". Go on from where you stopped. Look at the phone first, and do not repeat a step that already paid, sent or deleted something."
	switch t.Status {
	case signin.StatusDenied:
		text = "The owner refused the sign-in request " + t.ID + ". Finish without it and say what is left to do; do not ask for it again."
	case signin.StatusExpired:
		if c, err := f.agent.Get(ctx, t.Chat); err == nil && c.Status != agent.StatusRunning && f.signIn.Tell(ctx, t.ID) {
			f.failed(ctx, c)
		}
		return
	}
	end := time.Now().Add(chatPatience)
	told := false
	for time.Now().Before(end) && ctx.Err() == nil {
		c, err := f.agent.Wait(ctx, t.Chat, time.Minute)
		if err != nil {
			return
		}
		if c.Status == agent.StatusRunning {
			continue
		}
		if !told && !f.signIn.Tell(ctx, t.ID) {
			return
		}
		told = true
		sctx := ctx
		if c.Connection != "" {
			sctx = agent.AsOwner(ctx)
		}
		if _, err = f.agent.Send(sctx, c.ID, text); err == nil {
			return
		}
		if !errors.Is(err, agent.ErrRunning) && !errors.Is(err, agent.ErrBusy) {
			f.failed(ctx, c)
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(f.retry):
		}
	}
	if c, err := f.agent.Get(ctx, t.Chat); told && err == nil {
		f.failed(ctx, c)
	}
}

// runCaller is who a kept run belongs to, with the rights that are left now.
func (a *App) runCaller(ctx context.Context, r runs.SkillRun) (skills.Caller, error) {
	if r.TaskID != "" {
		return a.Agents.Tasks.CallerOf(ctx, r.TaskID, r.CallerID)
	}
	switch r.CallerKind {
	case "owner":
		return skills.Caller{Kind: "owner"}, nil
	case "token":
		p, err := a.Auth.TokenPrincipal(ctx, r.CallerID)
		if err != nil {
			return skills.Caller{}, errors.New("the API token that started it was revoked or has expired")
		}
		return skills.CallerFor(p), nil
	case "agent":
		scopes := a.agentScopes(ctx)
		if scopes == nil {
			return skills.Caller{}, errors.New("the agent is turned off")
		}
		return skills.Caller{Kind: r.CallerKind, ID: r.CallerID, Allow: func(need string) bool {
			sc := skills.NeedScope(need)
			return sc == "" || slices.Contains(scopes, sc)
		}}, nil
	}
	return skills.Caller{Kind: r.CallerKind, ID: r.CallerID}, nil
}

func (a *App) followSignIns(ctx context.Context) *signInFollow {
	base, stop := context.WithCancel(context.WithoutCancel(ctx))
	f := &signInFollow{
		ctx: base, signIn: a.Surfaces.SignIn, runs: a.Agents.Runs, skills: a.Agents.Skills, works: a.Works, agent: a.Agents.Agent,
		caller: a.runCaller, moved: a.Agents.Tasks.Continued, retry: chatRetry,
		failed: func(ctx context.Context, c agent.Chat) {
			a.Agents.Tasks.Report(ctx, c.TaskID, c.ID, runs.StatusFailed)
			_ = a.Notify.Failed(ctx, notify.Failure{Sender: "Tasks", Title: "A task failed: " + c.Title, Body: "It needed you to sign in and could not go on."})
		},
	}
	a.Surfaces.SignIn.OnClosed(f.closed)
	a.closers = append(a.closers, func() error {
		stop()
		f.wg.Wait()
		return nil
	})
	for _, r := range a.Agents.Runs.Waiting(ctx) {
		f.wg.Go(func() { f.run(base, r.ID, true) })
	}
	return f
}
