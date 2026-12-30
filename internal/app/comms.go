package app

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/mailbox/imap"
	"github.com/popcan-app/popcan/internal/mailbox/smtp"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/numbers/homebox"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
	"github.com/popcan-app/popcan/internal/telephony/plivo"
	"github.com/popcan-app/popcan/internal/telephony/telnyx"
	"github.com/popcan-app/popcan/internal/telephony/twilio"
	"github.com/popcan-app/popcan/internal/telephony/vonage"
	"github.com/popcan-app/popcan/internal/telephony/zadarma"
	"github.com/popcan-app/popcan/internal/voice/sipua"
)

const numbersPollEvery = 2 * time.Minute

func (a *App) wireComms(ctx context.Context) {
	a.wireSignals(ctx)
	sec := stash.New(a.Surfaces.Stash)
	fetcher := imap.New(imap.Options{})
	a.Surfaces.Mail = mail.New(mail.Options{
		Store: a.Store, Secrets: sec, Fetcher: fetcher, Lister: fetcher, Sender: smtp.New(smtp.Options{}),
		Config: a.Settings, Approve: a.approveMail, Gate: sendGate{a}, Now: time.Now, Log: a.Log,
	})
	a.Surfaces.Mail.OnNew(a.signalMail)
	mail.Register(a.API, a.Surfaces.Mail)
	a.Surfaces.Inbox.OnResolved(mail.ApprovalAsker, inbox.CallbackFunc(func(ctx context.Context, r inbox.Resolution) error {
		yes := r.Decision == inbox.AllowOnce || r.Decision == inbox.AllowAlways
		before, err := a.Surfaces.Mail.AgentSend(ctx, r.Ref)
		if yes && (err != nil || before.Status != mail.OutboxPending) {
			return &inbox.NothingError{Why: "The mail no longer waits, so nothing was sent."}
		}
		err = a.Surfaces.Mail.Resolved(ctx, r.Ref, yes)
		if !yes {
			return err
		}
		a.allowedMail(context.WithoutCancel(ctx), r.ItemID, r.Ref, err)
		return nil
	}))
	a.tellUntold(ctx)
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Mail.Run(ctx, time.Minute) })

	a.Surfaces.Codes = codes.New(codes.Options{Store: a.Store, Now: time.Now, Log: a.Log, Access: func(ctx context.Context) codes.Access {
		acc := a.Surfaces.Mail.CodeAccess(ctx)
		acc.Kept = a.keptApps(ctx)
		return acc
	}})
	codes.Register(a.API, a.Surfaces.Codes)
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Codes.Run(ctx, time.Minute) })

	box := fritzbox.New(fritzbox.Options{})
	a.Surfaces.Numbers = numbers.New(numbers.Options{
		Store: a.Store, Secrets: sec, Settings: a.Settings, Approvals: sendApprovals{a.Surfaces.Inbox}, Gate: sendGate{a}, Drafter: numbersDrafter{a}, Now: time.Now, Log: a.Log,
		Providers: append([]telephony.Provider{zadarma.New("", nil), twilio.New("", nil), telnyx.New("", nil), vonage.New("", nil), plivo.New("", nil), box}, a.telephony...),
		HomeBoxes: homebox.Built,
	})
	a.Surfaces.Numbers.OnNew(a.signalSMS)
	a.Surfaces.Inbox.OnResolved(numbers.Asker, inbox.CallbackFunc(a.Surfaces.Numbers.Resolved))
	a.Surfaces.Numbers.TellUntold(ctx)
	numbers.Register(a.API, a.Surfaces.Numbers, func(ctx context.Context) string { return a.Settings.Get(ctx, "server.origin") })
	homebox.Register(a.API, nil, a.recentOwner)
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Numbers.Run(ctx, numbersPollEvery) })
	a.Shell.Add(count("calls", "numbers.read", a.Surfaces.Numbers.Unread))
	sound := a.soundPort()
	a.wireCalls(ctx, sound, sipua.New(sipua.Options{Log: a.Log, Sound: sound, Contacts: filepath.Join(a.Config.DataDir, "sip-contacts.json")}))
}

// tellUntold says of the mails whose sending the last server did not end what became of them.
func (a *App) tellUntold(ctx context.Context) {
	l, err := a.Surfaces.Mail.Untold(ctx)
	if err != nil {
		a.Log.Warn("what became of the mails at the last stop is not known", "error", err)
	}
	for _, u := range l {
		a.allowedMail(ctx, u.Item, u.ID, u.Err)
	}
}

// allowedMail puts what became of a mail on the request the owner allowed, and tells them when it failed.
func (a *App) allowedMail(ctx context.Context, item, id string, err error) {
	res := inbox.InboxResult{State: inbox.ResultDone, Mail: id}
	if err != nil {
		res.State, res.Reason = inbox.ResultFailed, mail.FailReason(err)
		a.allowedMailFailed(ctx, item, id, err)
	}
	a.Surfaces.Inbox.Report(ctx, item, res)
}

func (a *App) allowedMailFailed(ctx context.Context, item, id string, cause error) {
	m := inbox.Message{Kind: inbox.KindMessage, Sender: "Mail", SenderKey: "mail:failed", Title: "A mail you allowed was not sent", Body: mail.FailReason(cause), Event: id}
	if errors.Is(cause, mail.ErrUnsure) {
		m.Title = "A mail you allowed may have been sent"
	}
	if it, err := a.Surfaces.Inbox.Get(ctx, item); err == nil {
		subject := ""
		for l := range strings.Lines(it.Details) {
			if v, ok := strings.CutPrefix(l, "Subject: "); ok {
				subject = strings.TrimSpace(v)
				break
			}
		}
		m.Body = "To " + it.To + ". Subject: " + cmp.Or(subject, "none") + "\n" + m.Body
	}
	if _, err := a.Surfaces.Inbox.Post(ctx, m); err != nil {
		a.Log.Warn("notice about a mail not kept")
	}
}

const mailApprovalTTL = 24 * time.Hour

func (a *App) approveMail(ctx context.Context, r mail.Approval) (string, error) {
	if _, ok := outsideCaller(ctx); ok {
		r.Task = ""
	}
	key := "mail:" + r.Sender
	if p, ok := api.PrincipalFrom(ctx); ok && p.TokenID != "" {
		key = "mail:token:" + p.TokenID
	}
	t, err := sendApprovals{a.Surfaces.Inbox}.RequestApproval(ctx, inbox.ApprovalRequest{
		Asker: mail.ApprovalAsker, Ref: r.Ref, Sender: r.Sender, SenderKey: key,
		Title: r.Title, Body: r.Body, Details: r.Details, TTL: mailApprovalTTL, Limit: r.Limit, TaskID: r.Task, GrantKey: r.Grant,
		Facts: inbox.Facts{Effect: r.Effect, Warning: inbox.WarnSends, To: r.To},
	})
	return t.ID, err
}
