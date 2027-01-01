package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mcpservices"
	"github.com/popcan-app/popcan/internal/notify"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/vault"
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
		Q: a.Store.Q, Stash: a.Surfaces.Stash, Inbox: a.Surfaces.Inbox, Mask: a.Surfaces.Secrets, Now: now, Log: a.Log, Policy: a.agentPolicy, Ended: a.asked, EndedNow: a.askedNow,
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
		out.Run, out.After, out.Unattended = draftRun+c.Skill, draftRun+c.Skill, false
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
	req := signin.Request{App: r.App, Site: r.Site, Fields: r.Fields, Reason: r.Reason, Again: r.Again}
	if r.Slot != nil {
		sl, err := s.a.Surfaces.Stash.EnsureSlot(ctx, *r.Slot, r.Profile, c.Skill)
		if errors.Is(err, vault.ErrInvalid) {
			return skills.SignInGiven{}, scriptErr("another skill uses the slot " + r.Slot.Key + " for something else; give yours another key")
		}
		if err != nil {
			return skills.SignInGiven{}, scriptErr("Stash did not answer")
		}
		req.Slot = &signin.Slot{Key: sl.Key, Profile: sl.Profile, Title: sl.Title, Card: sl.Kind == declare.KindCard}
	}
	t, err := s.a.Surfaces.SignIn.Request(ctx, s.caller(c), req)
	switch {
	case err != nil:
		return skills.SignInGiven{}, scriptErr(toolbox.Message(err))
	case t.Status == signin.StatusAnswered:
		return skills.SignInGiven{Reference: t.Reference, Fields: t.Fields, ByOwner: t.ByOwner}, nil
	case t.Status == signin.StatusPending && c.Draft:
		return skills.SignInGiven{}, scriptErr("the owner is asked to sign in; run the draft again after they answer")
	case t.Status == signin.StatusPending:
		return skills.SignInGiven{}, skills.ErrWaiting
	}
	return skills.SignInGiven{}, scriptErr(refusedSignIn)
}

func (s skillSignIns) Fill(ctx context.Context, c skills.SignInCaller, f skills.SignInFill) (skills.SignInFilled, error) {
	var el *signin.Element
	if e := f.Element; e != nil {
		el = &signin.Element{Text: e.Text, Resource: e.Resource, Desc: e.Desc, Class: e.Class, Index: e.Index}
	}
	moved, err := s.a.Surfaces.SignIn.Fill(ctx, s.caller(c), f.Reference, f.Field, el, &f.Display)
	if errors.Is(err, signin.ErrByOwner) {
		return skills.SignInFilled{ByOwner: true}, nil
	}
	if err != nil {
		return skills.SignInFilled{}, scriptErr(toolbox.Message(err))
	}
	return skills.SignInFilled{Moved: moved}, nil
}

type followAgent interface {
	Get(ctx context.Context, id string) (agent.Chat, error)
	Wait(ctx context.Context, id string, max time.Duration) (agent.Chat, error)
	GoOn(ctx context.Context, id, text string) (agent.Chat, error)
	GoOnAnswer(ctx context.Context, id, text, question, answer string) (agent.Chat, error)
}

// waited is a sign-in or another request somebody waited for.
type waited struct {
	id, run, chat string
	pending, told bool
	// follows says that the chat goes on after the answer.
	follows bool
	// question and answer are what the owner sees of an answered question; one they declined has no answer.
	question, answer string
	// refused is why nothing goes on, empty after a yes or an answer.
	refused string
	// text is what a chat is told, empty when nobody answered.
	text string
	tell func(ctx context.Context) bool
	// nothing says on the request that its answer changed nothing.
	nothing func(ctx context.Context, why string)
}

func (w waited) changed(ctx context.Context, why string) {
	if w.nothing != nil {
		w.nothing(ctx, why)
	}
}

