package app

import (
	"context"
	"errors"
	"slices"
	"time"

	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/textcap"
)

// serverAppGround is what server apps stand on and the server has only with an engine for them. room and address may be nil.
type serverAppGround struct {
	runtimes serverapps.Runtimes
	digests  serverapps.Digests
	files    serverapps.Files
	room     func(ctx context.Context, machine string) serverapps.ServerAppRoom
	address  func(ctx context.Context, app string) string
}

func (a *App) startServerApps(ctx context.Context, g serverAppGround) *serverapps.Manager {
	m := serverapps.New(serverapps.Options{
		Store: a.Store, Runtimes: g.runtimes, Digests: g.digests, Files: g.files, Room: g.room, Address: g.address,
		Secrets: stash.New(a.Surfaces.Stash), Shown: stash.NewShown(a.Surfaces.Stash),
		On:   func(ctx context.Context) bool { return a.Settings.Get(ctx, serverapps.Setting) == "true" },
		Zone: func(ctx context.Context) string { return a.Settings.Get(ctx, "server.timeZone") },
		Hide: a.hideText, Tell: a.tellServerApp, Now: time.Now, Log: a.Log,
	})
	a.background(ctx, m.Run)
	return m
}

func (a *App) tellServerApp(ctx context.Context, n serverapps.Notice) {
	title, body := serverAppNotice(n)
	if title == "" {
		return
	}
	key := "server-apps"
	if n.App != "" {
		key += ":" + n.App
	}
	_, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Server apps", SenderKey: key, Title: title, Body: body})
	if err != nil {
		a.Log.Warn("the owner was not told about a server app", "app", n.App, "err", err)
	}
}

var serverAppTroubles = map[string]string{
	serverapps.CodeLimit:        "It reached its memory limit and was ended. Give it a larger limit in its file, or look at its log.",
	serverapps.CodeEnded:        "It stopped by itself and is left off. Its log may say why.",
	serverapps.CodeUnhealthy:    "It runs but does not answer its own check. Its log may say why.",
	serverapps.CodeGone:         "It should run, and its machine no longer has it. Start it again.",
	serverapps.CodePlacement:    "Its machine has another copy of it than Popcan knows about.",
	serverapps.CodeOtherPlan:    "It runs with other settings than Popcan knows about. Restart it.",
	serverapps.CodeMemory:       "There is not enough memory for it beside the other apps.",
	serverapps.CodeDisk:         "There is not enough room on the disk.",
	serverapps.CodeValue:        "One of its passwords is missing in Stash.",
	serverapps.CodeAway:         "Its machine did not answer for too long.",
	serverapps.CodeInterrupted:  "The server stopped while it began. Try again.",
	string(serverapps.StepPull): "Its images were not downloaded. Try again later.",
}

func serverAppNotice(n serverapps.Notice) (title, body string) {
	name := textcap.Quote(n.Title, 80)
	switch n.Kind {
	case serverapps.NoticeAsks:
		who := "An agent"
		if n.By != "" {
			who = textcap.Quote(n.By, 80)
		}
		return who + " asks to install or change the server app " + name, "It wants something that needs your yes. Look at it in the panel."
	case serverapps.NoticeAway:
		return "The machine of your server apps does not answer", "They may still run, but nobody can open them, and Popcan cannot start or stop them."
	case serverapps.NoticeHere:
		return "The machine of your server apps is back", ""
	case serverapps.NoticeTrouble:
		return "Server app " + name + " needs a look", serverAppTroubles[n.Code]
	case serverapps.NoticeJob:
		did := map[serverapps.JobKind]string{
			serverapps.Install: "installed", serverapps.Change: "changed", serverapps.Start: "started",
			serverapps.Stop: "stopped", serverapps.Restart: "restarted", serverapps.Remove: "removed",
		}[n.Job]
		body = serverAppTroubles[n.Code]
		if n.Back && n.Job == serverapps.Change {
			body = textcap.Clean(body+" It is again as it was before.", 1000)
		}
		return "Server app " + name + " was not " + did, body
	}
	return "", ""
}

// serverAppPages is what the door and the people have to know of the apps.
type serverAppPages struct{ apps *serverapps.Manager }

var (
	_ appdoor.Apps = serverAppPages{}
	_ people.Apps  = serverAppPages{}
)

func (s serverAppPages) Page(ctx context.Context, app string) (appdoor.Page, error) {
	p, err := s.apps.Page(ctx, app)
	if errors.Is(err, serverapps.ErrNotFound) || err == nil && p.Web == nil {
		return appdoor.Page{}, appdoor.ErrNoApp
	}
	if err != nil {
		return appdoor.Page{}, err
	}
	return appdoor.Page{App: p.App.ID, Title: p.App.Title, Web: *p.Web, State: pageState(p)}, nil
}

func pageState(p serverapps.PageOf) appdoor.State {
	if p.Away {
		return appdoor.Away
	}
	if j := p.App.Job; j != nil && j.Status == serverapps.JobRunning {
		at := func(steps ...serverapps.Step) bool { return slices.Contains(steps, j.Step) }
		switch {
		case j.Kind == serverapps.Change && at(serverapps.StepStop, serverapps.StepStart, serverapps.StepSwitch):
			return appdoor.Updating
		case j.Kind == serverapps.Start, j.Kind == serverapps.Restart, j.Kind == serverapps.Install && !at(serverapps.StepSweep):
			return appdoor.Starting
		case j.Kind == serverapps.Stop, j.Kind == serverapps.Remove:
			return appdoor.Stopped
		}
	}
	switch p.App.State {
	case serverapps.Running:
		return appdoor.Open
	case serverapps.Failing:
		return appdoor.Failing
	}
	return appdoor.Stopped
}

func (s serverAppPages) ForPeople(ctx context.Context, ids []string) ([]people.MyApp, error) {
	out := []people.MyApp{}
	for _, id := range ids {
		p, err := s.apps.Page(ctx, id)
		if errors.Is(err, serverapps.ErrNotFound) || err == nil && p.Web == nil {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, people.MyApp{
			ID: p.App.ID, Title: p.App.Title, Icon: p.App.Icon, Address: p.App.Address,
			Works: p.App.Address != "" && pageState(p) == appdoor.Open,
		})
	}
	return out, nil
}
