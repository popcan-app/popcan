package app

import "github.com/popcan-app/popcan/internal/appposts"

func (a *App) wireAppPosts() {
	appposts.Register(a.API, appposts.Unbuilt{}, a.serverAppsOn)
}
