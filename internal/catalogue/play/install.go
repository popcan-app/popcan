package play

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	stallFor  = 10 * time.Minute
	queueFor  = time.Hour
	settleFor = 10 * time.Minute
	awayFor   = 2 * time.Minute
)

var fixed = []string{deviceapi.StageCommitting, deviceapi.StageLinking, deviceapi.StageOBB, deviceapi.StageInstalled}

func refused(code string) error { return &catalogue.RefusedError{Code: code} }

func profiles(users []int) bool {
	return slices.ContainsFunc(users, func(u int) bool { return u > 0 })
}

// failure is why an install did not work. A phone that is only busy or away is not a refusal.
func failure(code string) error {
	if code == "aborted" {
		return refused("interrupted")
	}
	if r, ok := reasonOf(code); ok {
		return catalogue.Unavailable(r)
	}
	return refused(code)
}

func installError(err error) error {
	if code := deviceapi.Code(err); code != "" {
		return failure(code)
	}
	if errors.Is(err, deviceapi.ErrInvalid) {
		return refused("internal")
	}
	return catalogue.Unavailable(catalogue.ReasonPhoneOff)
}

// Install has the phone install what was ordered. When Play offers a newer version by then, that one is taken, as long as one
// of the same signers made it.
func (s *Source) Install(ctx context.Context, o catalogue.Order, report func(catalogue.Progress)) (catalogue.Installed, error) {
	if _, _, why := s.state(ctx); why != "" {
		return catalogue.Installed{}, catalogue.Unavailable(why)
	}
	if s.resting() {
		return catalogue.Installed{}, catalogue.Unavailable(catalogue.ReasonLimited)
	}
	if !deviceapi.ValidPackage(o.Package) || o.VersionCode < 1 {
		return catalogue.Installed{}, catalogue.ErrInvalid
	}
	out := catalogue.Installed{VersionCode: o.VersionCode}
	err := s.run(ctx, o, report)
	if away, ok := errors.AsType[*catalogue.UnavailableError](err); ok && away.Reason == catalogue.ReasonLimited {
		s.pause()
	}
	var r *catalogue.RefusedError
	if !errors.As(err, &r) || r.Code != "outdated" {
		return out, err
	}
	a, derr := s.details(ctx, o.Package, true)
	if derr != nil {
		return catalogue.Installed{}, derr
	}
	if !a.Available || a.VersionCode <= o.VersionCode || len(o.Signers) > 0 && !slices.ContainsFunc(a.Signers, func(x string) bool { return slices.Contains(o.Signers, x) }) {
		return catalogue.Installed{}, err
	}
	o.VersionCode = a.VersionCode
	return catalogue.Installed{VersionCode: a.VersionCode, VersionName: a.VersionName, Size: a.Size}, s.run(ctx, o, report)
}

func (s *Source) run(ctx context.Context, o catalogue.Order, report func(catalogue.Progress)) error {
	events, stop, err := s.o.Phone.Subscribe(ctx)
	if err != nil {
		return catalogue.Unavailable(catalogue.ReasonPhoneOff)
	}
	defer stop()
	base := context.WithoutCancel(ctx)
	if j, ok, err := s.job(base, o); err != nil {
		return installError(err)
	} else if ok && j.Stage != deviceapi.StageFailed {
		return s.follow(ctx, o, events, report)
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if why := s.o.Ready(ctx); why != "" {
		return catalogue.Unavailable(why)
	}
	grant := !o.Held
	in := deviceapi.StoreInstall{ID: o.ID, Package: o.Package, VersionCode: o.VersionCode, Users: o.Users, ExpectedSigners: o.Signers, Grant: &grant}
	if err := s.quick(base, func(ctx context.Context, c *deviceapi.Client) error { return c.StoreInstall(ctx, in) }); err != nil {
		if deviceapi.Code(err) == "not_found" && profiles(o.Users) {
			return refused("no-profile")
		}
		return installError(err)
	}
	return s.follow(ctx, o, events, report)
}

// job is the last install of this order.
func (s *Source) job(ctx context.Context, o catalogue.Order) (deviceapi.StoreJob, bool, error) {
	var out deviceapi.StoreJob
	found := false
	err := s.quick(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		all, err := c.StoreInstalls(ctx)
		for _, j := range all {
			if j.ID == o.ID && j.Package == o.Package {
				out, found = j, true
			}
		}
		return err
	})
	return out, found, err
}

// follow waits for the end of an install. The phone's own list tells the state; events only say when to look.
func (s *Source) follow(ctx context.Context, o catalogue.Order, events <-chan deviceapi.Event, report func(catalogue.Progress)) error {
	base := context.WithoutCancel(ctx)
	ended := ctx.Done()
	tick := time.NewTicker(s.o.Poll)
	defer tick.Stop()
	var last deviceapi.StoreJob
	moved, seen := time.Now(), time.Now()
	var why error
	// end stops the install and keeps looking, since the phone may already be past the point where it can.
	end := func(reason error) {
		why, ended, moved = reason, nil, time.Now()
		_ = s.quick(base, func(ctx context.Context, c *deviceapi.Client) error { return c.StoreCancel(ctx, o.ID) })
	}
	for {
		if why == nil && s.o.Ready(base) == catalogue.ReasonOff {
			end(catalogue.Unavailable(catalogue.ReasonOff))
		}
		j, ok, err := s.job(base, o)
		off := deviceapi.Code(err) == "rejected"
		switch {
		case off && why != nil:
			return why
		case off && time.Since(seen) > awayFor:
			return catalogue.Unavailable(catalogue.ReasonLoading)
		case err != nil && time.Since(seen) > awayFor:
			return catalogue.Unavailable(catalogue.ReasonPhoneOff)
		case err == nil && !ok:
			if why != nil {
				return why
			}
			return catalogue.ErrInterrupted
		case err == nil:
			seen = time.Now()
			if j != last {
				last, moved = j, time.Now()
			}
			switch j.Stage {
			case deviceapi.StageInstalled:
				return nil
			case deviceapi.StageFailed:
				if j.Code == "cancelled" && why != nil {
					return why
				}
				if j.Code == "unsupported" && profiles(o.Users) {
					return refused("main-only")
				}
				return failure(j.Code)
			}
			p := catalogue.Progress{Total: j.Total, Fixed: slices.Contains(fixed, j.Stage)}
			if j.Stage == deviceapi.StageDownloading {
				p.Received = j.Bytes
			} else if j.Stage != deviceapi.StageQueued && j.Stage != deviceapi.StageResolving {
				p.Received = j.Total
			}
			report(p)
		}
		limit := stallFor
		if last.Stage == deviceapi.StageQueued {
			limit = queueFor
		}
		if why != nil {
			limit = settleFor
		}
		if time.Since(moved) > limit {
			if why != nil {
				return why
			}
			end(refused("timeout"))
		}
		select {
		case <-ended:
			if !errors.Is(context.Cause(ctx), catalogue.ErrStop) {
				return ctx.Err()
			}
			end(catalogue.ErrStop)
		case <-tick.C:
		case ev, open := <-events:
			if !open {
				events = nil
				continue
			}
			if j, ok := deviceapi.DecodeStoreEvent(ev); !ok || j.ID != o.ID || j.Stage == last.Stage {
				select {
				case <-tick.C:
				case <-ended:
				}
			}
		}
	}
}
