package app

import (
	"context"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/doctor"
)

func (a *App) phoneBackupCheck(ctx context.Context) doctor.Result {
	if a.Surfaces.Own == nil || !a.machinesOn(ctx) {
		return doctor.Result{}
	}
	return onlyOneCopy(a.Surfaces.Own.PhoneOnlyHere(ctx))
}

// onlyOneCopy warns while the phone would be lost with this server although there is a place that would keep it.
func onlyOneCopy(only bool, err error) doctor.Result {
	if err != nil || !only {
		return doctor.Result{}
	}
	return doctor.Result{ID: "phone-backup", Status: doctor.Warn, Detail: "the backups of the phone lie only on this server; choose another place for them in Backups"}
}

// noBackupCheck warns when something that is planned has no backup at all after a day.
func (a *App) noBackupCheck(ctx context.Context) doctor.Result {
	if a.Surfaces.Own == nil {
		return doctor.Result{}
	}
	apps := map[string]time.Time{}
	if a.serverAppsOn(ctx) {
		all, err := a.Store.Q.ServerAppList(ctx)
		if err != nil {
			return doctor.Result{}
		}
		for _, x := range all {
			if x.Plan != "" {
				apps[x.ID] = time.Unix(x.CreatedAt, 0)
			}
		}
	}
	return neverBackedUp(a.Surfaces.Own.Missing(ctx, apps))
}

func neverBackedUp(things []string) doctor.Result {
	if len(things) == 0 {
		return doctor.Result{}
	}
	names := make([]string, 0, len(things))
	for _, x := range things {
		switch x {
		case backup.ThingPopcan:
			x = "Popcan"
		case backup.ThingPhone:
			x = "the phone"
		default:
			_, x, _ = strings.Cut(x, ":")
		}
		names = append(names, x)
	}
	return doctor.Result{ID: "no-backup", Status: doctor.Warn, Detail: "there is no backup yet of " + strings.Join(names, ", ") + "; open Backups to see why, or make one there"}
}

// appCopyCheck warns while the newest copy of an app is not where its plan wants it.
func (a *App) appCopyCheck(ctx context.Context) doctor.Result {
	if a.Surfaces.Own == nil || !a.serverAppsOn(ctx) {
		return doctor.Result{}
	}
	return copiesBehind(a.Surfaces.Own.AppsBehind(ctx))
}

func copiesBehind(apps []string, err error) doctor.Result {
	if err != nil || len(apps) == 0 {
		return doctor.Result{}
	}
	return doctor.Result{ID: "app-copies", Status: doctor.Warn, Detail: "the newest copy of these apps is not in every place yet: " + strings.Join(apps, ", ") + "; see in Backups what is wrong with the place"}
}

func (a *App) phoneCheck(ctx context.Context) doctor.Result {
	if a.Fleet == nil {
		return doctor.Result{}
	}
	f, err := a.Fleet.Fault(ctx)
	if err != nil {
		return doctor.Result{}
	}
	r := doctor.Result{ID: "phone", Status: doctor.Fail, Detail: f.Say()}
	if f.Code == "silent" {
		r.Status = doctor.Warn
	}
	return r
}
