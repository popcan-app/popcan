package app

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	lateSender   = "system:backups:late"
	sharedSender = "system:backups:shared"
)

// keptThings are what there is to back up. A phone that is off changes nothing, so its backup is not missed.
func (a *App) keptThings(ctx context.Context) (map[string]backup.KeptThing, error) {
	out := map[string]backup.KeptThing{}
	if a.Fleet != nil && !a.Fleet.Off(ctx) {
		r, err := a.Store.Q.GetDevice(ctx, fleet.PhoneID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if r.PeerUid.Valid {
			out[backup.ThingPhone] = backup.KeptThing{}
		}
	}
	if !a.serverAppsOn(ctx) {
		return out, nil
	}
	all, err := a.Store.Q.ServerAppList(ctx)
	if err != nil {
		return nil, err
	}
	kept := keptApps(all)
	for _, x := range all {
		if _, ok := kept[x.ID]; ok {
			out[backup.ThingOfApp(x.ID)] = backup.KeptThing{Name: x.Title}
		}
	}
	buckets, err := a.keptBuckets(ctx, out)
	if err != nil {
		return nil, err
	}
	maps.Copy(out, buckets)
	names, err := a.Surfaces.Own.Shared(ctx)
	if err != nil {
		return nil, err
	}
	servers, err := a.appMachines(ctx)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		machine, _ := spec.SharedIn(n)
		i := slices.IndexFunc(servers, func(x machines.AppMachine) bool { return !x.Main && x.ID == machine })
		switch {
		case machine == "":
			out[backup.ThingOfApp(n)] = backup.KeptThing{}
		case i >= 0:
			out[backup.ThingOfApp(n)] = backup.KeptThing{Name: servers[i].Name}
		}
	}
	return out, nil
}

// tellLate keeps one message about everything that is late. Without again it changes only one that is still open.
func (a *App) tellLate(ctx context.Context, late []backup.LateThing, again bool) error {
	if len(late) == 0 {
		return a.Store.Q.InboxDoneBySender(ctx, db.InboxDoneBySenderParams{DoneAt: time.Now().Unix(), SenderKey: lateSender})
	}
	if !again {
		_, err := a.Store.Q.InboxSenderOpen(ctx, db.InboxSenderOpenParams{Kind: string(inbox.KindInfo), SenderKey: lateSender})
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	title, body := lateWords(late)
	_, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Backups", SenderKey: lateSender, Title: title, Body: body, Replaces: true, Push: inbox.PushFailure})
	return err
}

func lateWords(late []backup.LateThing) (title, body string) {
	lines := make([]string, 0, len(late))
	for _, x := range late {
		name := textcap.Quote(x.Name, 80)
		switch x.Thing {
		case backup.ThingPopcan:
			name = "Popcan"
		case backup.ThingPhone:
			name = "The phone"
		case "shared":
			name = "The shared folders"
			if x.Name != "" {
				name += " on " + textcap.Quote(x.Name, 80)
			}
		}
		when := "no backup yet"
		if x.Last > 0 {
			when = "last backed up on " + time.Unix(x.Last, 0).Format("2 January 2006")
		}
		lines = append(lines, name+": "+when)
	}
	return "Nothing new was backed up for too long", strings.Join(lines, "\n") + "\n\nOpen Backups to see why, or back up there yourself."
}

// tellUnkept names once the shared folders that are in no backup because nobody turned that on.
func (a *App) tellUnkept(ctx context.Context) error {
	all, err := a.Store.Q.ServerAppList(ctx)
	if err != nil {
		return err
	}
	folders := map[string][]string{}
	for _, x := range all {
		if x.Plan == "" || x.State == string(serverapps.Removed) {
			continue
		}
		r, err := a.Store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: x.ID, Hash: x.Plan})
		if err != nil {
			continue
		}
		p, err := spec.Decode([]byte(r.Plan))
		if err != nil {
			continue
		}
		for _, f := range p.Folders {
			if f.Kind == spec.Shared && f.Name != "." {
				thing := spec.SharedOf(x.Machine)
				folders[thing] = append(folders[thing], f.Name)
			}
		}
	}
	return a.Surfaces.Own.Unkept(ctx, folders, func(names []string) error {
		title, body := unkeptWords(names)
		_, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Backups", SenderKey: sharedSender, Title: title, Body: body})
		return err
	})
}

func unkeptWords(names []string) (title, body string) {
	quoted := make([]string, 0, len(names))
	for _, n := range names {
		quoted = append(quoted, textcap.Quote(n, 80))
	}
	return "Shared folders are in no backup", "Nothing backs these up: " + strings.Join(quoted, ", ") + ". They can be large, so Popcan leaves them out until you turn it on: open Apps, On the server, Shared folders."
}
