package app

import (
	"cmp"
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"

	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/service"
	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/textcap"
)

// serverAppGround is what server apps stand on. room may be nil, and copier for the backups of Popcan.
type serverAppGround struct {
	runtimes serverapps.Runtimes
	digests  serverapps.Digests
	files    serverapps.Files
	room     func(ctx context.Context, machine string) serverapps.ServerAppRoom
	// disk is what is free on the disk of the apps and how large it is, 0 when nobody knows.
	disk   func(ctx context.Context, machine string) (free, total int64)
	dialer appdoor.Dialer
	again  func(ctx context.Context, machine string) error
	copier serverapps.Copier
}

func (g serverAppGround) copies(own serverapps.Copier) serverapps.Copier {
	if g.copier != nil {
		return g.copier
	}
	return own
}

func (g serverAppGround) dial() func(ctx context.Context, app, service string, port int) (net.Conn, error) {
	if g.dialer == nil {
		return nil
	}
	return g.dialer.Dial
}

func (a *App) newServerApps(ctx context.Context, g serverAppGround) *serverapps.Manager {
	var m *serverapps.Manager
	shop := a.shopSide()
	o := serverapps.Options{
		Returns: func(ctx context.Context, app string) error {
			if a.Surfaces.Own == nil {
				return machines.ErrStore
			}
			// One that settles comes with the clock.
			if err := a.bringApp(ctx, a.Surfaces.Own, m, app); !errors.Is(err, service.ErrSettles) {
				return err
			}
			return nil
		},
		Store: a.Store, Runtimes: g.runtimes, Digests: g.digests, Files: g.files, Room: g.room,
		Address: func(ctx context.Context, app string) string {
			at, _ := a.theDoor().AddressOf(ctx, app)
			return at
		},
		Dial:   g.dial(),
		Memory: func(context.Context) int64 { return int64(hostProbe.Host().MemMiB) << 20 },
		Opens:  a.appOpens, Secure: a.appsSecure, Packs: packApps{a}, Shelf: a.appShelf(), Chats: a.setupChats(),
		Machines: a.appMachines, Ready: a.farReady,
		Secrets: stash.New(a.Surfaces.Stash), Shown: stash.NewShown(a.Surfaces.Stash),
		On:   a.serverAppsOn,
		Zone: func(ctx context.Context) string { return a.Settings.Get(ctx, "server.timeZone") },
		Hide: a.hideText, Tell: a.tellServerApp, Decided: a.serverAppDecided, Held: a.serverAppHeld, Waits: a.serverAppWaits, Empty: a.serverAppEmpty, Now: time.Now, Log: a.Log,
		Agreed: shop.agreed, Picture: shop.picture,
		Copier: g.copies(a.appCopier()), Tags: a.appTags(), Carry: a.carrier(), LineSpeed: a.lineSpeed, EngineAgain: g.again, OneSignIn: a.serverSide.oneSignIn,
	}
	if d := a.objects.desk; d != nil {
		o.Storage, o.Offers, o.Buckets, o.Keeper = d.ForApps(), d.Offers, d, a.objects.care
	}
	m = serverapps.New(o)
	return m
}

func (a *App) startServerApps(ctx context.Context, m *serverapps.Manager) {
	a.background(ctx, m.Run)
	if a.Surfaces.Own != nil {
		a.background(ctx, func(ctx context.Context) { a.planCopies(ctx, m) })
	}
}

func (a *App) appShelf() *shelf.Shelf {
	s, err := shelf.Embedded()
	if err != nil {
		a.Log.Error("the public list of server apps cannot be read", "error", err)
	}
	return s
}

func (a *App) serverAppHeld(ctx context.Context, app string) bool {
	return a.machines.service != nil && a.machines.service.Held(ctx, thingOfApp, app)
}

func (a *App) serverAppWaits(ctx context.Context, app string) bool {
	if a.Surfaces.Own == nil {
		return false
	}
	_, waits := a.Surfaces.Own.ArrivingApps(ctx)[app]
	return waits
}

func (a *App) serverAppEmpty(_ context.Context, app string) {
	if a.Surfaces.Own == nil {
		return
	}
	if err := a.Surfaces.Own.AppArrived(app); err != nil {
		a.Log.Warn("a server app the owner started empty may still be brought back", "app", app, "err", err)
	}
}

// serverAppDecided closes what agents still ask about installing or changing an app.
func (a *App) serverAppDecided(ctx context.Context, app string) {
	if s := a.Surfaces.Asks; s != nil {
		end := " wants to " + serverAppStep(serverAppApply, app)
		s.EndAbout(ctx, func(title string) bool { return strings.HasSuffix(title, end) }, "You decided about this app in the panel.")
	}
}

