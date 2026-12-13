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
		d, err := c.CreateDisplay(ctx, deviceapi.DisplaySpec{Name: "popcan-slot", Width: 720, Height: 1600, DPI: 280})
		id = d.ID
		return err
	})
	return id, err
}

func (f fleetDisplays) RemoveDisplay(ctx context.Context, device string, display int) error {
	return f.m.Do(ctx, device, func(c *deviceapi.Client) error { return c.RemoveDisplay(ctx, display) })
}

type fleetProfiles struct{ m *fleet.Manager }

func (f fleetProfiles) EnsureClone(ctx context.Context, device, slotName, pkg string) (int, error) {
	var user int
	err := f.m.Do(ctx, device, func(c *deviceapi.Client) error {
		p, err := c.EnsureProfile(ctx, slotName)
		if err != nil {
			return err
		}
		if err := c.InstallProfileApp(ctx, pkg, p.User); err != nil {
			return err
		}
		user = p.User
		return nil
	})
	return user, err
}

func (f fleetProfiles) FreezeApp(ctx context.Context, device, pkg string, user int, frozen bool) error {
	return f.m.Do(ctx, device, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureAppFreeze) {
			return nil
		}
		_, err := c.FreezeApp(ctx, pkg, user, frozen)
		return err
	})
}

func (a *App) wireSlots(ctx context.Context) error {
	s := slots.NewManager(fleetDisplays{a.Fleet}, time.Now)
	s.SetProfileOps(fleetProfiles{a.Fleet})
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
		var present []int
		var hasProfiles bool
		err := a.Fleet.Do(ctx, d.ID, func(c *deviceapi.Client) error {
			hasProfiles = c.Hello().Has(deviceapi.FeatureProfiles)
			ds, err := c.Displays(ctx)
			for _, x := range ds {
				present = append(present, x.ID)
			}
			return err
		})
		if hasProfiles {
			a.Slots.SetBudget(d.ID, slots.HeadlessProfile(d.Resources.MemoryMiB, d.Resources.CPUMillis, 8))
		} else {
			a.Slots.SetBudget(d.ID, slots.DefaultProfile(d.Resources.MemoryMiB, d.Resources.CPUMillis))
		}
		if err == nil {
			a.Slots.DisplaysPresent(d.ID, present)
		}
	}
	a.Slots.Sweep(ctx)
	leases := func(id string) int { return len(a.Slots.Snapshot(id).Leases) }
	a.Fleet.SleepIdle(ctx, leases)
	a.Fleet.WakeForPush(ctx, leases)
}
