package app

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/api/slotsapi"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/stats"
)

type fleetDisplays struct{ m *fleet.Manager }

func (f fleetDisplays) CreateDisplay(ctx context.Context, s slots.Shape) (int, error) {
	if s == (slots.Shape{}) {
		s = slots.Shape{Width: 720, Height: 1600, DPI: 280}
	}
	var id int
	err := f.m.Do(ctx, func(c *deviceapi.Client) error {
		d, err := c.CreateDisplay(ctx, deviceapi.DisplaySpec{Name: "popcan-slot", Width: s.Width, Height: s.Height, DPI: s.DPI})
		id = d.ID
		return err
	})
	return id, err
}

func (f fleetDisplays) RemoveDisplay(ctx context.Context, display int) error {
	return f.m.Do(ctx, func(c *deviceapi.Client) error { return c.RemoveDisplay(ctx, display) })
}

type fleetProfiles struct {
	m      *fleet.Manager
	starts *appStarts
}

func (f fleetProfiles) EnsureClone(ctx context.Context, slotName, pkg string) (int, error) {
	var user int
	err := f.m.Do(ctx, func(c *deviceapi.Client) error {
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

// neverFrozen is the browser: one process serves every display, session and request, whoever's lease ends.
func neverFrozen(pkg string, user int) bool { return pkg == agenttools.Browser && user == 0 }

func (f fleetProfiles) FreezeApp(ctx context.Context, pkg string, user int, frozen bool) error {
	return f.m.Do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureAppFreeze) {
			return nil
		}
		if frozen && neverFrozen(pkg, user) {
			return slots.ErrAwake
		}
		if frozen {
			main := 0
			tasks, err := c.Tasks(ctx, &main)
			if err != nil {
				return err
			}
			if t, ok := deviceapi.Foreground(tasks, main); ok && t.Package == pkg && t.User == user {
				return slots.ErrShown
			}
		}
		_, err := c.FreezeApp(ctx, pkg, user, frozen)
		if deviceapi.Code(err) == "not_found" {
			return slots.ErrGone
		}
		return err
	})
}

func (f fleetProfiles) CloseApp(ctx context.Context, pkg string, user int, watched []int) (string, error) {
	if neverFrozen(pkg, user) || pkg == deviceShell {
		return "", slots.ErrAwake
	}
	var kept string
	err := f.m.Do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureAppClose) {
			return slots.ErrCannot
		}
		app := deviceapi.FormatAppTarget(pkg, user)
		f.starts.closing(app)
		r, err := c.CloseApp(ctx, pkg, user, watched)
		if r.Kept != "" || deviceapi.Code(err) != "" {
			f.starts.leftOpen(app)
		}
		switch {
		case deviceapi.Code(err) == "not_found":
			return slots.ErrGone
		case deviceapi.Code(err) == "rejected", r.Kept == deviceapi.KeptHome, r.Kept == deviceapi.KeptKeyboard:
			return slots.ErrAwake
		case err == nil && r.Kept == "" && !r.Closed:
			return slots.ErrStillOpen
		}
		kept = r.Kept
		return err
	})
	return kept, err
}

func (f fleetProfiles) Watched() []int { return f.m.Watched() }

func (f fleetProfiles) Open(ctx context.Context) (map[string][]int, error) {
	out := map[string][]int{}
	err := f.m.Do(ctx, func(c *deviceapi.Client) error {
		tasks, err := c.Tasks(ctx, nil)
		for _, t := range tasks {
			target := deviceapi.FormatAppTarget(t.Package, t.User)
			out[target] = append(out[target], t.Display)
		}
		return err
	})
	return out, err
}

func (f fleetProfiles) Shown(ctx context.Context, display int) (pkg string, user int, ok bool) {
	_ = f.m.Do(ctx, func(c *deviceapi.Client) error {
		tasks, err := c.Tasks(ctx, &display)
		var t deviceapi.Task
		t, ok = deviceapi.Foreground(tasks, display)
		pkg, user = t.Package, t.User
		return err
	})
	return pkg, user, ok
}

func (a *App) wireSlots(ctx context.Context) error {
	s := slots.NewManager(fleetDisplays{a.Fleet}, time.Now)
	s.SetProfileOps(fleetProfiles{a.Fleet, &a.starts})
	s.OnTakeover(func() { a.Stats.Mark(stats.PhoneTakeover) })
	a.Slots = s
	if err := a.wireOpened(ctx); err != nil {
		return err
	}
	slotsapi.Register(a.API, s)
	a.background(ctx, func(ctx context.Context) {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			a.syncSlots(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-a.tidyApps:
				a.Slots.Tidy(ctx)
				continue
			}
		}
	})
	return nil
}

func (a *App) syncSlots(ctx context.Context) {
	d, err := a.Fleet.Seen(ctx)
	if err == nil && d.State == devices.Running && d.Connected {
		if a.watchNotifications != nil {
			a.watchNotifications(ctx, d)
		}
		var present []int
		var hasProfiles bool
		var procs []deviceapi.Process
		err := a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
			hasProfiles = c.Hello().Has(deviceapi.FeatureProfiles)
			if !a.frozenRead.Load() {
				if list, err := c.Running(ctx, ""); err == nil {
					procs = list
					a.frozenRead.Store(true)
				}
			}
			ds, err := c.Displays(ctx)
			for _, x := range ds {
				if a.GoogleAccounts != nil && a.GoogleAccounts.Private(x.ID) {
					continue
				}
				present = append(present, x.ID)
			}
			return err
		})
		var frozen []string
		for _, p := range procs {
			for _, pkg := range p.Packages {
				if p.Frozen {
					a.Slots.Frozen(pkg, p.UID/100000)
					frozen = append(frozen, deviceapi.FormatAppTarget(pkg, p.UID/100000))
				}
			}
		}
		if procs != nil {
			a.setPile(frozen)
		}
		if hasProfiles {
			a.Slots.SetBudget(slots.HeadlessProfile(d.Resources.MemoryMiB, d.Resources.CPUMillis, 8))
		} else {
			a.Slots.SetBudget(slots.DefaultProfile(d.Resources.MemoryMiB, d.Resources.CPUMillis))
		}
		if err == nil {
			a.Slots.DisplaysPresent(present)
			a.takePile(ctx)
			a.settleChains(ctx)
		}
	}
	a.Slots.Sweep(ctx)
}

// phoneUses counts what a restart of the phone would cut off: work on a display, a request through the browser, and an
// install, which can take long and would start from nothing.
func (a *App) phoneUses() int {
	n := len(a.Slots.Snapshot().Leases) + int(a.browserAsks.Load())
	if a.Installs != nil && a.Installs.Working() {
		n++
	}
	return n
}