func serverAppPush(kind string) inbox.PushKind {
	switch kind {
	case serverapps.NoticeTrouble, serverapps.NoticeJob, serverapps.NoticeEngine, serverapps.NoticeShared, serverapps.NoticeSignIn:
		return inbox.PushFailure
	case serverapps.NoticeAsks:
		return inbox.PushMessage
	}
	return ""
}

func (a *App) tellServerApp(ctx context.Context, n serverapps.Notice) {
	if n.Machine != "" && n.Kind != serverapps.NoticeEngine {
		// The machines tell this themselves.
		return
	}
	home := ""
	if n.Kind == serverapps.NoticeMoved && a.serverSide.names != nil && a.serverSide.names.Home(ctx).Host != "" {
		home = (&appsHome{a: a}).address(ctx).String()
	}
	title, body := serverAppNotice(n, home)
	if n.Kind == serverapps.NoticeMoved && a.movedHere(ctx) {
		title, body = movedNotice(n, home)
	}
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
	_, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Server apps", SenderKey: key, Title: title, Body: body, Replaces: asks, Push: serverAppPush(n.Kind)})
	if err != nil {
		a.Log.Warn("the owner was not told about a server app", "app", n.App, "err", err)
	}
}

// serverAppRefused is what the panel says on the card.
const serverAppRefused = "Popcan tried this name and password by itself after the installation, and that did not work. Try them yourself: when the app lets you in, all is well. If it does not, restart the app and try once more."

// serverAppNoCopy is what the panel says about a copy that was not made.
const serverAppNoCopy = "No copy was made. The app and its data are as they were. Try again."

// serverAppAddress is the advice the panel gives with the first app.
const serverAppAddress = "To keep the address, open the page of your router on a computer at home, look for the list of devices or for “DHCP”, choose this server and tell the router to always give it the same address."

// serverAppTroubles are the sentences the panel has for the same codes, "other" the one for every other code.
var serverAppTroubles = map[string]string{
	serverapps.CodeLimit:         "The app needed more memory than it may take, so it was ended. Give it more.",
	serverapps.CodeEnded:         "A program of the app ended by itself and is left off. Most likely the fault is in the app, not in anything you did. Try again. If it happens again, remove the app and take another one.",
	serverapps.CodeUnhealthy:     "It started, but its page does not answer. Most likely the fault is in the app, not in anything you did. Try again. If it happens again, remove the app and take another one.",
	serverapps.CodeGone:          "A program of the app is no longer there. Start the app again, and Popcan makes it anew.",
	serverapps.CodeNoData:        "Its data is not on this server. Bring it back from a copy. Popcan does not start it empty by itself.",
	serverapps.CodePlacement:     "The server has another copy of this app than the one Popcan knows. Try again in a few minutes. If it stays so, restart the server.",
	serverapps.CodeOtherPlan:     "The app runs with other settings than the ones Popcan keeps. Restart it, and it runs with those.",
	serverapps.CodeMemory:        "There is not enough memory for it beside your other apps. Stop another app or give this one less.",
	serverapps.CodeUnreadable:    "Popcan cannot read what it kept of the app. Send its file again, or remove the app.",
	serverapps.CodeDisk:          "The server's disk is nearly full. Make room, then try again.",
	serverapps.CodeValue:         "A password of this app is no longer in Stash, and the app does not start without it. Enter it if you still have it. If not, remove the app with its data and install it again.",
	serverapps.CodeLost:          "The server this app was on is gone from Popcan, and its data with it. Bring the app back from a copy, on a server you have.",
	serverapps.CodeElsewhere:     "The app wants something of an app on another server. Shared folders and connections work only between apps on one server. Move one of the two first.",
	serverapps.CodeBefore:        "An app of this name has data on that server already. Delete that first, or choose another server.",
	serverapps.CodeTaken:         "A shared folder of this app has files in it on the other server already. Popcan does not mix the two. Move those files away, or choose another server.",
	serverapps.CodeDiffers:       "What arrived on the other server is not the same as here, so the app stayed where it was. Try again.",
	serverapps.CodeAway:          "The part of the server that runs apps does not answer. Wait a minute and look again. If it stays so, restart the server.",
	serverapps.CodeInterrupted:   "Popcan was restarted in the middle of it. Try again.",
	serverapps.CodeCopy:          "A copy of its data could not be made or read. Try again. If the app stays off, bring back another copy.",
	serverapps.CodeEngine:        "The part of the server that runs apps refuses to start anything. Turn apps off and on, and restart the server if that does not help.",
	serverapps.CodeRegistry:      "The place its programs come from did not answer as it should. Try again later.",
	serverapps.CodeRegistryLimit: "Too many downloads from the place its programs come from. Try again in an hour.",
	serverapps.CodePart:          "The app works, but one of its programs stopped and is left off. If you miss something in the app, restart it.",
	serverapps.CodeAddress:       "The app needs an address of its own before it can start, and there is none yet. Set one up first.",
	serverapps.CodeSecure:        "This app needs a secure address, one that begins with https. Your browser does not let it work at any other. Set one up first.",
	serverapps.CodeBroken:        "This app does not work at the moment. Popcan tests it every night and offers it again once it works. Until then, take another one.",
	serverapps.CodeNotBuilt:      "This version of Popcan cannot do this yet. Nothing was changed.",
	string(serverapps.StepPull):  "The download did not work. Check that the server reaches the internet, then try again.",
	"other":                      "This did not work, and Popcan does not know why. Most likely the fault is in the app, not in anything you did. Try again. If it happens again, remove the app and take another one.",
}

