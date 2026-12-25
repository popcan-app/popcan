package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/doctor"
)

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
