package app

import (
	"context"
	"encoding/base64"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/mailbox/imap"
	"github.com/popcan-app/popcan/internal/mailbox/smtp"
	"github.com/popcan-app/popcan/internal/mailparse"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/smtpin"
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
		Store: a.Store, Secrets: sec, Fetcher: fetcher, Lister: fetcher, Watcher: fetcher, Sender: smtp.New(smtp.Options{}),
		Images: newMailImages(), Config: a.Settings, Approve: a.approveMail, Auto: a.sendsAlone, Gate: sendGate{a}, Now: time.Now, Log: a.Log,
	})
	a.Surfaces.Mail.OnNew(a.signalMail)
	mail.Register(a.API, a.Surfaces.Mail)
	a.Surfaces.Inbox.OnResolved(mail.ApprovalAsker, inbox.CallbackFunc(func(ctx context.Context, r inbox.Resolution) error {
		return a.Surfaces.Mail.Resolved(ctx, r.Ref, r.Decision == inbox.AllowOnce || r.Decision == inbox.AllowAlways)
	}))
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Mail.Run(ctx, time.Minute, a.Surfaces.Mail.CheckEvery) })
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Mail.RunPush(ctx, time.Minute) })
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) { s.Counts["mail"] = a.Surfaces.Mail.UnreadCount(ctx) }))
	a.wireMailListener(ctx)

	a.Surfaces.Codes = codes.New(codes.Options{Store: a.Store, Now: time.Now, Log: a.Log, Access: func(ctx context.Context) codes.Access {
		acc := a.Surfaces.Mail.CodeAccess(ctx)
		acc.Kept = a.keptApps(ctx)
		return acc
	}})
	codes.Register(a.API, a.Surfaces.Codes)
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Codes.Run(ctx, time.Minute) })

	a.Surfaces.Numbers = numbers.New(numbers.Options{
		Store: a.Store, Secrets: sec, Settings: a.Settings, Approvals: sendApprovals{a.Surfaces.Inbox}, Auto: a.sendsAlone, Gate: sendGate{a}, Drafter: numbersDrafter{a}, Now: time.Now, Log: a.Log,
		Providers: append([]telephony.Provider{zadarma.New("", nil), twilio.New("", nil), telnyx.New("", nil), vonage.New("", nil), plivo.New("", nil)}, a.telephony...),
	})
	a.Surfaces.Numbers.OnNew(a.signalSMS)
	a.Surfaces.Inbox.OnResolved(numbers.Asker, inbox.CallbackFunc(a.Surfaces.Numbers.Resolved))
	numbers.Register(a.API, a.Surfaces.Numbers, func(ctx context.Context) string { return a.Settings.Get(ctx, "server.origin") })
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Numbers.Run(ctx, numbersPollEvery) })
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) { s.Counts["sip"] = a.Surfaces.Numbers.Unread(ctx) }))
	sound := a.soundPort()
	a.wireCalls(ctx, sound, sipua.New(sipua.Options{Log: a.Log, Sound: sound}))
}

const mailApprovalTTL = 24 * time.Hour

func (a *App) approveMail(ctx context.Context, r mail.Approval) (string, error) {
	t, err := sendApprovals{a.Surfaces.Inbox}.RequestApproval(ctx, inbox.ApprovalRequest{
		Asker: mail.ApprovalAsker, Ref: r.Ref, Sender: r.Sender, SenderKey: "mail:" + r.Sender,
		Title: r.Title, Body: r.Body, Details: r.Details, TTL: mailApprovalTTL, Limit: r.Limit, TaskID: r.Task,
	})
	return t.ID, err
}

var errMailImage = errors.New("app: the image could not be loaded")

type mailImages struct{ c *fetch.Client }

func newMailImages() mailImages {
	return mailImages{c: fetch.New(func(context.Context) fetch.Policy {
		return fetch.Policy{Allow: []string{"*"}, MaxBytes: mail.MaxImageBytes, Timeout: 15 * time.Second, MaxRedirects: 3}
	})}
}

func (m mailImages) Image(ctx context.Context, url string) ([]byte, error) {
	r, err := m.c.Do(ctx, fetch.Request{URL: url, Headers: map[string]string{"Accept": "image/png,image/jpeg,image/gif,image/webp"}})
	if err != nil {
		return nil, err
	}
	if r.Status != 200 || r.Truncated {
		return nil, errMailImage
	}
	if r.Encoding == "base64" {
		return base64.StdEncoding.DecodeString(r.Body)
	}
	return []byte(r.Body), nil
}

type mailSink struct{ m *mail.Service }

func (s mailSink) Accept(ctx context.Context, rcpt string) bool { return s.m.Accept(ctx, rcpt) }

func (s mailSink) Deliver(ctx context.Context, from string, rcpts []string, raw []byte) error {
	err := s.m.Deliver(ctx, from, rcpts, raw)
	if errors.Is(err, mailparse.ErrMalformed) || errors.Is(err, mailparse.ErrTooLarge) || errors.Is(err, mail.ErrHookUnknown) {
		return smtpin.ErrRejected
	}
	return err
}

func (a *App) wireMailListener(ctx context.Context) {
	l := smtpin.New(smtpin.Options{Sink: mailSink{a.Surfaces.Mail}, Domain: "popcan", Log: a.Log})
	apply := func(ctx context.Context) {
		if err := l.Listen(a.Settings.Get(ctx, mail.KeySMTPListen)); err != nil {
			a.Log.Warn("smtp listener could not start")
		}
	}
	a.background(ctx, func(ctx context.Context) {
		defer func() { _ = l.Close() }()
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			apply(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	})
}
