package app

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/appposts/desk"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// postRoom is what has to stay free on the disk for more to be kept.
const postRoom = 500 << 20

func (a *App) wireAppPosts(ctx context.Context) {
	a.posts = desk.New(desk.Options{
		Store: a.Store, Apps: postingApps{a}, Inbox: a.Surfaces.Inbox, Zone: a.Settings.Location, Now: time.Now, Log: a.Log,
		Mail: func(app, person string) string {
			_, _, mail := a.serverSide.oneSignIn.Derived(app, oidc.Who{Person: person})
			return mail
		},
		Owner: func(ctx context.Context) string {
			return cmp.Or(strings.TrimSpace(a.Settings.Get(ctx, "server.ownerName")), ownersName)
		},
		Full: func() bool {
			free, err := a.diskFree()
			return err == nil && free < postRoom
		},
	})
	a.Surfaces.Inbox.SetPostsKeeper(a.posts)
	appposts.Register(a.API, a.posts, a.serverAppsOn)
	a.background(ctx, a.posts.Run)
}

// postingApps tells of an app on the server what its messages need.
type postingApps struct{ a *App }

func (p postingApps) App(ctx context.Context, id string) (appposts.App, error) {
	row, err := p.a.Store.Q.ServerAppGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return appposts.App{}, appposts.ErrNoApp
	}
	if err != nil {
		return appposts.App{}, err
	}
	out := appposts.App{
		ID: id, Title: row.Title, Login: row.OwnerLogin, Here: row.Machine == "",
		Pack: slices.ContainsFunc(packApps{p.a}.Apps(ctx), func(x serverapps.PackApp) bool { return x.App.Name == id }),
	}
	m := p.a.serverSide.manager
	at, err := m.Page(ctx, id)
	if errors.Is(err, serverapps.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return appposts.App{}, err
	}
	out.IconPath = at.App.IconPath
	if at.App.Address != "" {
		out.Own = append(out.Own, at.App.Address)
	}
	for _, x := range at.App.Pages {
		if to, ok := p.a.serverSide.names.Address(ctx, spec.PageKey(id, x.Service)); ok && !slices.Contains(out.Own, to) {
			out.Own = append(out.Own, to)
		}
	}
	if login, joined, err := m.LoginAt(ctx, id, appposts.Owner, "", false); err == nil && joined {
		out.Login = login
	}
	return out, nil
}

func (p postingApps) Setup(context.Context, string) (string, error) { return "", appposts.ErrNotBuilt }

func (p postingApps) Try(context.Context, string) (string, error) { return "", appposts.ErrNotBuilt }

