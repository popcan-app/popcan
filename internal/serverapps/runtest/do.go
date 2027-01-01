package runtest

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

// Programs answers for what is run in an app. Without it no image has a program.
func (f *Fake) Programs(app string, does func(run.Command) (run.Result, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.programs[app] = does
}

// Did are the programs that were run in an app, the oldest first.
func (f *Fake) Did(app string) []run.Command {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.did[app])
}

func (f *Fake) Do(ctx context.Context, app string, placement int64, c run.Command) (run.Result, error) {
	if c.Check() != nil {
		return run.Result{}, run.ErrInvalid
	}
	does, err := f.begins(ctx, app, placement, c)
	if err != nil || does == nil {
		return run.Result{Exit: run.NoProgram}, err
	}
	return does(c)
}

func (f *Fake) begins(ctx context.Context, app string, placement int64, c run.Command) (func(run.Command) (run.Result, error), error) {
	leave, err := f.enter(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	a, err := f.find(app, placement)
	if err != nil {
		return nil, err
	}
	if err := f.service(app, c.Service); err != nil {
		return nil, err
	}
	if err := f.ready(f.seats[app]); err != nil {
		return nil, err
	}
	if a.state != run.Healthy {
		return nil, run.ErrState
	}
	c.Args = slices.Clone(c.Args)
	f.did[app] = append(f.did[app], c)
	return f.programs[app], nil
}
