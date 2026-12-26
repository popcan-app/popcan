package app

import (
	"context"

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
