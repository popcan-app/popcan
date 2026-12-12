package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/api/slotsapi"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/slots"
)

type fleetDisplays struct{ m *fleet.Manager }

func (f fleetDisplays) CreateDisplay(ctx context.Context, device string) (int, error) {
	var id int
	err := f.m.Do(ctx, device, func(c *deviceapi.Client) error {
		d, err := c.CreateDisplay(ctx, deviceapi.DisplaySpec{Name: "popcan-slot"})
		id = d.ID
		return err
	})
	return id, err
}

func (f fleetDisplays) RemoveDisplay(ctx context.Context, device string, display int) error {
	return f.m.Do(ctx, device, func(c *deviceapi.Client) error { return c.RemoveDisplay(ctx, display) })
}

func (a *App) wireSlots(ctx context.Context) error {
	s := slots.NewManager(fleetDisplays{a.Fleet}, time.Now)
	a.Slots = s
	slotsapi.Register(a.API, s)
	slotsapi.Register(a.Node.API, s)
	a.background(ctx, func(ctx context.Context) {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			a.syncSlots(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	})
	return nil
}

func (a *App) syncSlots(ctx context.Context) {
	list, err := a.Fleet.List(ctx)
	if err != nil {
		return
	}
	for _, d := range list {
		if d.State != devices.Running || !d.Connected {
			continue
		}
		if a.watchNotifications != nil {
			a.watchNotifications(ctx, d)
		}
		a.Slots.SetBudget(d.ID, slots.DefaultProfile(d.Resources.MemoryMiB, d.Resources.CPUMillis))
		var present []int
		err := a.Fleet.Do(ctx, d.ID, func(c *deviceapi.Client) error {
			ds, err := c.Displays(ctx)
			for _, x := range ds {
				present = append(present, x.ID)
			}
			return err
		})
		if err == nil {
			a.Slots.DisplaysPresent(d.ID, present)
		}
	}
	a.Slots.Sweep(ctx)
	leases := func(id string) int { return len(a.Slots.Snapshot(id).Leases) }
	a.Fleet.SleepIdle(ctx, leases)
	a.Fleet.WakeForPush(ctx, leases)
}
