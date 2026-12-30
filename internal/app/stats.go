package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/stats"
)

// wireStats never keeps the server from starting: without its file nothing is counted.
func (a *App) wireStats(ctx context.Context, dbPath string) {
	path := dbPath
	if path != ":memory:" {
		path = a.Config.Path(stats.File)
	}
	o := stats.Options{}
	switch {
	case a.Config.AppLinkOff:
		o.Off = stats.OffLink
	case a.Config.StatisticsOff:
		o.Off = stats.OffServer
	}
	s, err := stats.Open(ctx, path, o)
	if err != nil {
		a.Log.Error("nothing is counted for popcan.app", "err", err)
	}
	a.Stats = s
	a.closers = append(a.closers, s.Close)
	stats.Register(a.API, s, a.recentOwner)
}

// runStats is where what was counted is kept and sent.
func (a *App) runStats(context.Context) {}

// beginID is where a server that was just set up gets its popcan.app ID.
func (a *App) beginID(context.Context) {}

func (a *App) countAnswer(c agent.Chat) {
	if c.Source == agent.SourceChat && c.Status != agent.StatusFailed && !c.Stopped() {
		a.Stats.Mark(stats.AgentDay)
	}
}

func (a *App) countRun(r runs.SkillRun) {
	if r.StartedAt == 0 || r.Status != runs.StatusDone && r.Status != runs.StatusFailed {
		return
	}
	a.Stats.Add(stats.SkillsRuns, 1)
	if r.Status == runs.StatusDone {
		a.Stats.Add(stats.SkillsRunsOK, 1)
	}
}

func (a *App) countRepair(r repair.Repair) {
	if r.Status != repair.StatusFixed && r.Status != repair.StatusUnfixed {
		return
	}
	a.Stats.Add(stats.RepairsDone, 1)
	if r.Status == repair.StatusFixed {
		a.Stats.Add(stats.RepairsFixed, 1)
	}
}
