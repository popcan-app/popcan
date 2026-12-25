package app

import (
	"context"
	"path/filepath"
	"time"

	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/mailbox/imap"
	"github.com/popcan-app/popcan/internal/mailbox/smtp"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/telephony"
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
		return a.Surfaces.Mail.Resolved(ctx, r.Ref, r.Decision == inbox.AllowOnce || r.Decision == inbox.AllowAlways)
	}))
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Mail.Run(ctx, time.Minute) })

	a.Surfaces.Codes = codes.New(codes.Options{Store: a.Store, Now: time.Now, Log: a.Log, Access: func(ctx context.Context) codes.Access {
		acc := a.Surfaces.Mail.CodeAccess(ctx)
		acc.Kept = a.keptApps(ctx)
		return acc
	}})
	codes.Register(a.API, a.Surfaces.Codes)
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Codes.Run(ctx, time.Minute) })

	a.Surfaces.Numbers = numbers.New(numbers.Options{
		Store: a.Store, Secrets: sec, Settings: a.Settings, Approvals: sendApprovals{a.Surfaces.Inbox}, Gate: sendGate{a}, Drafter: numbersDrafter{a}, Now: time.Now, Log: a.Log,
		Providers: append([]telephony.Provider{zadarma.New("", nil), twilio.New("", nil), telnyx.New("", nil), vonage.New("", nil), plivo.New("", nil)}, a.telephony...),
	})
	a.Surfaces.Numbers.OnNew(a.signalSMS)
	a.Surfaces.Inbox.OnResolved(numbers.Asker, inbox.CallbackFunc(a.Surfaces.Numbers.Resolved))
	numbers.Register(a.API, a.Surfaces.Numbers, func(ctx context.Context) string { return a.Settings.Get(ctx, "server.origin") })
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Numbers.Run(ctx, numbersPollEvery) })
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) { s.Counts["sip"] = a.Surfaces.Numbers.Unread(ctx) }))
	sound := a.soundPort()
	a.wireCalls(ctx, sound, sipua.New(sipua.Options{Log: a.Log, Sound: sound, Contacts: filepath.Join(a.Config.DataDir, "sip-contacts.json")}))
}

const mailApprovalTTL = 24 * time.Hour

func (a *App) approveMail(ctx context.Context, r mail.Approval) (string, error) {
	if _, ok := outsideCaller(ctx); ok {
		r.Task = ""
	}
	t, err := sendApprovals{a.Surfaces.Inbox}.RequestApproval(ctx, inbox.ApprovalRequest{
		Asker: mail.ApprovalAsker, Ref: r.Ref, Sender: r.Sender, SenderKey: "mail:" + r.Sender,
		Title: r.Title, Body: r.Body, Details: r.Details, TTL: mailApprovalTTL, Limit: r.Limit, TaskID: r.Task, GrantKey: r.Grant,
	})
	return t.ID, err
}
