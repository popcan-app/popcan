package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/textcap"
)

// serverAppGround is what server apps stand on. room may be nil.
type serverAppGround struct {
	runtimes serverapps.Runtimes
	digests  serverapps.Digests
	files    serverapps.Files
	room     func(ctx context.Context, machine string) serverapps.ServerAppRoom
	dialer   appdoor.Dialer
	again    func(ctx context.Context, machine string) error
}

func (a *App) startServerApps(ctx context.Context, g serverAppGround) *serverapps.Manager {
	m := serverapps.New(serverapps.Options{
		Store: a.Store, Runtimes: g.runtimes, Digests: g.digests, Files: g.files, Room: g.room,
		Address: func(ctx context.Context, app string) string {
			at, _ := a.theDoor().AddressOf(ctx, app)
			return at
		},
		Opens: a.appOpens, Secure: a.appsSecure, Shelf: a.appShelf(),
		Machines: a.appMachines,
		Secrets:  stash.New(a.Surfaces.Stash), Shown: stash.NewShown(a.Surfaces.Stash),
		On:   a.serverAppsOn,
		Zone: func(ctx context.Context) string { return a.Settings.Get(ctx, "server.timeZone") },
		Hide: a.hideText, Tell: a.tellServerApp, Decided: a.serverAppDecided, Held: a.serverAppHeld, Now: time.Now, Log: a.Log,
		Copier: a.appCopier(), Tags: a.appTags(), Carry: a.carrier(), LineSpeed: a.lineSpeed, EngineAgain: g.again,
	})
	a.background(ctx, m.Run)
	if a.Surfaces.Own != nil {
		a.background(ctx, func(ctx context.Context) { a.planCopies(ctx, m) })
	}
	return m
}

func (a *App) appShelf() *shelf.Shelf {
	s, err := shelf.Embedded()
	if err != nil {
		a.Log.Error("the checked apps cannot be read", "error", err)
	}
	return s
}

func (a *App) serverAppHeld(ctx context.Context, app string) bool {
	return a.machines.service != nil && a.machines.service.Held(ctx, thingOfApp, app)
}

// serverAppDecided closes what agents still ask about installing or changing an app.
func (a *App) serverAppDecided(ctx context.Context, app string) {
	if s := a.Surfaces.Asks; s != nil {
		end := " wants to " + serverAppStep(serverAppApply, app)
		s.EndAbout(ctx, func(title string) bool { return strings.HasSuffix(title, end) }, "You decided about this app in the panel.")
	}
}

func (a *App) tellServerApp(ctx context.Context, n serverapps.Notice) {
	if n.Machine != "" && n.Kind != serverapps.NoticeEngine {
		// The machines tell this themselves.
		return
	}
	title, body := serverAppNotice(n)
	if title == "" {
		return
	}
	key := "server-apps"
	if n.App != "" {
		key += ":" + n.App
	}
	asks := n.Kind == serverapps.NoticeAsks
	if asks {
		key += ":asks"
	}
	_, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Server apps", SenderKey: key, Title: title, Body: body, Replaces: asks})
	if err != nil {
		a.Log.Warn("the owner was not told about a server app", "app", n.App, "err", err)
	}
}

