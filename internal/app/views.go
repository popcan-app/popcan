package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/views"
	"github.com/popcan-app/popcan/internal/wallet"
	"github.com/popcan-app/popcan/internal/weather"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

// wireViews keeps what skills draw from their databases fresh (DECISIONS 149, 154). The panel reads only what is stored.
func (a *App) wireViews(ctx context.Context) {
	ag, w := &a.Agents, a.Surfaces.Wallet
	ag.Weather = weather.New(weather.Deps{
		Q: a.Store.Q, Zone: a.Settings.Location, Now: time.Now, Log: a.Log,
		Place: func(ctx context.Context) weather.Place {
			return weather.Place{Name: a.Settings.Get(ctx, "weather.place"), At: a.Settings.Get(ctx, "weather.at")}
		},
		Wanted: func() bool { return ag.Views.WantsWeather() },
	})
	a.wireSources(ctx)
	ag.Views = views.New(views.Deps{
		Q: a.Store.Q, Tx: a.Store.Tx, Skills: ag.Skills, Data: ag.Data, Widgets: ag.Widgets, Wallet: w, Now: time.Now, Log: a.Log, Hide: a.hide,
		Zone: a.Settings.Location, Weather: ag.Weather.Version, Changed: ag.Widgets.Ring, Lanes: a.Capacity.Views(), Sources: ag.Sources.Version,
		Assets: func(ctx context.Context, id string) bool {
			_, err := ag.Assets.Get(ctx, id)
			return err == nil
		},
	})
	views.Register(a.API, ag.Views)
	ag.Skills.SetLocation(a.Settings.Location)
	ag.Skills.SetWeather(func(ctx context.Context) any {
		if now, ok := ag.Weather.Get(ctx); ok {
			return now
		}
		return nil
	})
	ag.Widgets.SetSeen(ag.Views.SeenWidget)
	ag.Widgets.SetRedraw(ag.Views.Touch)
	ag.Widgets.SetDrawable(ag.Views.Drawable)
	if w != nil {
		w.SetTables(func(ctx context.Context) func(owner, key string) *wallet.WalletTable {
			ag.Views.SeenWallet()
			all, err := ag.Views.Tables(ctx)
			return func(owner, key string) *wallet.WalletTable {
				slug, _ := strings.CutPrefix(owner, "skill:")
				t, ok := all[slug][key]
				if err != nil || !ok {
					return nil
				}
				return &wallet.WalletTable{Skill: slug, View: t.View, Item: key, Title: t.Title, Inline: t.Inline}
			}
		})
	}
	ag.Pages = pages.New(pages.Deps{Q: a.Store.Q, Views: ag.Views, Skills: ag.Skills, Chats: pageChats{a}, Look: ag.Widgets.Look, Hide: a.hide, Now: time.Now, Changed: ag.Widgets.Ring, Pictures: ag.Assets})
	ag.Widgets.SetLinks(func(ctx context.Context, l widgetdef.Link) error {
		sk, err := ag.Skills.Get(ctx, l.Module)
		if err != nil {
			return fmt.Errorf("%w: %s has no page %s", skills.ErrNoPage, l.Module, l.Page)
		}
		_, err = sk.PageLink(l)
		return err
	})
	a.wirePresses(ctx, onPage, ag.Pages)
	pages.Register(a.API, ag.Pages)
	ag.Data.OnChange(ag.Views.DataChanged)
	ag.Skills.OnCode(ag.Views.Touch)
	ag.Skills.OnState(func(_ context.Context, c skills.StateChange) { ag.Views.Touch(c.Slug) })
	ag.Skills.OnDelete(skills.DeleteHook{Delete: ag.Views.Forget})
	ag.Skills.OnDelete(skills.DeleteHook{Delete: ag.Pages.Forget})
	ag.Views.TouchAll()
	a.background(ctx, ag.Views.Run)
	a.background(ctx, ag.Weather.Run)
}

// pageChats opens the owner's own chats: only the owner's session asks from a page.
type pageChats struct{ a *App }

func (p pageChats) Ready(ctx context.Context) error {
	_, _, err := p.a.Agents.Agent.Ready(agent.AsOwner(ctx), "")
	return err
}

func (p pageChats) Start(ctx context.Context, title, text string) (string, error) {
	ctx = agent.AsOwner(ctx)
	c, err := p.a.Agents.Agent.Create(ctx, title, agent.SourceChat, "")
	if err != nil {
		return "", err
	}
	if _, err := p.a.Agents.Agent.Send(ctx, c.ID, text); err != nil {
		_ = p.a.Agents.Agent.Delete(ctx, c.ID)
		return "", err
	}
	return c.ID, nil
}
