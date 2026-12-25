package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/models"
	"github.com/popcan-app/popcan/internal/signin"
)

func (a *App) wireModels(now func() time.Time) {
	ag := &a.Agents
	ag.Models = models.New(models.Deps{
		Q: a.Store.Q, Usage: ag.Usage, Now: now,
		Consent: func(ctx context.Context) bool { return a.Settings.Bool(ctx, "models.consent") },
		Budget:  func(ctx context.Context) int64 { return int64(a.Settings.Int(ctx, "agent.dailyTokenBudget")) },
		Hide:    a.hideText,
	})
	models.Register(a.API, ag.Models)
}

// hideText also hides a text that is nothing but a secret, however short.
func (a *App) hideText(s string) string {
	if a.Surfaces.Secrets.Exactly(s) {
		return signin.Hidden
	}
	return a.Surfaces.Secrets.Text(s)
}

// hideWritten is hideText for what the agent writes, which more says is not finished.
func (a *App) hideWritten(s string, more bool) string {
	if more {
		return a.Surfaces.Secrets.Start(s)
	}
	return a.hideText(s)
}
