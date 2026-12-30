package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	noAnswer      = "the owner did not answer in time"
	refusedAnswer = "the owner did not allow it"
	// declinedAnswer ends a run whose question the owner declined.
	declinedAnswer = "the owner does not want to answer"
)

func (a *App) appRule(ctx context.Context, app string, act asks.Act) (asks.Level, error) {
	if a.Apps == nil {
		return asks.Default, nil
	}
	return a.Apps.Level(ctx, app, act)
}

func (a *App) wireAsks(ctx context.Context, now func() time.Time) {
	svc := asks.New(asks.Deps{
		Q: a.Store.Q, Inbox: a.Surfaces.Inbox, Policy: a.agentPolicy, Rule: a.appRule, Ended: a.asked, EndedNow: a.askedNow, Now: now, Log: a.Log,
		Audit: func(ctx context.Context, actor, action, target string) {
			if a.Audit != nil {
				_ = a.Audit.Record(ctx, actor, action, target, http.StatusOK)
			}
		},
	})
	a.Surfaces.Asks = svc
	a.Surfaces.Inbox.OnResolved(asks.Asker, svc)
	a.background(ctx, func(ctx context.Context) {
		t := time.NewTicker(signInSweep)
		defer t.Stop()
		for {
			svc.Sweep(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	})
}

// skillAsks puts what a skill run asks to the owner. A run never waits with the phone: it goes on as a new run after the answer.
type skillAsks struct{ a *App }

func (s skillAsks) caller(ctx context.Context, c skills.AskCaller) asks.Caller {
	caller := asks.Caller{Key: "skill:" + c.Skill, Label: "Skill " + c.Skill, Run: c.Run, After: c.After, Chat: chatref.Chat(ctx), Unattended: true, OnlyOwner: s.a.steered(ctx, c.Run)}
	_, caller.List = s.a.forWhom(ctx, c.Run)
	if c.Draft {
		caller.Run, caller.After, caller.Unattended = draftRun+c.Skill, draftRun+c.Skill, false
	}
	return caller
}

func (s skillAsks) Refuses(ctx context.Context, apps, risks []string) bool {
	return s.a.Surfaces.Asks.Refuses(ctx, apps, asks.ActsOf(risks))
}

// Enter leaves an app that agents may never use to the device layer, which refuses each call that reaches it.
func (s skillAsks) Enter(ctx context.Context, c skills.AskCaller, app string) error {
	if l, err := s.a.appRule(ctx, app, asks.Open); err == nil && l != asks.AskMe {
		return nil
	}
	t, err := s.a.Surfaces.Asks.Enter(ctx, s.caller(ctx, c), app, s.a.appName(ctx, app), asks.Open)
	if err != nil {
		return scriptErr(toolbox.Message(err))
	}
	_, err = askAnswer(t, c.Draft)
	return err
}

func (s skillAsks) Request(ctx context.Context, c skills.AskCaller, r skills.AskRequest) (json.RawMessage, error) {
	caller := s.caller(ctx, c)
	caller.OnlyOwner = caller.OnlyOwner || r.OnlyOwner
	if who, _ := s.a.forWhom(ctx, c.Run); who != "" {
		// Only what does nothing but send may follow the owner's answers: its daily limit holds it.
		caller.Label += who
		caller.OnlyOwner = caller.OnlyOwner || r.Kind != skills.AskConfirm || len(r.Risk) != 1 || r.Risk[0] != "sends"
	}
	run, _ := runs.From(ctx)
	req := asks.Request{Task: run.Task, Kind: r.Kind, Action: r.Action, Step: r.Step, Title: r.Title, Body: r.Text, Details: r.Details, Fields: r.Fields, To: r.Payment.To, Apps: r.Apps, Acts: asks.ActsOf(r.Risk)}
	if r.Payment.Amount != "" {
		n, ok := askform.Amount(r.Payment.Amount)
		if !ok {
			return nil, scriptErr("the amount is not a number")
		}
		req.Amount, req.Known, req.Currency = n, true, r.Payment.Currency
	}
	t, err := s.a.Surfaces.Asks.Request(ctx, caller, req)
	if err != nil {
		return nil, scriptErr(toolbox.Message(err))
	}
	return askAnswer(t, c.Draft)
}

func askAnswer(t asks.Ask, draft bool) (json.RawMessage, error) {
	switch {
	case t.Status == asks.StatusAllowed, t.Status == asks.StatusAnswered:
		return json.RawMessage(t.Answer), nil
	case t.Status == asks.StatusPending && draft:
		return nil, scriptErr("the owner is asked in the Inbox; run the draft again after they answer")
	case t.Status == asks.StatusPending:
		return nil, skills.ErrWaiting
	}
	return nil, skills.ErrRefused
}

// steered says whether the agent made this call or run on somebody else's word: in an API client's chat, or in one that a
// message started. A run works apart from the chat
// that started it, so its own record tells. One that cannot be read counts as a client's.
func (a *App) steered(ctx context.Context, run string) bool {
	if chatref.Client(ctx) != "" || chatref.Event(ctx) != "" {
		return true
	}
	if run == "" || a.Agents.Runs == nil {
		return false
	}
	r, err := a.Agents.Runs.Get(ctx, run)
	if err != nil || agent.ForClient(r.CallerKind, r.CallerID) || r.CallerKind == "agent" && r.Event != "" {
		return true
	}
	if r.TaskID == "" || a.Agents.Tasks == nil {
		return false
	}
	from, err := a.Agents.Tasks.Outside(ctx, r.TaskID)
	return err != nil || from != ""
}

// forWhom names the caller from outside that a run works for and the caller's list, or nothing.
func (a *App) forWhom(ctx context.Context, run string) (who, list string) {
	if run == "" || a.Agents.Runs == nil {
		return "", ""
	}
	r, err := a.Agents.Runs.Get(ctx, run)
	if err != nil || !skills.Outside(r.CallerKind) {
		return "", ""
	}
	return " for " + cmp.Or(r.Caller, r.CallerKind), cmp.Or(r.ForTask, r.CallerKind)
}

type ownerAsk struct {
	asks *asks.Service
	// held is the app the caller works in, so that the Apps section shows where a request came from.
	held func(ctx context.Context) []string
	task func(ctx context.Context) string
}

func ofTask(ctx context.Context, task func(context.Context) string) string {
	if task == nil {
		return ""
	}
	return task(ctx)
}

func where(ctx context.Context, held func(context.Context) []string) []string {
	if held == nil {
		return nil
	}
	return held(ctx)
}

func askerKey(c toolbox.Caller) string { return c.Kind + ":" + c.ID }

// asker ties a request to the caller and, inside an agent chat, to that chat, so another chat cannot read its answer.
func asker(ctx context.Context, c toolbox.Caller) asks.Caller {
	return asks.Caller{Key: askerKey(c), Label: asking(ctx, c.Label), Chat: chatref.Chat(ctx), Unattended: c.Unattended || c.App != "", OnlyOwner: c.Client != "" || chatref.Assist(ctx)}
}

func (o ownerAsk) Ask(ctx context.Context, c toolbox.Caller, q toolbox.Question) (asks.Ask, error) {
	return o.asks.Request(ctx, asker(ctx, c), asks.Request{Task: ofTask(ctx, o.task), Kind: asks.KindQuestion, Title: q.Title, Body: q.Text, Options: q.Options, Fields: q.Fields, EachRun: chatref.Event(ctx) != "", Apps: where(ctx, o.held)})
}

func (o ownerAsk) Answer(ctx context.Context, c toolbox.Caller, id string, wait time.Duration) (asks.Ask, error) {
	a, err := o.asks.Own(ctx, asker(ctx, c), id)
	if errors.Is(err, asks.ErrNotFound) {
		return a, toolbox.ErrQuestion
	}
	if err != nil {
		return a, err
	}
	// Only a question brings its chat to go on by itself, so only there one wait is enough.
	follows := a.Chat != "" && a.Kind == asks.KindQuestion
	if a.Status == asks.StatusPending && wait > 0 && (!follows || o.asks.FirstWait(id)) {
		if a, err = o.asks.Wait(ctx, id, wait); err != nil {
			return a, err
		}
	}
	if follows && a.Status != asks.StatusPending && ctx.Err() == nil {
		// The chat reads it now, so it does not go on with the same answer again.
		o.asks.Tell(ctx, id)
	}
	return a, nil
}

func (o ownerAsk) OfRun(ctx context.Context, run string) []asks.Ask { return o.asks.OfRun(ctx, run) }

func (o ownerAsk) Get(ctx context.Context, id string) (asks.Ask, error) { return o.asks.Get(ctx, id) }

func (o ownerAsk) Code(ctx context.Context, c toolbox.Caller, id string) string {
	return o.asks.Code(ctx, askerKey(c), id)
}

func (o ownerAsk) Reply(ctx context.Context, c toolbox.Caller, id, code string, r asks.Reply) (asks.Ask, error) {
	return o.asks.Answer(ctx, askerKey(c), id, code, r)
}

type agentApprovals struct {
	in    *inbox.Service
	asks  *asks.Service
	works *work.Service
	held  func(ctx context.Context) []string
	task  func(ctx context.Context) string
}

func (x agentApprovals) Request(ctx context.Context, r agent.Approval) (string, bool, error) {
	sender := r.Sender
	if sender == "" {
		sender = agent.CallerLabel
	}
	t, err := x.in.RequestApproval(ctx, inbox.ApprovalRequest{
		Asker: agent.ApprovalAsker, Ref: r.Ref, Sender: sender, SenderKey: "agent:" + cmp.Or(r.Caller, agent.CallerID),
		Title: r.Title, Body: r.Body, Details: r.Details, GrantKey: r.GrantKey, TTL: r.TTL, Chat: r.Chat, TaskID: ofTask(ctx, x.task),
	})
	return t.ID, t.Decision == inbox.AllowAlways, err
}

func (x agentApprovals) StandingGrants(ctx context.Context) ([]string, error) {
	if x.in == nil {
		return nil, nil
	}
	gs, err := x.in.Grants(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(gs))
	for _, g := range gs {
		out = append(out, g.Key)
	}
	return out, nil
}

func (x agentApprovals) Withdraw(ctx context.Context, item string) {
	_ = x.in.TakeBack(ctx, item, stoppedChat)
}

func (x agentApprovals) caller(r agent.Approval) asks.Caller {
	return asks.Caller{Key: "agent:" + cmp.Or(r.Caller, agent.CallerID), Label: r.Sender, Chat: r.Chat, Unattended: true, OnlyOwner: r.OnlyOwner}
}

func (x agentApprovals) Passed(ctx context.Context, r agent.Approval) {
	x.asks.Passed(ctx, x.caller(r), r.Title, r.Tool)
}

func (x agentApprovals) Later(ctx context.Context, r agent.Approval) (agent.StepAnswer, error) {
	t, err := x.asks.Request(ctx, x.caller(r), asks.Request{Task: ofTask(ctx, x.task), Kind: asks.KindConfirm, Action: r.Tool + " " + r.Details, Title: r.Title, Body: r.Body, Details: r.Details, Grant: r.GrantKey, Apps: where(ctx, x.held)})
	if err != nil {
		return agent.StepDenied, err
	}
	switch t.Status {
	case asks.StatusAllowed:
		return agent.StepAllowed, nil
	case asks.StatusPending:
		if w, ok := work.From(ctx); ok && x.works != nil {
			x.works.Release(w)
		}
		return agent.StepWaits, nil
	}
	return agent.StepDenied, nil
}