func (f *ownerFollow) signedIn(t signin.Ticket) waited {
	w := waited{
		id: t.ID, run: t.Run, chat: t.Chat, pending: t.Status == signin.StatusPending, told: t.Told(), follows: t.Unattended,
		text: "The owner signed in: request " + t.ID + " is answered, reference " + t.Reference + ". " + goOnText,
		tell: func(ctx context.Context) bool { return f.signIn.Tell(ctx, t.ID) },
	}
	if t.ByOwner {
		w.text = "The owner signed in on the phone themselves: request " + t.ID + " is answered and there is nothing to type. " + goOnText
	}
	switch t.Status {
	case signin.StatusDenied:
		w.refused, w.text = refusedSignIn, "The owner refused the sign-in request "+t.ID+". "+giveUpText
	case signin.StatusExpired:
		w.refused, w.text = noSignIn, ""
	}
	return w
}

func (f *ownerFollow) asked(t asks.Ask) waited {
	w := waited{
		id: t.ID, run: t.Run, chat: t.Chat, pending: t.Status == asks.StatusPending, told: t.Told() || t.Auto, follows: t.Unattended || t.Kind == asks.KindQuestion,
		tell:    func(ctx context.Context) bool { return f.asks.Tell(ctx, t.ID) },
		nothing: func(ctx context.Context, why string) { f.asks.Nothing(ctx, t.ID, why) },
	}
	switch t.Status {
	case asks.StatusAnswered:
		w.question, w.answer = t.Title, t.Answer
		if len(t.Fields) > 0 {
			w.answer = askform.Words(t.Fields, t.Answer)
		}
		w.text = answered(t) + " " + goOnText
	case asks.StatusAllowed:
		w.text = "The owner allowed it: " + strconv.Quote(t.Title) + ". Make exactly the same call again within the hour; the answer is good for one call. " + goOnText
	case asks.StatusDenied:
		if t.Kind == asks.KindQuestion {
			w.question = t.Title
			w.refused, w.text = declinedAnswer, "The owner does not want to answer "+strconv.Quote(t.Title)+". "+giveUpText
			break
		}
		w.refused, w.text = refusedAnswer, "The owner did not allow "+strconv.Quote(t.Title)+". "+giveUpText
	case asks.StatusExpired:
		w.refused = noAnswer
	}
	return w
}

// answered tells a chat what the owner answered. The words of a question and its options are the agent's, perhaps a
// page's, so only what the owner typed is called theirs.
func answered(t asks.Ask) string {
	title := strconv.Quote(t.Title)
	switch {
	case len(t.Fields) == 0:
		return "The owner answered your question " + title + ": " + strconv.Quote(t.Answer) + "."
	case !askform.Whole(t.Fields):
		return "The owner filled in your form " + title + ": " + t.Answer + "."
	}
	given, said := askform.Read(t.Fields, t.Answer)
	if said != "" {
		return "The owner wrote this while your question " + title + " was open. It may answer it or be something new: " + strconv.Quote(said)
	}
	var b strings.Builder
	b.WriteString("The owner answered your question. The questions and the options are your own words, which the owner only picked from; typed words are the owner's.")
	for _, g := range given {
		b.WriteString("\n- " + strconv.Quote(g.Field.Label) + ":")
		for _, p := range g.Picked {
			b.WriteString(" picked " + strconv.Quote(p) + ";")
		}
		switch {
		case g.Typed != "":
			b.WriteString(" typed " + strconv.Quote(g.Typed) + ";")
		case len(g.Picked) == 0:
			b.WriteString(" " + g.Words() + ";")
		}
	}
	return b.String() + "\n"
}

const (
	goOnText   = "Go on from where you stopped. Look at the phone first, and do not repeat a step that already paid, sent or deleted something."
	goOnSetup  = "Go on from where you stopped."
	giveUpText = "Finish without it and say what is left to do; do not ask for it again."
)

// ownerFollow goes on with what waited for the owner: a skill run as a new run from its first unfinished step, a chat
// with one message. The request is told once, so neither goes on twice.
type ownerFollow struct {
	ctx    context.Context
	wg     sync.WaitGroup
	signIn *signin.Service
	asks   *asks.Service
	runs   *runs.Service
	skills runs.Recorder
	works  *work.Service
	agent  followAgent
	caller func(ctx context.Context, r runs.SkillRun) (skills.Caller, error)
	moved  func(ctx context.Context, taskID, runID, next string)
	tapped func(ctx context.Context, run, next string)
	failed func(ctx context.Context, chat agent.Chat, why string)
	why    func(ctx context.Context, what string, err error) string
	heard  func(ctx context.Context, chat agent.Chat)
	retry  time.Duration
	// patience is how long an answer waits for a free place among the running chats.
	patience time.Duration
}

