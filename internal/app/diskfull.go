package app

import (
	"context"
	"time"
)

func (a *App) shedTraces(ctx context.Context, before time.Time, enough func() bool) (int64, error) {
	if a.Traces == nil {
		return 0, nil
	}
	return a.Traces.Shed(ctx, before, enough)
}

func (a *App) shedCalls(ctx context.Context) (int64, error) {
	if a.Surfaces.Calls == nil {
		return 0, nil
	}
	had, err := a.Store.Q.CallLogMediaBytes(ctx)
	if err != nil {
		return 0, err
	}
	a.Surfaces.Calls.Prune(ctx)
	left, err := a.Store.Q.CallLogMediaBytes(ctx)
	if err != nil {
		return 0, err
	}
	return max(had-left, 0), nil
}