var serverAppTroubles = map[string]string{
	serverapps.CodeLimit:         "A part of it reached its memory limit and was ended. Give it a larger limit in its file, or look at its log.",
	serverapps.CodeEnded:         "A part of it stopped by itself and is left off.",
	serverapps.CodeUnhealthy:     "It runs but does not answer its own check. Its log may say why.",
	serverapps.CodeGone:          "It should run, and its machine no longer has it. Start it again.",
	serverapps.CodePlacement:     "Its machine has another copy of it than Popcan knows about.",
	serverapps.CodeOtherPlan:     "It runs with other settings than Popcan knows about. Restart it.",
	serverapps.CodeMemory:        "There is not enough memory for it beside the other apps.",
	serverapps.CodeUnreadable:    "Popcan cannot read what it kept of it. Send its file again, or remove it.",
	serverapps.CodeDisk:          "The disk is nearly full. Make room, then start it again.",
	serverapps.CodeValue:         "One of its passwords is missing in Stash.",
	serverapps.CodeLost:          "The server it was on does not belong to Popcan any more. Go back to the server it was on before, if that is offered, put its last copy back on another server, or remove the app and install it again.",
	serverapps.CodeElsewhere:     "It wants to use an app or a shared folder on another server. Both have to be on the same one.",
	serverapps.CodeBefore:        "That server still has data of an app with this name.",
	serverapps.CodeTaken:         "A shared folder of it has something in it on the other server already.",
	serverapps.CodeDiffers:       "The copy on the other server was not the same as the app here.",
	serverapps.CodeAway:          "Its machine did not answer for too long.",
	serverapps.CodeInterrupted:   "The server stopped while it began. Try again.",
	serverapps.CodeCopy:          "The copy could not be made or read. Look at its copies and at the places of your backups. If the app stays off, restore a copy or update it.",
	serverapps.CodeEngine:        "The engine for server apps refuses to start anything. Turn server apps off and on in Settings, or restart the server.",
	serverapps.CodeRegistry:      "The place its images come from did not answer as it should. Try again later.",
	serverapps.CodeRegistryLimit: "Too many downloads from the place its images come from. Try again in an hour.",
	serverapps.CodePart:          "Its page works, and another part of it stopped and is left off.",
	serverapps.CodeAddress:       "It needs an address of its own to start, and apps have none yet. Look at Settings, Address.",
	serverapps.CodeSecure:        "It needs a secure address. Set one up in Settings, Address.",
	serverapps.CodeBroken:        "Popcan's last test of this app failed, so it is neither installed nor updated until that is mended.",
	string(serverapps.StepPull):  "Its images were not downloaded. Try again later.",
}

func serverAppNotice(n serverapps.Notice) (title, body string) {
	name := textcap.Quote(n.Title, 80)
	why := serverAppTroubles[n.Code]
	switch {
	case len(n.Log) > 0:
		lines := []string{}
		for _, l := range n.Log {
			lines = append(lines, textcap.Quote(l, 200))
		}
		why += " The last it wrote:\n" + strings.Join(lines, "\n")
	case n.Log != nil:
		why += " It wrote nothing before."
	case n.Code == serverapps.CodeEnded:
		why += " Its log may say why."
	}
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
	case serverapps.NoticeEngine:
		return "Server apps cannot start", serverAppTroubles[serverapps.CodeEngine]
	case serverapps.NoticeReady:
		return "Server app " + name + " is ready", "You find it in Apps, On the server."
	case serverapps.NoticeMoved:
		names := []string{}
		for _, t := range n.Apps {
			names = append(names, textcap.Quote(t, 80))
		}
		return "The address of your server apps changed", "These apps hold it in their settings and were restarted with the new one:\n" + strings.Join(names, ", ")
	case serverapps.NoticeTrouble:
		if n.Code != serverapps.CodeMemory {
			return "Server app " + name + " needs a look", why
		}
		if len(n.Apps) == 0 {
			return "Server app " + name + " waits for memory", why + " It starts by itself once there is."
		}
		names := []string{}
		for _, t := range n.Apps {
			names = append(names, textcap.Quote(t, 80))
		}
		return strconv.Itoa(len(names)) + " server apps wait for memory", "There is not enough memory for them beside the other apps. Each starts by itself once there is.\n" + strings.Join(names, ", ")
	case serverapps.NoticeJob:
		did := map[serverapps.JobKind]string{
			serverapps.Install: "installed", serverapps.Change: "changed", serverapps.Start: "started",
			serverapps.Stop: "stopped", serverapps.Restart: "restarted", serverapps.Remove: "removed", serverapps.Copy: "copied", serverapps.Restore: "restored",
			serverapps.Update: "updated", serverapps.Downgrade: "brought back to the version before",
			serverapps.Move: "moved", serverapps.Reclaim: "brought back",
		}[n.Job]
		body = why
		if n.Back && (n.Job == serverapps.Change || n.Job == serverapps.Update || n.Job == serverapps.Downgrade || n.Job == serverapps.Restore || n.Job == serverapps.Move) {
			body = textcap.Clean("It is again as it was before. "+body, 2000)
		}
		return "Server app " + name + " was not " + did, body
	}
	return "", ""
}

// serverAppPages is what the people have to know of the apps.
type serverAppPages struct {
	apps *serverapps.Manager
	door *appdoor.Door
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
			Works: p.App.Address != "" && !p.Away && s.door.Works(ctx, id),
		})
	}
	return out, nil
}
