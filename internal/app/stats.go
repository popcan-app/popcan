package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/contracts/ingest"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/link"
	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/setup"
	"github.com/popcan-app/popcan/internal/stats"
)

// wireStats never keeps the server from starting: without its file nothing is counted.
func (a *App) wireStats(ctx context.Context, dbPath string) {
	path := dbPath
	if path != ":memory:" {
		path = a.Config.Path(stats.File)
	}
	o := stats.Options{
		Log: a.Log, Link: statsLink{a}, Choice: link.StatisticsChoice{Q: a.Store.Q, Now: time.Now},
		Model: a.publishedModel, About: a.aboutForStats,
	}
	if a.batches != nil {
		o.Link = a.batches
	}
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
	a.API.Observe(a.countRequest)
}

// anewStatistics makes this server another installation for popcan.app: the one that took over went on with a copy of the
// file, so both would send the same numbers.
func anewStatistics(cfg config.Config) {
	path := cfg.Path(stats.File)
	if _, err := os.Stat(path); err != nil {
		return
	}
	ctx := context.Background()
	s, err := stats.Open(ctx, path, stats.Options{})
	if err == nil {
		err = errors.Join(s.Renew(ctx), s.Close())
	}
	if err != nil {
		for _, end := range []string{"", "-wal", "-shm"} {
			_ = os.Remove(path + end)
		}
	}
}

// statsLink is popcan.app, which is wired after the statistics.
type statsLink struct{ a *App }

func (l statsLink) PopID(ctx context.Context) (string, bool) {
	if l.a.Surfaces.Link == nil {
		return "", false
	}
	return l.a.Surfaces.Link.Statistics().PopID(ctx)
}

func (l statsLink) SendBatch(ctx context.Context, popID string, body []byte, at time.Time) (ingest.Answer, error) {
	return l.a.Surfaces.Link.Statistics().SendBatch(ctx, popID, body, at)
}

func (l statsLink) EraseStatistics(ctx context.Context, popID string, at time.Time) (ingest.Answer, error) {
	ans, err := l.a.Surfaces.Link.Statistics().EraseStatistics(ctx, popID, at)
	if errors.Is(err, link.ErrNoIdentity) {
		err = stats.ErrNoID
	}
	return ans, err
}

func (l statsLink) Settle(ctx context.Context) error {
	return l.a.Surfaces.Link.Statistics().Settle(ctx)
}

func (a *App) publishedModel(ctx context.Context, name string) (string, bool) {
	if a.Surfaces.Link == nil {
		return "", false
	}
	all, _, ok := a.Surfaces.Link.Models(ctx)
	if !ok {
		return "", false
	}
	m, ok := all.Find(name)
	return m.ID, ok
}

func (a *App) statisticsOn(ctx context.Context) bool {
	st, err := a.Stats.Status(ctx)
	return err == nil && st.On
}

func (a *App) aboutForStats(ctx context.Context) ingest.Server {
	s := ingest.Server{Version: Version, Arch: runtime.GOARCH, Kind: machineKind(config.SettingsFile)}
	if apps, err := a.installedApps(ctx); err == nil {
		s.Apps = namesOfApps(apps)
	}
	return s
}

// machineKind is the word the installer left in the settings of the container.
func machineKind(file string) string {
	b, err := os.ReadFile(file)
	if err != nil {
		return ingest.MachineUnknown
	}
	kind := ingest.MachineUnknown
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "MACHINE="); ok {
			kind = strings.Trim(v, `"'`)
		}
	}
	if !slices.Contains(ingest.Machines(), kind) {
		return ingest.MachineUnknown
	}
	return kind
}

func (a *App) installedApps(ctx context.Context) ([]serverapps.ServerApp, error) {
	if a.serverSide.apps == nil {
		return nil, nil
	}
	all, err := a.serverSide.apps.List(ctx)
	return slices.DeleteFunc(all, func(x serverapps.ServerApp) bool {
		return x.State == serverapps.Draft || x.State == serverapps.Removed
	}), err
}

// namesOfApps names only apps whose file is one Popcan tested, as many as a batch takes. The rest counts as other.
func namesOfApps(apps []serverapps.ServerApp) []string {
	out := []string{}
	for _, x := range apps {
		if x.Checked != "" {
			out = append(out, x.ID)
		} else {
			out = append(out, ingest.Other)
		}
	}
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) <= ingest.MaxApps {
		return out
	}
	out = slices.DeleteFunc(out, func(id string) bool { return id == ingest.Other })
	out = append(out[:ingest.MaxApps-1], ingest.Other)
	slices.Sort(out)
	return out
}

// beginID is where a server that was just set up gets its popcan.app ID. A failure stops no setup and is tried again.
func (a *App) beginID(ctx context.Context) {
	if a.Surfaces.Link == nil {
		return
	}
	err := a.Surfaces.Link.BeginID(ctx)
	a.watch.noID.Store(err != nil)
	if err != nil {
		a.Log.WarnContext(ctx, "this server has no popcan.app ID yet", "err", err)
	}
}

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

func (a *App) countChat(source string) {
	if source == agent.SourceChat {
		a.Stats.Add(stats.ChatsStarted, 1)
	}
}

func (a *App) countSwap(ok bool) {
	if ok {
		a.Stats.Add(stats.PhoneUpdates, 1)
		return
	}
	a.Stats.Add(stats.PhoneRollbacks, 1)
}

func (a *App) countLogRead(ctx context.Context) {
	if p, ok := api.PrincipalFrom(ctx); ok && p.Kind == ownerKind {
		a.Stats.Mark(stats.PhoneLogOpened)
	}
}

const ownerKind = "owner"

var setupFlags = map[string]stats.Flag{
	string(setup.Access): stats.SetupAccess, string(setup.Services): stats.SetupServices, string(setup.Backups): stats.SetupBackups,
	string(setup.Agent): stats.SetupAgent, string(setup.Allow): stats.SetupAllow, string(setup.Stash): stats.SetupStash,
}

// countRequest counts what only the owner's own session asks for.
func (a *App) countRequest(ctx context.Context, e api.Event) {
	if e.Principal.Kind != ownerKind || e.Status < http.StatusOK || e.Status >= http.StatusMultipleChoices {
		return
	}
	switch e.Operation {
	case "setup-step":
		if f, ok := setupFlags[e.Target]; ok {
			a.Stats.Mark(f)
		}
	case "settings-put":
		if e.Target == "appearance.look" {
			a.Stats.Mark(stats.LookChanged)
		}
	case "inbox-reply":
		a.Stats.Mark(stats.InboxReply)
	case "net-rules-put":
		if r, err := a.Network.Rules(ctx); err == nil && len(r.Rules.Rules) > 0 {
			a.Stats.Mark(stats.NetRules)
		}
	}
}
