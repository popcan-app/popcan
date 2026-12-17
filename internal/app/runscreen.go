package app

import (
	"context"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/work"
)

const runScreenSide = 960

// runScreen looks at the display a run's work holds without taking a lease of its own or writing to the run's trace.
func (d agentDevices) runScreen(ctx context.Context, id string, display int) (agenttools.Image, error) {
	if !d.heldBy(id, display) {
		return agenttools.Image{}, agenttools.ErrLease
	}
	if _, err := d.top(ctx, display, false, false); err != nil {
		return agenttools.Image{}, err
	}
	var img agenttools.Image
	err := d.do(ctx, func(c *deviceapi.Client) error {
		f, err := d.mask.Shot(ctx, c, display, runScreenSide)
		if errors.Is(err, signin.ErrUnsafe) {
			return agenttools.ErrRejected
		}
		img = agenttools.Image{Format: "png", Data: f.PNG, Width: f.Width, Height: f.Height}
		return err
	})
	if err != nil {
		return agenttools.Image{}, err
	}
	// The owner, or the next run, may have taken the screen meanwhile.
	if !d.heldBy(id, display) {
		return agenttools.Image{}, agenttools.ErrLease
	}
	return img, nil
}

func (d agentDevices) heldBy(id string, display int) bool {
	if d.works == nil {
		return false
	}
	return slices.ContainsFunc(d.works.List(), func(v work.View) bool {
		return v.ID == id && slices.ContainsFunc(v.Leases, func(l work.LeaseView) bool {
			return l.Display == display && !l.Paused && !l.Preempted
		})
	})
}
