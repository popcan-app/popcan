package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/calendar/devicesync"
)

const calendarSyncEvery = 5 * time.Minute

func (a *App) wireCalendarSync(ctx context.Context) {
	e := devicesync.New(a.Fleet)
	a.Surfaces.Calendar.SetSync(e)
	a.Surfaces.Calendar.SetOpener(e)
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Calendar.Run(ctx, calendarSyncEvery) })
}