// serverAppSilent names the pages of an app with several that do not answer.
func serverAppSilent(pages []string) string {
	names, do, that := []string{}, " does", "that program"
	for _, x := range pages {
		names = append(names, textcap.Quote(x, 80))
	}
	if len(names) > 1 {
		do, that = " do", "those programs"
	}
	return strings.Join(names, ", ") + do + " not answer. Most likely the fault is in " + that + ", not in anything you did. Restart the app and try again."
}

// serverAppNotice goes with the address of the panel when that is one of the home network.
func serverAppNotice(n serverapps.Notice, home string) (title, body string) {
	name := textcap.Quote(n.Title, 80)
	why := cmp.Or(serverAppTroubles[n.Code], serverAppTroubles["other"])
	if n.Kind == serverapps.NoticeJob && n.Job == serverapps.Copy && n.Code == serverapps.CodeCopy {
		why = serverAppNoCopy
	}
	switch {
	case len(n.Pages) > 0:
		why = serverAppSilent(n.Pages)
	case len(n.Log) > 0:
		lines := []string{}
		for _, l := range n.Log {
			lines = append(lines, textcap.Quote(l, 200))
		}
		why += " The last it wrote:\n" + strings.Join(lines, "\n")
	case n.Log != nil:
		why += " It wrote nothing before."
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
		if n.Refused {
			return "Server app " + name + " is ready, but Popcan’s own try of its sign-in did not work", serverAppRefused
		}
		return "Server app " + name + " is ready", "You find it in Apps, On the server."
	case serverapps.NoticeAwayEnds:
		return "Server app " + name + " is deleted for good soon", "You put it away some time ago. On " + time.Unix(n.Until, 0).UTC().Format("2 January 2006") + " Popcan deletes its copies and passwords. Bring it back or keep it longer if you still want it."
	case serverapps.NoticeSignIn:
		return "Popcan’s sign-in does not work in server app " + name, "Until it does, only you get in, with your password. Open the page of the app in Popcan and try again."
	case serverapps.NoticeShared:
		if n.Job == serverapps.Restore {
			return "The shared folders were not brought back", why + " Files that were there before are still there."
		}
		return "The shared folders were not copied", why + " The files are as they were."
	case serverapps.NoticeMoved:
		names := []string{}
		for _, t := range n.Apps {
			names = append(names, textcap.Quote(t, 80))
		}
		body = "These apps hold it in their settings and were restarted with the new one:\n" + strings.Join(names, ", ")
		if home == "" {
			return "The address of your server apps changed", body
		}
		return "The address of your server is now " + home, "Your router gave this server another address. Save " + home + " again on your devices, and your apps too: the old bookmarks do not open any more. " + serverAppAddress + "\n\n" + body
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
			serverapps.Move: "moved", serverapps.Reclaim: "brought back", serverapps.PutAway: "put away", serverapps.Arrange: "set up",
		}[n.Job]
		body = why
		if n.Back && (n.Job == serverapps.Change || n.Job == serverapps.Update || n.Job == serverapps.Downgrade || n.Job == serverapps.Restore || n.Job == serverapps.Move || n.Job == serverapps.PutAway) {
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

// myApp is an app as a member sees it. One with several pages works while one of them does, as the door has it.
func myApp(a serverapps.ServerApp, works bool) people.MyApp {
	out := people.MyApp{ID: a.ID, Title: a.Title, Icon: a.Icon, Address: a.Address, Works: works && len(a.Pages) == 0}
	for _, x := range a.Pages {
		up := works && x.Up
		out.Works = out.Works || up
		out.Pages = append(out.Pages, people.MyAppPage{Service: x.Service, Title: x.Title, Program: x.Program, Path: x.Path, Up: up})
	}
	return out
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
		out = append(out, myApp(p.App, p.App.Address != "" && !p.Away && s.door.Works(ctx, id)))
	}
	return out, nil
}
