package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/widgets"
)

// maxContinued ends a circle of runs that went on as each other.
const maxContinued = 100

// presser is what a button is on: the kind of its runs' caller, the key of its payment requests, and its name.
type presser struct{ kind, label string }

var (
	onWidget = presser{skills.CallerWidget, "Widget"}
	onPage   = presser{skills.CallerPage, "Page"}
)

func (p presser) caller() skills.Caller { return skills.Caller{Kind: p.kind, ID: p.kind} }

type widgetSkills interface {
	Authorize(ctx context.Context, c skills.Caller, slug, name string) (skills.Grant, error)
}

type widgetRuns interface {
	Submit(ctx context.Context, req runs.Request) (runs.SkillRun, error)
	Get(ctx context.Context, id string) (runs.SkillRun, error)
}

type widgetRunner struct {
	on   presser
	sk   widgetSkills
	runs widgetRuns
	// auto is the owner's answer that lets payments within the limits go: with it the run itself asks, within the limits.
	auto func(ctx context.Context) bool
	// never says that the owner forbids paying in one of the apps, so nobody is asked about it.
	never func(ctx context.Context, apps []string) bool
}

func (w widgetRunner) Function(ctx context.Context, ref string) (widgets.Function, error) {
	slug, fn, err := skills.ParseRef(ref)
	if err != nil {
		return widgets.Function{}, widgets.ErrNoFunction
	}
	g, err := w.sk.Authorize(ctx, w.on.caller(), slug, fn)
	if err != nil {
		return widgets.Function{}, widgetRunErr(err)
	}
	apps := g.Targets(0)
	if skills.Pays(g.Function) && w.never != nil && w.never(ctx, apps) {
		return widgets.Function{}, widgets.ErrDenied
	}
	return widgets.Function{Apps: apps, Why: g.Function.Why, Tree: g.Skill.TreeHash, Pays: skills.Pays(g.Function) && (w.auto == nil || !w.auto(ctx))}, nil
}

func (w widgetRunner) Start(ctx context.Context, ref string, params json.RawMessage, confirmed string) (string, error) {
	fn, err := w.Function(ctx, ref)
	if err != nil {
		return "", err
	}
	if fn.Pays && confirmed != fn.Tree {
		return "", widgets.ErrNotApproved
	}
	r, err := w.runs.Submit(ctx, runs.Request{Ref: ref, Params: params, Caller: w.on.caller(), CallerLabel: w.on.label, Confirmed: confirmed})
	if err != nil {
		return "", widgetRunErr(err)
	}
	return r.ID, nil
}

func (w widgetRunner) Outcome(ctx context.Context, run string) (over, ok bool) {
	for range maxContinued {
		r, err := w.runs.Get(ctx, run)
		if err != nil {
			return errors.Is(err, runs.ErrNotFound), false
		}
		switch r.Status {
		case runs.StatusQueued, runs.StatusRunning, runs.StatusWaiting:
			return false, false
		case runs.StatusContinued:
			run = r.ContinuedAs
		default:
			return true, r.Status == runs.StatusDone
		}
	}
	return true, false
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

// widgetPayments asks the owner about a payment from a widget or a page, through the same requests as every other payment.
type widgetPayments struct {
	on   presser
	asks *asks.Service
	in   *inbox.Service
}

func (p widgetPayments) Confirm(ctx context.Context, r widgets.PaymentRequest) (string, error) {
	if textcap.Clean(string(r.Params), inbox.MaxDetails) != string(r.Params) {
		return "", widgets.ErrInvalid
	}
	lines := []string{
		"You pressed a button that pays. It runs once if you allow it, and never by itself. Popcan does not know the amount.",
		"",
		p.on.label + ": " + textcap.Line(r.Widget, widgets.MaxTitle),
		"Button: " + textcap.Line(r.Label, widgets.MaxTitle),
		"Function: " + r.Ref,
	}
	if why := textcap.Line(r.Why, 300); why != "" {
		lines = append(lines, "The skill says: "+why)
	}
	a, err := p.asks.Request(ctx, asks.Caller{Key: p.on.kind, Label: p.on.label, Run: r.ID}, asks.Request{
		Kind: asks.KindPay, Action: r.Ref, Title: "Allow a payment by " + r.Ref + "?", Body: strings.Join(lines, "\n"), Details: string(r.Params), TTL: widgets.PaymentTTL,
		Apps: r.Apps, Acts: []asks.Act{asks.Pay},
	})
	if err == nil && a.Status == asks.StatusDenied {
		return "", widgets.ErrDenied
	}
	return a.Item, err
}

// payee runs what a payment was asked for.
type payee interface {
	PaymentAnswered(ctx context.Context, id string, allowed bool) error
}

func (p widgetPayments) closed(ws payee) func(context.Context, asks.Ask) {
	return func(ctx context.Context, a asks.Ask) {
		if a.Caller != p.on.kind || a.Kind != asks.KindPay {
			return
		}
		allowed := a.Status == asks.StatusAllowed
		if err := ws.PaymentAnswered(ctx, a.Run, allowed); err != nil && allowed {
			_, _ = p.in.Post(ctx, inbox.Message{
				Kind: inbox.KindMessage, Source: "agent", Sender: p.on.label, Title: "The payment did not start",
				Body: "You allowed it, but the skill has changed, was paused or could not run. Nothing was paid. Press the button again.",
			})
		}
	}
}

type presses interface {
	payee
	SetRunner(r widgets.Runner)
	SetPayments(p widgets.Payments)
	RunEnded(ctx context.Context, run string, ok bool)
	Recover(ctx context.Context) error
}

func (a *App) wirePresses(ctx context.Context, on presser, ws presses) {
	ws.SetRunner(widgetRunner{on: on, sk: a.Agents.Skills, runs: a.Agents.Runs, auto: func(ctx context.Context) bool {
		return a.Surfaces.Asks != nil && a.Surfaces.Asks.PaysItself(ctx)
	}, never: func(ctx context.Context, apps []string) bool {
		return a.Surfaces.Asks != nil && a.Surfaces.Asks.Refuses(ctx, apps, []asks.Act{asks.Pay})
	}})
	if a.Surfaces.Asks != nil {
		p := widgetPayments{on: on, asks: a.Surfaces.Asks, in: a.Surfaces.Inbox}
		ws.SetPayments(p)
		a.Surfaces.Asks.OnClosed(p.closed(ws))
	}
	a.Agents.Runs.OnFinish(func(r runs.SkillRun) {
		if r.CallerKind == on.kind && r.Status != runs.StatusWaiting {
			ws.RunEnded(context.WithoutCancel(ctx), r.ID, r.Status == runs.StatusDone)
		}
	})
	if err := ws.Recover(ctx); err != nil {
		a.Log.Warn("settling presses after a restart failed", "on", on.kind)
	}
}

func (a *App) wireWidgetTaps(ctx context.Context) {
	a.Agents.Widgets.SetTx(a.Store.Tx)
	a.wirePresses(ctx, onWidget, a.Agents.Widgets)
}

// pressMoved follows the run of a button that waited for the owner and went on as another one.
func (a *App) pressMoved(ctx context.Context, run, next string) {
	a.Agents.Widgets.RunMoved(ctx, run, next)
	if a.Agents.Pages != nil {
		a.Agents.Pages.RunMoved(ctx, run, next)
	}
}
