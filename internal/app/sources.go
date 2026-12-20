package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/sources"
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
		Held: a.Upkeep.Holding, Retry: repair.RetryDelay, Limit: a.Capacity.Limit,
		Changed: func(slug string) {
			if ag.Views != nil {
				ag.Views.Touch(slug)
			}
		},
	})
	ag.Skills.SetSources(ag.Sources)
	ag.Runs.OnFinish(ag.Sources.Finished)
	ag.Skills.OnDelete(skills.DeleteHook{Delete: ag.Sources.Forget})
	ag.Sources.Start(ctx, sourceTick)
	a.closers = append(a.closers, ag.Sources.Close)
}
