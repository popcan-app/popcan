package app

import (
	"context"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/sources"
	"github.com/popcan-app/popcan/internal/widgets"
)

// sourceTick is how often due sources of widget modules are looked for, as tasks are.
const sourceTick = 20 * time.Second

// wireSources runs the sources of widget modules on their every and hands what they answer to the views (DECISIONS 210).
func (a *App) wireSources(ctx context.Context) {
	ag := &a.Agents
	bg := context.WithoutCancel(ctx)
	ag.Sources = sources.New(sources.Deps{
		Q: a.Store.Q, Skills: ag.Skills, Runs: ag.Runs, Now: time.Now, Log: a.Log, Hide: a.hide,
		Seed: ag.Tasks.Seed, Zone: func() *time.Location { return a.Settings.Location(bg) },
		Window: func(t time.Time) (time.Time, time.Time) {
			w, loc := a.upkeepWindow(bg)
			return w.Next(t.In(loc))
		},
		Held: a.agentsHeld(bg), Retry: repair.RetryDelay, Limit: a.Capacity.Limit,
		Offline: ag.Repairs.Offline().Offline, Repairing: ag.Repairs.Repairing,
		Off: func(ctx context.Context) (map[string]bool, error) {
			if ag.Services == nil {
				return nil, nil
			}
			return ag.Services.Off(ctx)
		},
		Changed: func(slug string) {
			if ag.Views != nil {
				ag.Views.Touch(slug)
			}
		},
	})
	ag.Repairs.Offline().OnBack(ag.Sources.Back)
	ag.Repairs.OnDone(func(r repair.Repair) { ag.Sources.Recheck(bg, r.Ref) })
	sources.Register(a.API, ag.Sources)
	ag.Skills.SetSources(ag.Sources)
	ag.Runs.OnFinish(ag.Sources.Finished)
	ag.Skills.OnDelete(skills.DeleteHook{Delete: ag.Sources.Forget})
	ag.Sources.Start(ctx, sourceTick)
	a.closers = append(a.closers, ag.Sources.Close)
}

// moduleShown tells whether an active module is a service or has a widget the Overview shows: only then may its sources start repairs.
func (a *App) moduleShown(ctx context.Context, slug string) bool {
	if a.Surfaces.Home == nil {
		return false
	}
	sk, err := a.Agents.Skills.Get(ctx, slug)
	if err != nil || sk.State != skills.StateActive {
		return false
	}
	if sk.Meta.Service != nil {
		return true
	}
	hidden, err := a.Surfaces.Home.Hidden(ctx)
	if err != nil {
		return false
	}
	list, err := a.Agents.Widgets.List(ctx, "skill:"+slug)
	return err == nil && slices.ContainsFunc(list, func(w widgets.Widget) bool {
		return !w.Hidden && !hidden[widgets.HomeSource+":"+w.ID]
	})
}
