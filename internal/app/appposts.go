package app

import (
	"cmp"
	"context"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/appposts/desk"
	"github.com/popcan-app/popcan/internal/oidc"
)

// postRoom is what has to stay free on the disk for more to be kept.
const postRoom = 500 << 20

// makePosts is before the apps, which ask it how far their ways are. It asks back only once something is written.
func (a *App) makePosts() {
	a.posts = desk.New(desk.Options{
		Store: a.Store, Apps: postingApps{&a.serverSide}, Inbox: a.Surfaces.Inbox, Zone: a.Settings.Location, Now: time.Now, Log: a.Log,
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
}

func (a *App) wireAppPosts(ctx context.Context) {
	a.Surfaces.Inbox.SetPostsKeeper(a.posts)
	appposts.Register(a.API, a.posts, a.serverAppsOn)
	a.background(ctx, a.posts.Run)
	a.serverSide.posts.keepWith(a.posts)
}

// postingApps are the apps of a manager that is made later.
type postingApps struct{ s *serverSide }

func (p postingApps) App(ctx context.Context, id string) (appposts.App, error) {
	return p.s.manager.Posts().App(ctx, id)
}

func (p postingApps) Setup(ctx context.Context, id string) (string, error) {
	return p.s.manager.Posts().Setup(ctx, id)
}

func (p postingApps) Try(ctx context.Context, id string) (string, error) {
	return p.s.manager.Posts().Try(ctx, id)
}
