package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/serverapps"
)

// serverSide is server apps, the people the owner invites and the door. One that is nil is off, whatever the setting says.
type serverSide struct {
	apps   serverapps.Service
	people people.Service
	door   appdoor.Service
}

func (a *App) wireServerSide() {
	on := func(ctx context.Context) bool { return a.Settings.Get(ctx, serverapps.Setting) == "true" }
	serverapps.Register(a.API, a.serverSide.apps, on, a.recentOwner)
	people.Register(a.API, a.serverSide.people, on, a.recentOwner)
	appdoor.Register(a.API, a.serverSide.door, on)
	if a.serverSide.people != nil {
		a.API.SetMembers(a.serverSide.people)
	}
}

func serverAppWords(does, body string) func(a *App, ctx context.Context, c stepCall) (stepText, error) {
	return func(a *App, ctx context.Context, c stepCall) (stepText, error) {
		app, err := a.Store.Q.ServerAppGet(ctx, c.at("server-apps"))
		if err != nil {
			return stepText{}, agentpolicy.ErrNothing
		}
		return about(does+" the server app “"+app.ID+"”", false, body), nil
	}
}
