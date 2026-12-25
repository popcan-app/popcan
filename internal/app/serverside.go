package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run/podman"
)

// serverSide is server apps, the people the owner invites and the door. Tests put their own in before Build.
type serverSide struct {
	apps   serverapps.Service
	people people.Service
	door   appdoor.Service
	// ground is what the three stand on, this machine's engine when it is nil.
	ground *serverAppGround
	engine *appsEngine
	// closeStreams ends the open event streams of the apps.
	closeStreams func()
}

func (a *App) wireServerSide(ctx context.Context) {
	s := &a.serverSide
	if s.ground == nil {
		s.engine = &appsEngine{a: a, events: make(chan podman.Event, 16)}
		s.ground = &serverAppGround{
			runtimes: s.engine, digests: serverapps.NewRegistry(), files: serverapps.StoredFiles{Store: a.Store}, room: s.engine.room, dialer: s.engine,
		}
	}
	door := a.newDoor(s.ground.dialer)
	s.door = door
	manager := a.startServerApps(ctx, *s.ground)
	s.closeStreams = manager.CloseStreams
	if s.apps == nil {
		s.apps = manager
	}
	if s.people == nil {
		s.people = a.newPeople(serverAppPages{manager, door}, func(context.Context) { door.Recheck() })
	}
	serverapps.Register(a.API, s.apps, a.serverAppsOn, a.recentOwner)
	people.Register(a.API, s.people, a.serverAppsOn, a.recentOwner)
	appdoor.Register(a.API, s.door, a.serverAppsOn)
	a.API.SetMembers(s.people)
}

// serveServerSide does what only a server that runs does: the port for pages and the engine of the apps.
func (a *App) serveServerSide(ctx context.Context) {
	a.background(ctx, func(ctx context.Context) { a.whileServerApps(ctx, a.openAppsPort) })
	if e := a.serverSide.engine; e != nil {
		a.background(ctx, e.run)
	}
}

// whileServerApps does work while the part is on, and ends it when it is turned off.
func (a *App) whileServerApps(ctx context.Context, work func(ctx context.Context)) {
	turned := make(chan struct{}, 1)
	a.Settings.Subscribe(func(key, _ string) {
		if key == serverapps.Setting {
			select {
			case turned <- struct{}{}:
			default:
			}
		}
	})
	stop, ended := func() {}, make(chan struct{})
	works := false
	rest := func() {
		if works {
			stop()
			<-ended
			works = false
		}
	}
	defer rest()
	for {
		switch on := a.serverAppsOn(ctx); {
		case ctx.Err() != nil:
			return
		case on && !works:
			at, cancel := context.WithCancel(ctx)
			stop, ended, works = cancel, make(chan struct{}), true
			go func(ended chan struct{}) {
				defer close(ended)
				work(at)
			}(ended)
		case !on:
			rest()
		}
		select {
		case <-ctx.Done():
			return
		case <-turned:
		}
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
