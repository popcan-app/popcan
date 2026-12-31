package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/push"
	"github.com/popcan-app/popcan/internal/secrets/stash"
)

func (a *App) wirePush(ctx context.Context) {
	a.Push = push.New(push.Options{
		Q: a.Store.Q, Items: a.Surfaces.Inbox, Secrets: stash.New(a.Surfaces.Stash), Client: a.pushClient, Now: time.Now, Log: a.Log,
	})
	push.Register(a.API, a.Push, a.Auth)
	a.Surfaces.Inbox.OnPush(a.wantsPush, func(ctx context.Context) {
		a.Push.Changed(context.WithoutCancel(ctx), api.RequestFrom(ctx).Session)
	})
	a.background(ctx, a.Push.Run)
}

func (a *App) wantsPush(ctx context.Context, k inbox.PushKind) bool {
	switch k {
	case inbox.PushAppCall:
		return a.Settings.Get(ctx, "notify.apps") != "off"
	case inbox.PushApp:
		return a.Settings.Get(ctx, "notify.apps") == "push"
	case inbox.PushFailure, inbox.PushServers:
		return a.Settings.Get(ctx, "notify.failed") == "push"
	}
	return true
}
