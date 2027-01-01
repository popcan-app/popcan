package app

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/devicekeys"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

// serverSide is server apps, the people the owner invites and the door. Tests put their own in before Build.
type serverSide struct {
	manager *serverapps.Manager
	apps    serverapps.Service
	// ready is apps for agents, whose work begins before all is wired.
	ready  atomic.Pointer[serverapps.Service]
	people people.Service
	door   appdoor.Service
	keys   *devicekeys.Keys
	names  *appdoor.Stored
	// oneSignIn is what the door, the apps and the manager ask. A test may put its own in.
	oneSignIn oidc.Service
	// posts takes the messages and mails of the apps.
	posts postWays
	// ground is what the three stand on, this machine's engine when it is nil.
	ground *serverAppGround
	engine *appsEngine
	// closeStreams ends the open event streams of the apps.
	closeStreams func()
	// retry is againEvery in a test that does not wait for it.
	retry time.Duration
	// comes says that more is known of the apps another server left.
	comes chan struct{}
}

func (a *App) wireServerSide(ctx context.Context) {
	s := &a.serverSide
	if s.ground == nil {
		s.engine = newAppsEngine(a)
		a.Settings.Subscribe(func(key, value string) {
			switch {
			case key == calls.KeyPublic:
				s.engine.addressed(context.WithoutCancel(ctx))
			case key == serverapps.Setting && value == "true":
				s.engine.coming()
			}
		})
		s.ground = &serverAppGround{
			runtimes: s.engine, digests: serverapps.NewRegistry(), room: s.engine.room, disk: s.engine.disk, dialer: s.engine, again: s.engine.again,
		}
	}
	a.makeObjects(*s.ground)
	if s.oneSignIn == nil {
		p := a.newOneSignIn()
		a.closers = append(a.closers, p.Close)
		s.oneSignIn = p
	}
	a.openPostWays()
	if in := a.inwards(); s.engine != nil && len(in) > 0 {
		s.engine.inward = in
	}
	if s.ground.files == nil {
		s.ground.files = serverFiles{a.Agents.Skills}
	}
	s.keys = a.newDeviceKeys()
	door := a.newDoor(s.ground.dialer)
	s.door = door
	a.makePosts()
	manager := a.newServerApps(ctx, *s.ground)
	s.closeStreams, s.manager = manager.CloseStreams, manager
	if a.machines.service != nil {
		a.machines.service.UsedBy(manager)
	}
	if s.apps == nil {
		s.apps = manager
	}
	s.ready.Store(&s.apps)
	if a.Agents.Skills != nil {
		a.Agents.Skills.SetServerApps(serverWorkspace{a: a, files: s.ground.files, apps: s.apps})
	}
	if s.people == nil {
		s.people = a.newPeople(serverAppPages{manager, door}, func(context.Context) { door.Recheck() })
	}
	serverapps.Register(a.API, s.apps, a.serverAppsOn, a.recentOwner)
	people.Register(a.API, s.people, a.serverAppsOn, a.recentOwner)
	appdoor.Register(a.API, s.door, a.serverAppsOn)
	devicekeys.Register(a.API, s.keys, a.serverAppsOn, a.recentForKeys())
	reach.RegisterApps(a.API, a.serverAppsOn, a.appsNow)
	a.wireObjects()
	a.API.SetMembers(s.people)
}

// inwards are all the ways apps have to Popcan.
func (a *App) inwards() objects.Inwards {
	out := objects.Inwards{}
	maps.Copy(out, a.objects.inward)
	if s := a.serverSide.oneSignIn; s != nil {
		out[spec.WaySignIn] = s
	}
	a.serverSide.posts.inwards(out)
	return out
}

// serveServerSide does what only a server that runs does: the port for pages and the engine of the apps.
func (a *App) serveServerSide(ctx context.Context) {
	a.background(ctx, func(ctx context.Context) { a.whileServerApps(ctx, a.openAppsPort) })
	a.background(ctx, func(ctx context.Context) { a.whileServerApps(ctx, a.openPortsOfApps) })
	if a.objects.built {
		a.background(ctx, func(ctx context.Context) { a.whileServerApps(ctx, a.objects.run) })
	}
	if e := a.serverSide.engine; e != nil {
		a.background(ctx, e.run)
		if door := a.machines.door; door != nil {
			a.background(ctx, func(ctx context.Context) {
				defer context.AfterFunc(ctx, func() { _ = e.way.Close() })()
				_ = door.Serve(e.way)
			})
		}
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

const serverAppApply = "install or change"

func serverAppStep(does, app string) string { return does + " the server app “" + app + "”" }

func serverAppWords(does, body string) func(a *App, ctx context.Context, c stepCall) (stepText, error) {
	return func(a *App, ctx context.Context, c stepCall) (stepText, error) {
		app, err := a.Store.Q.ServerAppGet(ctx, cmp.Or(c.at("server-apps"), c.arg("app")))
		if err != nil {
			return stepText{}, agentpolicy.ErrNothing
		}
		return about(serverAppStep(does, app.ID), false, append([]string{body}, a.serverAppPlan(ctx, app.ID, c)...)...), nil
	}
}

// serverAppPlan names what a plan would run and what it wants.
func (a *App) serverAppPlan(ctx context.Context, app string, c stepCall) []string {
	var in serverapps.ServerAppApply
	_ = json.Unmarshal(c.body, &in)
	row, err := a.Store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: app, Hash: cmp.Or(in.Plan, c.arg("plan"))})
	if err != nil {
		return nil
	}
	p, err := spec.Decode([]byte(row.Plan))
	if err != nil {
		return nil
	}
	names := []string{}
	for _, s := range p.Services {
		i := s.Image
		i.Digest = ""
		if name := textcap.Quote(i.String(), maxNamed); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	wants := []string{}
	for _, w := range p.Wishes() {
		if s := serverAppWish(w); !slices.Contains(wants, s) {
			wants = append(wants, s)
		}
	}
	out := []string{"Images: " + strings.Join(few(names), ", ")}
	if len(wants) > 0 {
		out = append(out, "It wants: "+strings.Join(few(wants), ", "))
	}
	return out
}

func few(names []string) []string {
	if more := len(names) - 5; more > 0 {
		return append(names[:5], strconv.Itoa(more)+" more")
	}
	return names
}

func serverAppWish(w spec.Wish) string {
	name := textcap.Quote(w.Subject, maxNamed)
	does := map[bool]string{true: "to change", false: "to read"}[w.Write]
	switch w.Code {
	case spec.SharedFolder:
		return does + " the shared folder " + name
	case spec.AllShared:
		return does + " all shared folders"
	case spec.OtherApp:
		return "a connection to " + name
	case spec.OutsideOpen:
		return "to be open to the internet"
	case spec.AppSignIn:
		return "its own sign-in in place of Popcan's"
	case spec.OpenPath:
		return name + " without a sign-in"
	case spec.OwnBucket:
		return "a bucket for its files: " + name
	}
	return string(w.Code)
}
