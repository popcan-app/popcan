package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/widgets"
)

const widgetPayAsker = "widget-pay"

type widgetSkills interface {
	Authorize(ctx context.Context, c skills.Caller, slug, name string) (skills.Grant, error)
}

type widgetRuns interface {
	Submit(ctx context.Context, req runs.Request) (runs.SkillRun, error)
	Get(ctx context.Context, id string) (runs.SkillRun, error)
}

type widgetRunner struct {
	sk   widgetSkills
	runs widgetRuns
}

var widgetCaller = skills.Caller{Kind: skills.CallerWidget, ID: skills.CallerWidget}

func (w widgetRunner) Function(ctx context.Context, ref string) (widgets.Function, error) {
	slug, fn, err := skills.ParseRef(ref)
	if err != nil {
		return widgets.Function{}, widgets.ErrNoFunction
	}
	g, err := w.sk.Authorize(ctx, widgetCaller, slug, fn)
	if err != nil {
		return widgets.Function{}, widgetRunErr(err)
	}
	return widgets.Function{Why: g.Function.Why, Tree: g.Skill.TreeHash, Pays: skills.Pays(g.Function)}, nil
}

func (w widgetRunner) Start(ctx context.Context, ref string, params json.RawMessage, confirmed string) (string, error) {
	fn, err := w.Function(ctx, ref)
	if err != nil {
		return "", err
	}
	if fn.Pays && confirmed != fn.Tree {
		return "", widgets.ErrNotApproved
	}
	r, err := w.runs.Submit(ctx, runs.Request{Ref: ref, Params: params, Caller: widgetCaller, CallerLabel: "Widget", Confirmed: confirmed})
	if err != nil {
		return "", widgetRunErr(err)
	}
	return r.ID, nil
}

func (w widgetRunner) Outcome(ctx context.Context, run string) (over, ok bool) {
	r, err := w.runs.Get(ctx, run)
	if err != nil {
		return errors.Is(err, runs.ErrNotFound), false
	}
	return r.Status != runs.StatusQueued && r.Status != runs.StatusRunning, r.Status == runs.StatusDone
}

func widgetRunErr(err error) error {
	switch {
	case errors.Is(err, skills.ErrAppMissing):
		return widgets.ErrPaused
	case errors.Is(err, skills.ErrNotApproved), errors.Is(err, skills.ErrDenied):
		return widgets.ErrNotApproved
	case errors.Is(err, skills.ErrNotFound):
		return widgets.ErrNoFunction
	case errors.Is(err, runs.ErrQueueFull):
		return widgets.ErrBusy
	}
	return err
}

// widgetPayments is the only place that asks the owner about a payment from a widget. It becomes the pay confirmation
// card once that exists; nothing else has to change.
type widgetPayments struct{ in *inbox.Service }

func (p widgetPayments) Confirm(ctx context.Context, r widgets.PaymentRequest) (string, error) {
	if textcap.Clean(string(r.Params), inbox.MaxDetails) != string(r.Params) {
		return "", widgets.ErrInvalid
	}
	lines := []string{
		"You pressed a button that pays. It runs once if you allow it, and never by itself. Popcan does not know the amount.",
		"",
		"Widget: " + textcap.Line(r.Widget, widgets.MaxTitle),
		"Button: " + textcap.Line(r.Label, widgets.MaxTitle),
		"Function: " + r.Ref,
	}
	if why := textcap.Line(r.Why, 300); why != "" {
		lines = append(lines, "The skill says: "+why)
	}
	t, err := p.in.RequestApproval(ctx, inbox.ApprovalRequest{
		Asker: widgetPayAsker, Ref: r.ID, Sender: "Widget", SenderKey: widgetPayAsker,
		Title: "Allow a payment by " + r.Ref + "?", Body: strings.Join(lines, "\n"), Details: string(r.Params), TTL: widgets.PaymentTTL,
	})
	return t.ID, err
}

func (p widgetPayments) answered(ws *widgets.Service) inbox.CallbackFunc {
	return func(ctx context.Context, r inbox.Resolution) error {
		err := ws.PaymentAnswered(ctx, r.Ref, r.Decision == inbox.AllowOnce)
		if err != nil && r.Decision == inbox.AllowOnce {
			_, _ = p.in.Post(ctx, inbox.Message{
				Kind: inbox.KindMessage, Source: "agent", Sender: "Widget", Title: "The payment did not start",
				Body: "You allowed it, but the skill has changed, was paused or could not run. Nothing was paid. Press the button again.",
			})
		}
		return err
	}
}

func (a *App) wireWidgetTaps(ctx context.Context) {
	ws := a.Agents.Widgets
	ws.SetTx(a.Store.Tx)
	ws.SetRunner(widgetRunner{sk: a.Agents.Skills, runs: a.Agents.Runs})
	if a.Surfaces.Inbox != nil {
		p := widgetPayments{a.Surfaces.Inbox}
		ws.SetPayments(p)
		a.Surfaces.Inbox.OnResolved(widgetPayAsker, p.answered(ws))
	}
	a.Agents.Runs.OnFinish(func(r runs.SkillRun) {
		if r.CallerKind == skills.CallerWidget {
			ws.RunEnded(context.WithoutCancel(ctx), r.ID, r.Status == runs.StatusDone)
		}
	})
	if err := ws.Recover(ctx); err != nil {
		a.Log.Warn("settling widget taps after a restart failed")
	}
}
