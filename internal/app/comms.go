package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/mailbox/imap"
	"github.com/popcan-app/popcan/internal/mailbox/smtp"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/telnyx"
	"github.com/popcan-app/popcan/internal/telephony/twilio"
	"github.com/popcan-app/popcan/internal/telephony/zadarma"
)

const (
	mailCheckEvery   = 5 * time.Minute
	numbersPollEvery = 2 * time.Minute
)

func (a *App) wireComms(ctx context.Context) {
	sec := stash.New(a.Surfaces.Stash)
	a.Surfaces.Mail = mail.New(mail.Options{
		Store: a.Store, Secrets: sec, Fetcher: imap.New(imap.Options{}), Sender: smtp.New(smtp.Options{}), Now: time.Now, Log: a.Log,
	})
	mail.Register(a.API, a.Surfaces.Mail)
	a.background(ctx, func(ctx context.Context) {
		a.Surfaces.Mail.Run(ctx, time.Minute, func(context.Context) time.Duration { return mailCheckEvery })
	})
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) { s.Counts["mail"] = a.Surfaces.Mail.UnreadCount(ctx) }))

	a.Surfaces.Numbers = numbers.New(numbers.Options{
		Store: a.Store, Secrets: sec, Now: time.Now, Log: a.Log,
		Providers: []telephony.Provider{zadarma.New("", nil), twilio.New("", nil), telnyx.New("", nil)},
	})
	numbers.Register(a.API, a.Surfaces.Numbers, func(ctx context.Context) string { return a.Settings.Get(ctx, "server.origin") })
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Numbers.Run(ctx, numbersPollEvery) })
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) { s.Counts["sip"] = a.Surfaces.Numbers.Unread(ctx) }))
}
