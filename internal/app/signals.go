package app

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/linkopen"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/work"
)

func (a *App) wireSignals(ctx context.Context) {
	a.Signals = signals.New(signals.Options{
		Store: a.Store, Now: time.Now, Log: a.Log, Flows: a.workFlows, Copies: func() bool { return a.tellsCopies(ctx) },
		Poll: func(ctx context.Context, boxes []string) {
			if m := a.Surfaces.Mail; m != nil {
				m.SyncMailboxes(ctx, boxes, signals.PollEvery)
			}
		},
	})
}

// startSignals hands signals the works and traces, which exist only after wireWork.
func (a *App) startSignals(ctx context.Context) {
	if a.Signals == nil {
		return
	}
	traces := a.Traces
	a.Signals.Attach(a.Works, func(ctx context.Context, wk, kind string, data any) { _ = traces.Add(ctx, wk, kind, data, nil) })
	a.background(ctx, func(ctx context.Context) { a.Signals.Run(ctx, 10*time.Minute) })
}

func (a *App) signalMail(ctx context.Context, m mail.NewMail) {
	anchors := make([]msgscan.Anchor, 0, len(m.Links))
	for _, l := range m.Links {
		anchors = append(anchors, msgscan.Anchor{URL: l.URL, Text: l.Text})
	}
	a.Signals.FromMail(ctx, signals.Mail{
		ID: m.ID, Mailbox: m.Account, From: m.From, FromName: m.FromName, To: m.To, Subject: m.Subject, Text: m.Text, Code: m.Code, Lure: m.Lure, Anchors: anchors, Sent: m.At, Received: m.Received,
	})
	a.hookMail(ctx, m)
}

func (a *App) signalSMS(ctx context.Context, m numbers.NewSMS) {
	a.Signals.FromSMS(ctx, signals.SMS{ID: m.ID, Line: m.Line, Number: m.Number, From: m.From, Text: m.Text, Code: m.Code, Lure: m.Lure})
	a.hookSMS(ctx, m)
}

func (a *App) workFlows(wk string) []signals.Flow {
	if a.Network == nil || a.Network.Ring == nil {
		return nil
	}
	fs := a.Network.Ring.List(traffic.FlowFilter{Work: wk, Limit: 200})
	out := make([]signals.Flow, 0, len(fs))
	for _, f := range fs {
		path := ""
		if u, err := url.Parse(f.URL); err == nil {
			path = u.Path
		}
		out = append(out, signals.Flow{Host: f.Host, Method: f.Method, Path: path, At: f.Start})
	}
	return out
}

// codeAccess is what the owner lets a caller read through signals: everything for the
// owner; for agents and tokens nothing unless they may read codes, then mail from
// the mailboxes agents may see, SMS, and notifications of
// any app with inbox.read.
func (a *App) codeAccess(ctx context.Context, owner bool, can func(string) bool) signals.Access {
	if owner {
		return signals.Access{Mail: true, SMS: true, Notifications: true}
	}
	m := a.Surfaces.Mail
	if m == nil || !m.AgentsMayUseCodes(ctx) {
		return signals.Access{}
	}
	boxes := m.AgentMailboxes(ctx)
	acc := signals.Access{Mail: len(boxes) > 0, Mailboxes: boxes, Notifications: can != nil && can("inbox.read")}
	if n := a.Surfaces.Numbers; n != nil {
		acc.SMS = n.AgentsMayReadCodes(ctx)
	}
	return acc
}

func (a *App) toolCodeAccess(ctx context.Context, c toolbox.Caller) signals.Access {
	return a.codeAccess(ctx, c.Kind == "owner", c.Can)
}

type skillCodes struct{ a *App }

func (a *App) skillCodes() skills.Codes {
	if a.Signals == nil {
		return nil
	}
	return skillCodes{a}
}

func (s skillCodes) access(ctx context.Context, c skills.CommCaller) signals.Access {
	return s.a.codeAccess(ctx, c.Owner, nil)
}

func (s skillCodes) query(ctx context.Context, c skills.CommCaller, q skills.CodeQuery) signals.Query {
	q.App = s.a.ownCopy(ctx, q.App, c.Profile)
	return signals.Query(q)
}

func runWork(ctx context.Context) (string, error) {
	if w, ok := work.From(ctx); ok {
		return w.ID, nil
	}
	return "", skills.ErrCommUnavailable
}

func codesErr(err error) error {
	switch {
	case errors.Is(err, signals.ErrTimeout):
		return skills.ErrCodeTimeout
	case errors.Is(err, signals.ErrDenied):
		return skills.ErrCodeDenied
	case errors.Is(err, signals.ErrInvalid):
		return skills.ErrCommInvalid
	}
	return err
}

