package app

import (
	"context"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/views"
	"github.com/popcan-app/popcan/internal/wallet"
)

// wireViews keeps what skills draw from their databases fresh (DECISIONS 149). Pages read only what is stored.
func (a *App) wireViews(ctx context.Context) {
	ag, w := &a.Agents, a.Surfaces.Wallet
	ag.Views = views.New(views.Deps{
		Q: a.Store.Q, Skills: ag.Skills, Data: ag.Data, Widgets: ag.Widgets, Wallet: w, Now: time.Now, Log: a.Log, Hide: a.hide,
	})
	views.Register(a.API, ag.Views)
	if w != nil {
		w.SetTables(func(ctx context.Context) func(owner, key string) *wallet.WalletTable {
			all, err := ag.Views.Tables(ctx)
			return func(owner, key string) *wallet.WalletTable {
				slug, _ := strings.CutPrefix(owner, "skill:")
				t, ok := all[slug][key]
				if err != nil || !ok {
					return nil
				}
				return &wallet.WalletTable{Skill: slug, View: t.View, Item: key, Title: t.Title}
			}
		})
	}
	ag.Data.OnChange(ag.Views.DataChanged)
	ag.Skills.OnCode(ag.Views.Touch)
	ag.Skills.OnState(func(_ context.Context, c skills.StateChange) { ag.Views.Touch(c.Slug) })
	ag.Skills.OnDelete(skills.DeleteHook{Delete: ag.Views.Forget})
	ag.Views.TouchAll()
	a.background(ctx, ag.Views.Run)
}
