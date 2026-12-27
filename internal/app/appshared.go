package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// usesShared says that a plan of the app has a shared folder.
func (a *App) usesShared(ctx context.Context, app string) bool {
	row, err := a.Store.Q.ServerAppGet(ctx, app)
	if err != nil {
		return false
	}
	r, err := a.Store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: app, Hash: row.Plan})
	if err != nil {
		return false
	}
	p, err := spec.Decode([]byte(r.Plan))
	return err == nil && slices.ContainsFunc(p.Folders, func(f spec.Folder) bool { return f.Kind == spec.Shared })
}

// bringShared puts the shared folders of the lost server here, before the apps that use them, and those of its machines
// that are gone too. Nothing that is there is replaced. It says whether these apps have to wait: a copy that failed holds
// them up no longer, and stays in the list for the owner.
func (a *App) bringShared(ctx context.Context, own lostStore, m appBringer, left map[string]string, tried map[string]time.Time) (waits bool) {
	for name, id := range left {
		machine, ok := spec.SharedIn(name)
		if !ok {
			continue
		}
		if machine != "" {
			switch _, err := a.Store.Q.MachineGet(ctx, machine); {
			case err == nil:
				// It still has them, unless the owner removes it.
				continue
			case !errors.Is(err, sql.ErrNoRows):
				waits = true
				continue
			}
		}
		status, err := m.SharedBack(ctx, "", id)
		switch {
		case err != nil, status == serverapps.JobRunning:
			waits = true
			continue
		case status == serverapps.JobDone:
			if err := own.AppArrived(name); err != nil {
				a.Log.Warn("shared folders may be brought back twice", "err", err)
			}
			continue
		case status == serverapps.JobFailed:
			if at, rests := tried[name]; !rests || time.Since(at) < copyAgain {
				if !rests {
					tried[name] = time.Now()
				}
				continue
			}
		}
		_, err = m.RestoreShared(ctx, serverapps.ServerSharedRestore{Copy: id, From: machine, How: serverapps.SharedFill}, serverapps.By{Key: "owner", Owner: true})
		if tried[name] = time.Now(); err != nil && !passes(err) {
			a.Log.Warn("the shared folders of the lost server are not brought back yet", "err", err)
			continue
		}
		waits = true
	}
	return waits
}

// sharedFirst says that the app has to wait for the shared folders it uses, and orders them.
func (a *App) sharedFirst(ctx context.Context, own lostStore, m appBringer, app string) bool {
	left := own.ArrivingApps(ctx)
	for name := range left {
		if _, shared := spec.SharedIn(name); shared {
			return a.usesShared(ctx, app) && a.bringShared(ctx, own, m, left, map[string]time.Time{})
		}
	}
	return false
}

// planSharedOnce orders the copies of shared folders the owner turned on.
func (a *App) planSharedOnce(ctx context.Context, m *serverapps.Manager, tried map[string]time.Time) {
	names, err := a.Surfaces.Own.Shared(ctx)
	if err != nil {
		return
	}
	for _, name := range names {
		machine, _ := spec.SharedIn(name)
		if at, ok := tried[name]; ok && time.Since(at) < copyAgain {
			continue
		}
		if due, err := a.Surfaces.Own.AppDue(ctx, name, time.Time{}); err != nil || !due {
			continue
		}
		if _, err := m.CopyShared(ctx, machine, serverapps.CopyPlanned, serverapps.By{Key: "owner", Owner: true}); err == nil {
			tried[name] = time.Now()
		}
	}
}
