package app

import (
	"context"
	"os"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/osupdates"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/upkeep"
)

const (
	jobMachines = "machines"
	// machineRoom is what a restart needs of the window: the new kernel, the restart, and the look whether all works.
	machineRoom = 20 * time.Minute
	// machineWait is how long root may take until a machine is back or says why it was not restarted.
	machineWait = 30 * time.Minute
)

func (a *App) wireSystem(ctx context.Context) {
	file := a.systemFile
	if file == "" {
		file = osupdates.File
	}
	a.System = osupdates.New(osupdates.Options{
		Here: func() *wire.System {
			b, err := os.ReadFile(file)
			if err != nil {
				return nil
			}
			return osupdates.Parse(b)
		},
		Machines: a.systemMachines, Busy: a.machineBusy, File: a.Config.Path("system-updates.json"), Log: a.Log,
		TellHere: func(w wire.SystemWish) error { return helper.WishSystem(wishesDir(a.Config), w) },
		Tell: func(ctx context.Context, id string, w wire.SystemWish) error {
			return a.machines.service.TellSystem(ctx, id, w)
		},
		Soon: func(ctx context.Context) error { return a.Upkeep.RunNow(ctx, jobMachines) },
		Notice: func(ctx context.Context, title, body string) error {
			_, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "System", SenderKey: "system:machines", Title: title, Body: body})
			return err
		},
	})
	osupdates.Register(a.API, a.System, a.recentOwner)
	if scheduledUpkeep {
		a.background(ctx, a.System.Run)
	}
}

func (a *App) systemMachines(ctx context.Context) ([]osupdates.Machine, error) {
	list, err := a.machines.service.Systems(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]osupdates.Machine, 0, len(list))
	for _, m := range list {
		away := m.State == machines.Away || m.State == machines.Leaving
		out = append(out, osupdates.Machine{ID: m.ID, Name: m.Name, Main: m.Main, Away: away && !m.Main, Phone: m.Phone, System: m.System})
	}
	return out, nil
}

// machineBusy is what a restart of the machine would break or cut off.
func (a *App) machineBusy(ctx context.Context, m osupdates.Machine) []string {
	var out []string
	add := func(what string, is bool) {
		if is {
			out = append(out, what)
		}
	}
	work := a.restartBusy(ctx)
	add(osupdates.BusyBackup, work == admin.BusyBackup)
	add(osupdates.BusyPhone, work == admin.BusyPhone && m.Phone)
	add(osupdates.BusyMove, machines.MainBusy(ctx, a.Store.Q) != nil)
	add(osupdates.BusyApps, a.appsWork(ctx, m))
	add(osupdates.BusyDisks, a.Disks.Erasing(ctx, m.ID))
	if m.Phone && a.Fleet != nil {
		add(osupdates.UsedPhone, a.phoneUses() > 0 || a.Fleet.Viewers() > 0 || a.Fleet.Used(usedSince))
	}
	calling := m.Phone && a.Fleet != nil && a.Fleet.Ready() && a.phoneCalling(ctx)
	if m.Main {
		calling = calling || a.Surfaces.Calls != nil && a.Surfaces.Calls.Going()
		add(osupdates.UsedChats, a.Agents.Agent != nil && len(a.Agents.Agent.Live()) > 0)
		if r := a.Agents.Runs; r != nil {
			running, _ := r.Active()
			add(osupdates.UsedRuns, len(running) > 0)
		}
	}
	add(osupdates.UsedCall, calling)
	return out
}

// appsWork says that an app on this machine is installed, updated, copied or moved now. What cannot be read counts as that.
func (a *App) appsWork(ctx context.Context, m osupdates.Machine) bool {
	jobs, err := a.Store.Q.ServerJobsRunning(ctx)
	if err != nil {
		return true
	}
	at := m.ID
	if m.Main {
		at = ""
	}
	return slices.ContainsFunc(jobs, func(j db.ServerJob) bool { return serverapps.WorksOn(j, at) })
}

// upkeepMachines restarts the machines that need it while nobody uses them: in service time when the owner allowed that, else
// only those the owner asked for. The one this server runs on is the last, and ends this job with the server.
func (a *App) upkeepMachines(ctx context.Context) (upkeep.Outcome, error) {
	due, err := a.System.Due(ctx, !upkeep.ByOwner(ctx) && a.Settings.Bool(ctx, "upkeep.machines"))
	if err != nil {
		return upkeep.Outcome{}, err
	}
	if len(due) == 0 {
		return upkeep.Outcome{Status: upkeep.Nothing}, nil
	}
	defer func() {
		for _, m := range due {
			a.System.Quieted(m.ID)
		}
	}()
	out := upkeep.Outcome{}
	for _, m := range due {
		one, err := a.restartQuietly(ctx, m)
		if err != nil {
			return upkeep.Outcome{Count: out.Count}, err
		}
		if one.Status != "" {
			one.Count = out.Count
			return one, nil
		}
		out.Count++
	}
	return out, nil
}

func (a *App) restartQuietly(ctx context.Context, m osupdates.Machine) (upkeep.Outcome, error) {
	if m.Main || m.Phone {
		defer a.holdForPhone()()
	}
	asked := a.System.Quiet(m.ID)
	revoked := func() bool { return asked && !a.System.Quiet(m.ID) }
	if !a.until(ctx, func() bool { return revoked() || len(a.machineBusy(ctx, m)) == 0 }) {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeBusy}, nil
	}
	if revoked() {
		return upkeep.Outcome{Status: upkeep.Skipped}, nil
	}
	if upkeep.Over(ctx) {
		return upkeep.Outcome{Status: upkeep.Late}, nil
	}
	n, err := a.System.RestartNow(ctx, m)
	if err != nil {
		return upkeep.Outcome{}, err
	}
	// Nothing new begins until the machine is back or root says why it stays.
	wait, stop := context.WithTimeout(upkeep.Beyond(ctx), machineWait)
	defer stop()
	for {
		switch code := a.System.Ended(wait, m, n); code {
		case "":
		case "ok":
			return upkeep.Outcome{}, nil
		default:
			return upkeep.Outcome{Status: upkeep.Failed, Code: code}, nil
		}
		select {
		case <-wait.Done():
			return upkeep.Outcome{Status: upkeep.Failed, Code: upkeep.CodeTimeout}, nil
		case <-time.After(a.upkeepPoll):
		}
	}
}
