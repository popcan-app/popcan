package app

import (
	"context"
	"os"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/wallet"
)

type Surfaces struct {
	Inbox  *inbox.Service
	Stash  *vault.Service
	Wallet *wallet.Service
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

	a.Surfaces.Stash = vault.New(a.Store, vault.NewKeyring(vault.KeyPath(a.Config.DataDir)), now, os.Getenv)
	vault.Register(a.API, a.Surfaces.Stash, a.Auth, func(ctx context.Context) time.Duration {
		return time.Duration(a.Settings.Int(ctx, "stash.revealMinutes")) * time.Minute
	}, now)
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) { s.Counts["vault"] = a.Surfaces.Stash.Count(ctx) }))

	a.Surfaces.Wallet = wallet.New(a.Store, now)
	wallet.Register(a.API, a.Surfaces.Wallet)
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) { s.Counts["wallet"] = a.Surfaces.Wallet.NeedsCount(ctx) }))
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
