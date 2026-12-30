package app

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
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
	own := a.Surfaces.Own
	if own == nil {
		return doctor.Result{}
	}
	kept, err := a.plannedApps(ctx, own.Shared)
	if err != nil {
		return doctor.Result{}
	}
	return neverBackedUp(own.Missing(ctx, kept))
}

func (a *App) plannedApps(ctx context.Context, shared func(context.Context) ([]string, error)) (map[string]time.Time, error) {
	if !a.serverAppsOn(ctx) {
		return map[string]time.Time{}, nil
	}
	all, err := a.Store.Q.ServerAppList(ctx)
	if err != nil {
		return nil, err
	}
	names, err := shared(ctx)
	kept := keptApps(all)
	for _, n := range names {
		kept[n] = time.Time{}
	}
	return kept, err
}

// DoctorBackups is noBackupCheck for the command line, which runs beside the server.
func DoctorBackups(ctx context.Context, cfg config.Config, now func() time.Time) (doctor.Result, error) {
	if _, err := os.Stat(cfg.DatabasePath()); errors.Is(err, fs.ErrNotExist) || mainOnly(cfg) != nil {
		return doctor.Result{}, nil
	}
	st, err := store.Open(ctx, cfg.DatabasePath())
	if err != nil {
		return doctor.Result{}, err
	}
	defer func() { _ = st.Close() }()
	a := &App{Config: cfg, Store: st, Settings: settings.New(st.Q, now, settings.Builtin)}
	kept, err := a.plannedApps(ctx, func(ctx context.Context) ([]string, error) { return backup.SharedAt(ctx, st.Q) })
	if err != nil {
		return doctor.Result{}, err
	}
	return neverBackedUp(backup.MissingAt(ctx, st.Q, cfg.DataDir, now, kept, a.appWish)), nil
}

func keptApps(all []db.ServerApp) map[string]time.Time {
	out := map[string]time.Time{}
	for _, x := range all {
		if x.Plan != "" && x.State != string(serverapps.Removed) {
			out[x.ID] = time.Unix(x.CreatedAt, 0)
		}
	}
	return out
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
			x = copiedName(x)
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

func copiedName(app string) string {
	if _, shared := spec.SharedIn(app); shared {
		return "the shared folders"
	}
	if _, away := spec.AwayIn(app); away {
		return "an app that was put away"
	}
	if spec.IsBucket(app) {
		return "the files of an app"
	}
	return app
}

func copiesBehind(apps []string, err error) doctor.Result {
	if err != nil || len(apps) == 0 {
		return doctor.Result{}
	}
	for i, x := range apps {
		apps[i] = copiedName(x)
	}
	return doctor.Result{ID: "app-copies", Status: doctor.Warn, Detail: "the newest copy of these is not in every place yet: " + strings.Join(apps, ", ") + "; see in Backups what is wrong with the place"}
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
