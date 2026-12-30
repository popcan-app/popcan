package app

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/stats"
)

const (
	statsLook  = time.Minute
	statsFlush = 5 * time.Minute
	// statsTables is how often the tables are read for what left a row, statsSizes how often things are counted.
	statsTables = 10 * time.Minute
	statsSizes  = time.Hour
	statsWait   = 20 * time.Second
	// silentAfter keeps a phone that still starts from counting as one that does not answer.
	silentAfter = 15 * time.Minute
	faultSilent = "silent"

	bootFile = "/proc/sys/kernel/random/boot_id"
)

// statsWatch is what the look of each minute remembers and needs.
type statsWatch struct {
	noID   atomic.Bool
	places *places.Book

	began                  time.Time
	flushed, tables, sizes time.Time
	faulted, down          time.Time
	bootSeen               bool
}

// runStats counts what no event tells and has what was counted kept and sent.
func (a *App) runStats(ctx context.Context) {
	if a.Stats == nil {
		return
	}
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		a.Stats.Run(ctx)
	}()
	defer func() { <-sent }()
	a.watch.began = time.Now()
	if a.restored {
		a.Stats.Add(stats.BackupsRestored, 1)
	}
	if a.moved {
		a.Stats.Mark(stats.BackupMovedIn)
	}
	t := time.NewTicker(statsLook)
	defer t.Stop()
	for {
		a.lookForStats(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func due(last *time.Time, now time.Time, every time.Duration) bool {
	if age := now.Sub(*last); !last.IsZero() && age >= 0 && age < every {
		return false
	}
	*last = now
	return true
}

func (a *App) lookForStats(ctx context.Context, now time.Time) {
	w := &a.watch
	ctx, stop := context.WithTimeout(ctx, statsWait)
	defer stop()
	if w.noID.Load() {
		a.beginID(ctx)
	}
	a.lookAtPhone(ctx, now)
	if due(&w.tables, now, statsTables) {
		a.lookAtTables(ctx, now)
	}
	if due(&w.sizes, now, statsSizes) {
		a.countSizes(ctx)
	}
	if due(&w.flushed, now, statsFlush) {
		if err := a.Stats.Flush(ctx); err != nil {
			a.Log.WarnContext(ctx, "what was counted for popcan.app is not kept yet", "err", err)
		}
	}
}

func (a *App) lookAtPhone(ctx context.Context, now time.Time) {
	if a.Fleet == nil {
		return
	}
	w := &a.watch
	// A look that comes late counts one minute: what was between the two nobody saw.
	if a.Fleet.Viewers() > 0 {
		a.Stats.Add(stats.PhoneWatchMinutes, 1)
	}
	if a.Fleet.Ready() {
		w.down = time.Time{}
		a.Stats.Mark(stats.SetupPower)
		a.Stats.Add(stats.PhoneReadyMinutes, 1)
		a.noteBoot(ctx, !a.Fleet.Elsewhere(ctx))
		return
	}
	if a.Fleet.Off(ctx) {
		w.down = time.Time{}
		a.noteBoot(ctx, false)
		return
	}
	if w.down.IsZero() {
		w.down = now
	}
	// One that comes back between two looks was not down.
	if now.Sub(w.down) < statsLook || !due(&w.faulted, now, statsFlush) {
		return
	}
	f, err := a.Fleet.Fault(ctx)
	if err != nil || f.Code == "" || f.Code == faultSilent && now.Sub(w.down) < silentAfter {
		return
	}
	a.Stats.PhoneFault(countedFault(f.Code))
}

// noteBoot counts a phone that is up again after the machine restarted. back is false for one the restart did not stop.
func (a *App) noteBoot(ctx context.Context, back bool) {
	if a.watch.bootSeen {
		return
	}
	b, err := os.ReadFile(bootFile)
	if err != nil {
		a.watch.bootSeen = true
		return
	}
	again, err := a.Stats.Rebooted(ctx, strings.TrimSpace(string(b)))
	if err != nil {
		return
	}
	a.watch.bootSeen = true
	if again && back {
		a.Stats.Add(stats.PhoneComebacks, 1)
	}
}

// lookAtTables marks what left a row today. A restored database has the rows of another server, so only later ones count.
func (a *App) lookAtTables(ctx context.Context, now time.Time) {
	since := now.UTC().Truncate(24 * time.Hour)
	if a.restored && a.watch.began.After(since) {
		since = a.watch.began
	}
	if b, err := a.Store.Q.StatsBackups(ctx, since.UnixMilli()); err == nil {
		if b.Made != 0 {
			a.Stats.Mark(stats.BackupMade)
		}
		if b.Failed != 0 {
			a.Stats.Mark(stats.BackupFailed)
		}
	}
	if ids, err := a.Store.Q.StatsBackupPlaces(ctx, since.UnixMilli()); err == nil && slices.ContainsFunc(ids, a.isAway) {
		a.Stats.Mark(stats.BackupAway)
	}
	if n, err := a.Store.Q.StatsNumbers(ctx, since.Unix()); err == nil {
		if n.Sms != 0 {
			a.Stats.Mark(stats.UsedSMS)
		}
		if n.Calls != 0 {
			a.Stats.Mark(stats.UsedCall)
		}
	}
}

// isAway says that a place of backups is outside of this machine: a disk in it is not.
func (a *App) isAway(place string) bool {
	if a.watch.places == nil {
		return false
	}
	p, err := a.watch.places.Get(place)
	return err == nil && p.Kind != places.KindHere && p.Kind != places.KindDisk
}

func (a *App) countSizes(ctx context.Context) {
	if list, err := a.installedApps(ctx); err == nil {
		a.Stats.Highest(stats.ServerAppsCount, int64(len(list)))
	}
	if a.machines.service != nil {
		if list, err := a.machines.service.List(ctx); err == nil {
			a.Stats.Highest(stats.MachinesCount, int64(len(list)))
		}
	}
	if n, err := a.ownSkills(ctx); err == nil {
		a.Stats.Highest(stats.SkillsCount, n)
	}
	if a.Fleet != nil && a.Fleet.Ready() {
		if list, err := installedPackages(a.Fleet)(ctx); err == nil {
			a.Stats.Highest(stats.PhoneApps, int64(len(list)))
		}
	}
}

func (a *App) ownSkills(ctx context.Context) (int64, error) {
	if a.Agents.Skills == nil {
		return 0, nil
	}
	list, err := a.Agents.Skills.List(ctx)
	if err != nil {
		return 0, err
	}
	examples, err := skills.SeedFiles()
	if err != nil {
		return 0, err
	}
	n := int64(0)
	for _, s := range list {
		if _, ok := examples[s.Slug]; !ok {
			n++
		}
	}
	return n, nil
}

func countedFault(code string) string {
	if code == codeSignature {
		return "download"
	}
	return code
}
