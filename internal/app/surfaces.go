package app

import (
	"context"
	"os"
	"time"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/contacts"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/wallet"
)

type Surfaces struct {
	Inbox    *inbox.Service
	Stash    *vault.Service
	Wallet   *wallet.Service
	Backups  *backup.Service
	Admin    *admin.Service
	Contacts *contacts.Service
	Calendar *calendar.Service
}

func (a *App) wireSurfaces(ctx context.Context) error {
	now := time.Now
	a.Surfaces.Inbox = inbox.New(a.Store.Q, now, a.Log)
	inbox.Register(a.API, a.Surfaces.Inbox)
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) {
		c := a.Surfaces.Inbox.Counts(ctx)
		s.Counts["inbox"] = c.Unread
	}))
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Inbox.Run(ctx, 30*time.Second) })

	keyring := vault.NewKeyring(vault.KeyPath(a.Config.DataDir))
	a.Surfaces.Stash = vault.New(a.Store, keyring, now, os.Getenv)
	vault.Register(a.API, a.Surfaces.Stash, a.Auth, func(ctx context.Context) time.Duration {
		return time.Duration(a.Settings.Int(ctx, "stash.revealMinutes")) * time.Minute
	}, now)
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) { s.Counts["vault"] = a.Surfaces.Stash.Count(ctx) }))

	a.Surfaces.Wallet = wallet.New(a.Store, now)
	wallet.Register(a.API, a.Surfaces.Wallet)
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) { s.Counts["wallet"] = a.Surfaces.Wallet.NeedsCount(ctx) }))

	a.Surfaces.Backups = backup.New(a.Store.DB, a.Store.Q, a.Config.DataDir, Version, now)
	if err := a.Surfaces.Backups.Interrupted(ctx); err != nil {
		return err
	}
	a.Surfaces.Backups.OnFailure(func(ctx context.Context, id, code string) {
		_, _ = a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Backups", SenderKey: "system:backups", Title: "A backup failed", Body: "Backup " + id + " failed (" + code + "). Open Backups to try again."})
	})
	backupCfg := backup.Settings{
		Schedule: func(ctx context.Context) string { return a.Settings.Get(ctx, "backups.schedule") },
		Keep:     func(ctx context.Context) int { return a.Settings.Int(ctx, "backups.keep") },
		Window: func(ctx context.Context) time.Duration {
			return time.Duration(a.Settings.Int(ctx, "stash.revealMinutes")) * time.Minute
		},
	}
	backup.Register(a.API, a.Surfaces.Backups, a.Auth, backupCfg)
	a.background(ctx, func(ctx context.Context) {
		a.Surfaces.Backups.Run(ctx, time.Minute, backupCfg.Schedule, backupCfg.Keep)
	})

	a.Surfaces.Admin = admin.New(admin.Options{DB: a.Store.DB, Q: a.Store.Q, DataDir: a.Config.DataDir, Version: Version, Now: now, Probe: doctor.Host(), Secrets: a.Settings.SecretKeys()})
	a.Surfaces.Admin.OnReset(func(ctx context.Context) error {
		a.Settings.Forget()
		if err := keyring.Forget(); err != nil {
			return err
		}
		a.Log.Info("popcan was reset; open the new setup link")
		return a.PrintLink(ctx, os.Stdout, auth.PurposeSetup)
	})
	admin.Register(a.API, a.Surfaces.Admin, a.Auth, backupCfg.Window)
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) { s.Look = a.Settings.Get(ctx, "appearance.look") }))

	a.Surfaces.Contacts = contacts.New(a.Store, now)
	contacts.Register(a.API, a.Surfaces.Contacts)
	a.Surfaces.Calendar = calendar.New(a.Store, now, time.LoadLocation)
	calendar.Register(a.API, a.Surfaces.Calendar)
	return nil
}

func (a *App) background(ctx context.Context, run func(context.Context)) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(ctx)
	}()
	a.closers = append(a.closers, func() error {
		cancel()
		<-done
		return nil
	})
}