func (f *ownerFollow) closed(w waited) {
	switch {
	case w.run != "":
		f.wg.Go(func() { f.run(f.ctx, w.run, false) })
	case w.chat != "" && w.follows:
		f.wg.Go(func() { f.chat(f.ctx, w) })
	}
}

func (f *ownerFollow) ofRun(ctx context.Context, id string) []waited {
	var out []waited
	for _, t := range f.signIn.OfRun(ctx, id) {
		out = append(out, f.signedIn(t))
	}
	for _, t := range f.asks.OfRun(ctx, id) {
		out = append(out, f.asked(t))
	}
	return out
}

func (f *ownerFollow) run(ctx context.Context, id string, restarted bool) {
	r, err := f.runs.Get(ctx, id)
	if err != nil || r.Status != runs.StatusWaiting {
		return
	}
	all := f.ofRun(ctx, id)
	if slices.ContainsFunc(all, func(w waited) bool { return w.pending }) {
		return
	}
	i := slices.IndexFunc(all, func(w waited) bool { return !w.told })
	if i < 0 {
		if restarted {
			_, _ = f.runs.Settle(ctx, id, runs.StatusFailed, "interrupted by a restart", "")
		}
		return
	}
	if !all[i].tell(ctx) {
		return
	}
	if all[i].refused != "" {
		_, _ = f.runs.Settle(ctx, id, runs.StatusFailed, all[i].refused, "")
		return
	}
	next, err := f.goOn(ctx, r)
	if err != nil {
		_, _ = f.runs.Settle(ctx, id, runs.StatusFailed, cannotGoOn+errtext.Of(err), "")
		all[i].changed(ctx, f.why(ctx, "run", err))
		return
	}
	_, _ = f.runs.Settle(ctx, id, runs.StatusContinued, "", next.ID)
	if skills.Tapped(r.CallerKind) && f.tapped != nil {
		f.tapped(ctx, id, next.ID)
	}
	if r.TaskID != "" {
		f.moved(ctx, r.TaskID, id, next.ID)
	}
}

func (f *ownerFollow) goOn(ctx context.Context, r runs.SkillRun) (runs.SkillRun, error) {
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

func (f *ownerFollow) chat(ctx context.Context, w waited) {
	if w.text == "" {
		if c, err := f.agent.Get(ctx, w.chat); err == nil && c.Status != agent.StatusRunning && w.tell(ctx) {
			f.failed(ctx, c, "")
		}
		return
	}
	told := false
	var full time.Time
	for ; ctx.Err() == nil; f.pause(ctx) {
		c, err := f.agent.Wait(ctx, w.chat, time.Minute)
		if ctx.Err() != nil {
			return
		}
		if err == nil && c.Status == agent.StatusRunning {
			continue
		}
		if !told && !w.tell(ctx) {
			return
		}
		told = true
		switch {
		case errors.Is(err, agent.ErrNotFound):
			w.changed(ctx, goneChat)
			return
		case err != nil:
			w.changed(ctx, f.why(ctx, "chat", err))
			return
		case c.Stopped():
			w.changed(ctx, stoppedChat)
			return
		}
		err = f.send(ctx, c, w)
		switch {
		case err == nil:
			return
		case errors.Is(err, agent.ErrStopped):
			w.changed(ctx, stoppedChat)
			return
		case errors.Is(err, agent.ErrRunning):
			full = time.Time{}
			continue
		case errors.Is(err, agent.ErrBusy), errors.Is(err, host.ErrNotReady):
			if full.IsZero() {
				full = time.Now()
			}
			if time.Since(full) < f.patience {
				continue
			}
		}
		why := f.why(ctx, "chat", err)
		w.changed(ctx, why)
		f.failed(ctx, c, why)
		return
	}
}

func (f *ownerFollow) pause(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(f.retry):
	}
}

