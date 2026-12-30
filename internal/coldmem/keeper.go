package coldmem

import (
	"context"
	"log/slog"
	"time"
)

const (
	// After is how long nobody has to need the phone before a pass.
	After = 5 * time.Minute
	// Look is shorter than any start of a phone, so that a new one is never taken for the old one.
	Look = 10 * time.Second
	// Pause leaves the machine alone between two steps, so that Android does not take the pass for a lack of memory.
	Pause    = 500 * time.Millisecond
	MaxSteps = 96
	// MaxPass ends a pass whose engine does not answer any more.
	MaxPass = 5 * time.Minute
)

type Options struct {
	// Quiet says that nobody needs the phone at this moment. It is asked often, so it asks the phone nothing.
	Quiet func(ctx context.Context) bool
	// Calm asks the phone itself, once before a pass.
	Calm func(ctx context.Context) bool
	// Events are signs of life of the phone while a pass goes on; any of them ends it.
	Events func(ctx context.Context) (<-chan struct{}, func(), error)
	// Pass takes a step each time more says so and tells how it ended.
	Pass func(ctx context.Context, more func() bool) (string, error)
	Log  *slog.Logger
}

// Keeper has one pass made each time the phone was used and then left alone.
type Keeper struct {
	o     Options
	due   bool
	told  bool
	quiet time.Time
}

func New(o Options) *Keeper { return &Keeper{o: o, due: true} }

func (k *Keeper) Run(ctx context.Context) {
	t := time.NewTicker(Look)
	defer t.Stop()
	for {
		k.look(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (k *Keeper) look(ctx context.Context) {
	if !k.o.Quiet(ctx) {
		k.due, k.quiet = true, time.Time{}
		return
	}
	now := time.Now()
	if k.quiet.IsZero() {
		k.quiet = now
	}
	if !k.due || now.Sub(k.quiet) < After {
		return
	}
	end, steps, err := Stopped, 0, error(nil)
	if k.o.Calm(ctx) {
		end, steps, err = k.pass(ctx)
	}
	k.quiet = time.Now()
	switch end {
	case Stopped, Pressure:
	case Unsupported:
		k.due = false
		if k.told {
			break
		}
		k.told = true
		k.o.Log.Info("cold memory of the phone stays where it is: this machine has other swap than zram, no figures of memory pressure or a kernel before 6.16")
	default:
		k.due = false
	}
	if err != nil && ctx.Err() == nil {
		k.o.Log.Warn("cold memory of the phone was not moved to zram", "err", err)
	} else if steps > 0 {
		k.o.Log.Info("cold memory of the phone moved to zram", "mib", steps*(StepBytes>>20), "end", end)
	}
}

func (k *Keeper) pass(ctx context.Context) (end string, steps int, err error) {
	ctx, cancel := context.WithTimeout(ctx, MaxPass)
	defer cancel()
	alive, stop, err := k.o.Events(ctx)
	if err != nil {
		return Stopped, 0, err
	}
	defer stop()
	stopped := false
	end, err = k.o.Pass(ctx, func() bool {
		if steps == MaxSteps {
			return false
		}
		if steps > 0 {
			select {
			case <-ctx.Done():
			case <-alive:
				stopped = true
			case <-time.After(Pause):
			}
		}
		select {
		case <-alive:
			stopped = true
		default:
		}
		if stopped || ctx.Err() != nil || !k.o.Quiet(ctx) {
			stopped = true
			return false
		}
		steps++
		return true
	})
	if stopped {
		return Stopped, steps, nil
	}
	return end, steps, err
}
