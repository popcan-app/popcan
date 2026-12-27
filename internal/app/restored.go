package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/textcap"
)

// tellRestored says once, at the first start after a restore, what does not come back by itself. It asks no switch: a restore
// turns off what the owner would look at.
func (a *App) tellRestored(ctx context.Context) {
	if !a.restored || a.Surfaces.Own == nil {
		return
	}
	all, err := a.Surfaces.Own.Places(ctx)
	if err != nil {
		a.Log.Warn("the places of the restored server are not known", "error", err)
	}
	rows, err := a.Store.Q.ServerAppList(ctx)
	if err != nil {
		a.Log.Warn("the apps of the restored server are not known", "error", err)
	}
	var apps []string
	for _, r := range rows {
		if r.Machine == "" && r.Plan != "" && serverapps.State(r.State) != serverapps.Removed {
			apps = append(apps, r.Title)
		}
	}
	phone := a.Surfaces.Own.Coming()
	if d, err := a.Store.Q.GetDevice(ctx, fleet.PhoneID); err == nil {
		phone = phone || d.DataID != ""
	}
	joined, err := a.joinedMachines(ctx)
	body := restoredWords(all.Suggested, apps, phone, err == nil && joined && a.machinesOn(ctx))
	if body == "" {
		return
	}
	if _, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Backups", SenderKey: "system:restored", Title: "Popcan is back, a few things wait for you", Body: body}); err != nil {
		a.Log.Warn("what waits after the restore was not said", "error", err)
	}
}

func restoredWords(stores []backup.BackupPlace, apps []string, phone, others bool) string {
	var lines []string
	if others {
		lines = append(lines, "Your other servers: open Settings, Servers and take them over. The apps and the phone wait for that.")
	}
	if len(stores) > 0 {
		names := make([]string, 0, len(stores))
		for _, p := range stores {
			names = append(names, textcap.Quote(p.Name, 80))
		}
		lines = append(lines, fmt.Sprintf("Your backups: Popcan does not use %s yet. If the old server is off for good, open Backups and go on there. What is only there comes back after that.", strings.Join(names, ", ")))
	}
	if len(apps) > 0 {
		names := make([]string, 0, len(apps))
		for _, n := range apps {
			names = append(names, textcap.Quote(n, 80))
		}
		lines = append(lines, fmt.Sprintf("Your apps: %s. Press \"Bring back all apps\" over the list of server apps. It shows up once a place with their copies is used.", strings.Join(names, ", ")))
	}
	if phone {
		lines = append(lines, "Your phone: it stays off until you start it on its page.")
	}
	return strings.Join(lines, "\n")
}
