package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/shell"
)

type Surfaces struct {
	Inbox *inbox.Service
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