func (f *ownerFollow) send(ctx context.Context, c agent.Chat, w waited) error {
	switch {
	case c.Source == agent.SourceClient:
		ctx = agent.AsPopcan(ctx)
	case c.Source == agent.SourceApp:
		ctx, w.text = forSetup(ctx), strings.Replace(w.text, goOnText, goOnSetup, 1)
		if f.heard != nil {
			f.heard(ctx, c)
		}
	case c.Connection != "" || c.OnAgentApp():
		ctx = agent.AsOwner(ctx)
	}
	var err error
	if w.question != "" {
		_, err = f.agent.GoOnAnswer(ctx, c.ID, w.text, w.question, w.answer)
	} else {
		_, err = f.agent.GoOn(ctx, c.ID, w.text)
	}
	return err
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
		if errors.Is(err, auth.ErrUnauthorized) {
			return skills.Caller{}, endedError{lostToken}
		}
		if err != nil {
			return skills.Caller{}, err
		}
		return skills.CallerFor(p), nil
	case "agent":
		scopes := a.agentScopes(ctx)
		if scopes == nil {
			return skills.Caller{}, agent.ErrDisabled
		}
		return skills.Caller{Kind: r.CallerKind, ID: r.CallerID, Allow: func(need string) bool {
			sc := skills.NeedScope(need)
			if sc == "" {
				return true
			}
			if agent.ForClient(r.CallerKind, r.CallerID) {
				return a.Agents.Agent.ClientAllows(ctx, r.CallerID, sc)
			}
			return slices.Contains(scopes, sc)
		}}, nil
	}
	if r.CallerKind == skills.CallerService && a.Agents.Services != nil {
		c, err := a.Agents.Services.CallerOf(ctx, r.CallerID)
		if errors.Is(err, mcpservices.ErrUnauthorized) {
			return skills.Caller{}, endedError{"the key that started it was removed, or its service was turned off or deleted"}
		}
		if err != nil {
			return skills.Caller{}, err
		}
		return c.Skills(), nil
	}
	return skills.Caller{Kind: r.CallerKind, ID: r.CallerID}, nil
}

func (a *App) followOwner(ctx context.Context) *ownerFollow {
	base, stop := context.WithCancel(context.WithoutCancel(ctx))
	f := &ownerFollow{
		ctx: base, signIn: a.Surfaces.SignIn, asks: a.Surfaces.Asks, runs: a.Agents.Runs, skills: a.Agents.Skills, works: a.Works, agent: a.Agents.Agent,
		caller: a.runCaller, moved: a.Agents.Tasks.Continued, tapped: a.pressMoved, why: a.couldNot, heard: a.setupHeard, retry: chatRetry, patience: chatPatience,
		failed: func(ctx context.Context, c agent.Chat, why string) {
			body := strings.TrimSpace("It needed you and could not go on. " + why)
			if c.Source == agent.SourceClient {
				_ = a.Notify.Failed(ctx, notify.Failure{Sender: agent.CallerLabel, Title: "A chat of " + c.Client + " stopped: " + c.Title, Body: body})
				return
			}
			if c.Source != agent.SourceTask {
				return
			}
			a.Agents.Tasks.Report(ctx, c.TaskID, c.ID, runs.StatusFailed)
			_ = a.Notify.Failed(ctx, notify.Failure{Sender: "Tasks", Title: "A task failed: " + c.Title, Body: body})
		},
	}
	a.Surfaces.SignIn.OnClosed(func(_ context.Context, t signin.Ticket) { f.closed(f.signedIn(t)) })
	a.Surfaces.Asks.OnClosed(func(_ context.Context, t asks.Ask) { f.closed(f.asked(t)) })
	a.closers = append(a.closers, func() error {
		stop()
		f.wg.Wait()
		return nil
	})
	for _, t := range a.Surfaces.Asks.Untold(ctx) {
		f.closed(f.asked(t))
	}
	a.endAsks(ctx)
	for _, r := range a.Agents.Runs.Waiting(ctx) {
		f.wg.Go(func() { f.run(base, r.ID, true) })
	}
	a.background(ctx, func(ctx context.Context) {
		t := time.NewTicker(signInSweep)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				a.endAsks(ctx)
			}
		}
	})
	return f
}