func (s skillCodes) Expect(ctx context.Context, c skills.CommCaller, q skills.CodeQuery, within time.Duration) error {
	wk, err := runWork(ctx)
	if err != nil {
		return err
	}
	return codesErr(s.a.Signals.Expect(wk, s.access(ctx, c), s.query(ctx, c, q), within))
}

func (s skillCodes) Wait(ctx context.Context, c skills.CommCaller, q skills.CodeQuery, timeout time.Duration) (skills.CodeSignal, error) {
	wk, err := runWork(ctx)
	if err != nil {
		return skills.CodeSignal{}, err
	}
	s.a.Signals.Started(wk, signalOf(c.Event))
	g, err := s.a.Signals.Wait(ctx, wk, s.access(ctx, c), s.query(ctx, c, q), timeout)
	if err != nil {
		return skills.CodeSignal{}, codesErr(err)
	}
	out := skills.CodeSignal{ID: g.ID, Kind: g.Kind, Channel: g.Channel, At: g.At, From: g.From, To: g.To, App: g.App, Code: g.Code, Excerpt: g.Excerpt, Lure: g.Lure}
	if g.Link != nil {
		out.Link = &skills.CodeLink{Site: g.Link.Site, Kind: g.Link.Kind}
	}
	return out, nil
}

func (s skillCodes) Open(ctx context.Context, c skills.CommCaller, id string) (skills.OpenedLink, error) {
	w, ok := work.From(ctx)
	if !ok || s.a.Agents.WebContent == nil {
		return skills.OpenedLink{}, skills.ErrCommUnavailable
	}
	n, _ := s.a.Works.DisplayOf(w)
	got, err := s.a.linkOpener(s.a.Agents.WebContent).Open(ctx, linkopen.Request{Work: w.ID, Access: s.access(ctx, c), ID: id, Display: n})
	switch {
	case errors.Is(err, signals.ErrNoLink), errors.Is(err, signals.ErrOpened):
		return skills.OpenedLink{}, scriptErr(err.Error())
	case err != nil:
		return skills.OpenedLink{}, codesErr(err)
	case got.Status != linkopen.StatusOpened:
		return skills.OpenedLink{}, scriptErr("the link was not opened: " + got.Next)
	}
	return skills.OpenedLink{Site: got.Site, Page: got.Page}, nil
}

// mayOTP asks for a code of an authenticator as for the sign-in it belongs to. The stricter of the login's own choice and
// the answer about signing in counts.
func (s skillCodes) mayOTP(ctx context.Context, c skills.CommCaller, slug string) error {
	if s.a.Surfaces.Asks == nil {
		return nil
	}
	run, ok := runs.From(ctx)
	if !ok {
		return skills.ErrCommUnavailable
	}
	if c.Profile != 0 {
		if in, err := s.a.Surfaces.Stash.InProfile(ctx, slug, c.Profile); err != nil {
			return err
		} else if !in {
			return vault.ErrClosed
		}
	}
	access, name, err := s.a.Surfaces.Stash.CodeAccess(ctx, slug)
	if err != nil {
		return err
	}
	if access == vault.AccessMe {
		return vault.ErrClosed
	}
	caller := skillAsks(s).caller(ctx, skills.AskCaller{Skill: run.Skill, Run: run.ID, After: run.After, Draft: run.Draft})
	caller.OnlyOwner = caller.OnlyOwner || access != vault.AccessAll
	t, err := s.a.Surfaces.Asks.Request(ctx, caller, asks.Request{
		Kind: asks.KindConfirm, Key: "otp " + slug, Title: "Skill " + run.Skill + " wants a one-time code of " + textcap.Quote(name, 80), Body: "Your answer covers this one code.", Acts: []asks.Act{asks.SignIn},
	})
	if err != nil {
		return scriptErr(toolbox.Message(err))
	}
	_, err = askAnswer(t, run.Draft)
	return err
}

func (s skillCodes) TOTP(ctx context.Context, c skills.CommCaller, slug string) (skills.TOTPCode, error) {
	if s.a.Surfaces.Stash == nil {
		return skills.TOTPCode{}, skills.ErrCommUnavailable
	}
	err := s.mayOTP(ctx, c, slug)
	var o vault.StashOTP
	if err == nil {
		o, err = s.a.Surfaces.Stash.OTPBySlug(ctx, slug, vault.StashActor{Kind: "skill", Name: c.ID})
	}
	switch {
	case errors.Is(err, vault.ErrNotFound):
		return skills.TOTPCode{}, skills.ErrCommNotFound
	case errors.Is(err, vault.ErrInvalid):
		return skills.TOTPCode{}, skills.ErrCommInvalid
	case errors.Is(err, vault.ErrClosed):
		return skills.TOTPCode{}, skills.ErrCodeDenied
	case err != nil:
		return skills.TOTPCode{}, err
	}
	return skills.TOTPCode{Code: o.Code, IssuedAt: o.IssuedAt, Period: o.Period}, nil
}
