package backup

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	usualParts = 4
	pruneEvery = 6 * 24 * time.Hour
)

// check looks at an area for missing data and, with of > 0, reads a part of it. Damage is mended as far as that goes.
func (p *Popcan) check(ctx context.Context, row *db.BackupArea, part, of int) error {
	known := row.Error == string(TroubleDamaged)
	rep, err := p.inspect(ctx, row, part, of)
	switch {
	case errors.Is(err, engine.ErrDamaged):
		if !known {
			p.tell(ctx, Notice{Place: row.Place, Why: TroubleDamaged})
		}
		if straight, serr := p.straight(ctx, row.Thing, row.Place); serr != nil {
			return serr
		} else if straight && heldBy(ctx).lane != "" {
			// pump mends it, with the turn of this server for a new backup.
			return err
		}
		return p.mend(ctx, row, rep, max(part, 1), max(of, 1))
	case err != nil:
		return err
	}
	if known && of == 1 {
		row.Error, row.Since = "", 0
		p.tell(ctx, Notice{Place: row.Place, Whole: true})
	}
	return p.put(ctx, row)
}

// inspect answers ErrDamaged for damage that is not in the list yet.
func (p *Popcan) inspect(ctx context.Context, row *db.BackupArea, part, of int) (engine.Report, error) {
	var rep engine.Report
	err := p.with(ctx, row, false, func(a engine.Area) error {
		var err error
		rep, err = p.eng.Check(ctx, a, part, of)
		if !errors.Is(err, engine.ErrDamaged) || len(rep.Packs) > 0 || rep.Index || len(rep.Snapshots) == 0 {
			return err
		}
		spots, lerr := p.q.BackupSpotsIn(ctx, row.ID)
		if lerr != nil {
			return lerr
		}
		for _, id := range rep.Snapshots {
			if !slices.ContainsFunc(spots, func(s db.BackupSpot) bool { return s.Snapshot == id && s.State == spotDamaged }) {
				return err
			}
		}
		return nil
	})
	return rep, err
}

// recheck looks for the damage another place found while it read the area.
func (p *Popcan) recheck(ctx context.Context, row *db.BackupArea) error {
	p.doing(ctx, BackupWork{Kind: "check", Thing: row.Thing, Place: row.Place})
	err := p.check(ctx, row, 0, 0)
	if ctx.Err() == nil {
		p.mark(p.suspect, row.ID, false)
	}
	return err
}

func (p *Popcan) mendAll(ctx context.Context, row *db.BackupArea) error {
	p.doing(ctx, BackupWork{Kind: "check", Thing: row.Thing, Place: row.Place})
	return p.check(ctx, row, 1, 1)
}

// mend repairs an area and brings back what was lost: here from the files, elsewhere from another place. What stays
// broken is marked, and an area that cannot be used any more is only read from now on.
func (p *Popcan) mend(ctx context.Context, row *db.BackupArea, rep engine.Report, part, of int) error {
	ctx, free, err := p.sole(ctx, row.ID, true)
	if err != nil {
		return err
	}
	defer free()
	p.doing(ctx, BackupWork{Kind: "repair", Thing: row.Thing, Place: row.Place})
	if err := p.with(ctx, row, true, func(a engine.Area) error { return p.eng.Repair(ctx, a, rep) }); err != nil {
		return err
	}
	p.step("repaired")
	if len(rep.Lost) > 0 {
		p.mark(p.looked, row.ID, false)
	}
	if err := p.refill(ctx, row, rep.Snapshots); err != nil {
		p.o.Log.WarnContext(ctx, "lost backup data was not brought back", "place", row.Place, "err", err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	fresh, err := p.q.BackupAreaGet(ctx, row.ID)
	if err != nil {
		return err
	}
	*row = fresh
	rep, err = p.inspect(ctx, row, part, of)
	if err != nil && !errors.Is(err, engine.ErrDamaged) {
		return err
	}
	spots, err := p.q.BackupSpotsIn(ctx, row.ID)
	if err != nil {
		return err
	}
	now := p.s.now().UnixMilli()
	for _, s := range spots {
		broken := slices.Contains(rep.Snapshots, s.Snapshot)
		if broken == (s.State == spotDamaged) || s.State != spotDone && s.State != spotDamaged && s.State != spotKept {
			continue
		}
		state, why := spotDone, ""
		if broken {
			state, why = spotDamaged, string(TroubleDamaged)
		}
		if err := p.q.BackupSpotState(ctx, db.BackupSpotStateParams{State: state, Error: why, At: now, BackupID: s.BackupID, AreaID: row.ID}); err != nil {
			return err
		}
	}
	p.step("marked")
	if len(rep.Packs) == 0 && !rep.Index {
		row.Error, row.Since = "", 0
		if len(rep.Snapshots) == 0 {
			p.tell(ctx, Notice{Place: row.Place, Whole: true})
		}
		return p.put(ctx, row)
	}
	row.Old = areaOld
	if err := p.put(ctx, row); err != nil {
		return err
	}
	if row.Thing != ThingPopcan && (row.Place == places.Here || isApp(row.Thing) && p.onDisk(row.Place)) {
		// The new area begins with the next backup, as soon as the phone can be stopped (PhoneAnew) or the app has its turn.
		return nil
	}
	if straight, err := p.straight(ctx, row.Thing, row.Place); err != nil || straight && row.Thing == ThingPopcan {
		if err != nil {
			return err
		}
		id, err := p.record(ctx, ThingPopcan, triggerManual, "")
		if err != nil {
			return err
		}
		return p.make(ctx, id, triggerManual, false)
	}
	return nil
}

// straight says that backups are made in a place, not copied there.
func (p *Popcan) straight(ctx context.Context, thing, place string) (bool, error) {
	plan, err := p.planOf(ctx, thing)
	return err == nil && slices.Contains(plan.Places, place) && (place == places.Here || !slices.Contains(plan.Places, places.Here)), err
}

func (p *Popcan) refill(ctx context.Context, row *db.BackupArea, broken []string) error {
	if row.Old != 0 {
		return nil
	}
	straight, err := p.straight(ctx, row.Thing, row.Place)
	if err != nil {
		return err
	}
	if straight && row.Thing == ThingPopcan {
		id, err := p.record(ctx, ThingPopcan, triggerManual, "")
		if err != nil {
			return err
		}
		return p.make(ctx, id, triggerManual, true)
	}
	if len(broken) == 0 {
		return nil
	}
	spots, err := p.q.BackupSpotsIn(ctx, row.ID)
	if err != nil {
		return err
	}
	var out, again []string
	for _, s := range spots {
		if !slices.Contains(broken, s.Snapshot) {
			continue
		}
		others, err := p.q.BackupSpotsOf(ctx, []string{s.BackupID})
		if err != nil {
			return err
		}
		if slices.ContainsFunc(others, func(o db.BackupSpotsOfRow) bool {
			src, err := p.book.Get(o.Place)
			return err == nil && inFolder(src) && o.AreaID != row.ID && o.State == spotDone
		}) {
			out, again = append(out, s.Snapshot), append(again, s.BackupID)
		}
	}
	if len(out) == 0 {
		return nil
	}
	if err := p.with(ctx, row, true, func(a engine.Area) error { return p.eng.Forget(ctx, a, out) }); err != nil {
		return err
	}
	for _, id := range again {
		if err := p.q.BackupSpotState(ctx, db.BackupSpotStateParams{State: spotWaiting, BackupID: id, AreaID: row.ID}); err != nil {
			return err
		}
	}
	return p.bring(ctx, row)
}

// checkNext reads the next of so many parts back, or everything.
func (p *Popcan) checkNext(ctx context.Context, row *db.BackupArea, of int, all bool) error {
	p.doing(ctx, BackupWork{Kind: "check", Thing: row.Thing, Place: row.Place})
	if of < 1 {
		of = usualParts
	}
	part := int(row.Part)%of + 1
	if int(row.PartsOf) != of {
		part = 1
	}
	ask, from := part, of
	if all {
		part, ask, from = of, 1, 1
	}
	if err := p.check(ctx, row, ask, from); err != nil {
		return err
	}
	now := p.s.now().UnixMilli()
	row.Part, row.PartsOf, row.CheckedAt = int64(part), int64(of), now
	if part == of {
		row.WholeAt = now
	}
	return p.put(ctx, row)
}

func (p *Popcan) onPlace(ctx context.Context, place string, f func(context.Context, *db.BackupArea) error) error {
	if _, err := p.book.Get(place); err != nil {
		return err
	}
	work, end, err := p.turnOf(p.s.life, place, rankAsked)
	if err != nil {
		return err
	}
	row, ok, err := p.areaOf(ctx, ThingPopcan, place)
	if err == nil && !ok {
		err = ErrNotFound
	}
	if err != nil {
		end()
		return err
	}
	p.s.spawn(func() {
		defer p.kick()
		defer end()
		if err := f(work, &row); err != nil && work.Err() == nil {
			p.o.Log.WarnContext(work, "work on a place failed", "place", place, "err", err)
		}
	})
	return nil
}

// turnOf takes the turn of a place for work somebody asks for.
func (p *Popcan) turnOf(ctx context.Context, place string, rank int) (context.Context, func(), error) {
	if place == places.Here {
		if err := p.s.turn(ctx); err != nil {
			return nil, nil, err
		}
		if err := p.able(ctx); err != nil {
			p.end()
			return nil, nil, err
		}
		return ctx, p.end, nil
	}
	if err := p.readied(ctx); err != nil {
		return nil, nil, err
	}
	return p.lane(ctx, place, rank)
}

// readied is able for work that does not need the turn of this server.
func (p *Popcan) readied(ctx context.Context) error {
	if !p.isReady() {
		if err := p.s.turn(ctx); err != nil {
			return err
		}
		defer p.end()
	}
	return p.able(ctx)
}

func (p *Popcan) Check(ctx context.Context, place string, all bool) error {
	plan, err := p.Plan(ctx)
	if err != nil {
		return err
	}
	return p.onPlace(ctx, place, func(ctx context.Context, row *db.BackupArea) error {
		err := p.checkNext(ctx, row, plan.Rules.CheckParts, all)
		phone, ok, perr := p.areaOf(ctx, ThingPhone, place)
		if perr != nil || !ok || ctx.Err() != nil {
			return errors.Join(err, perr)
		}
		return errors.Join(err, p.checkNext(ctx, &phone, plan.Rules.CheckParts, all))
	})
}

func (p *Popcan) Trial(ctx context.Context, place string) error { return p.onPlace(ctx, place, p.try) }

// try restores the newest backup of a place to look at it, and drops it again.
func (p *Popcan) try(ctx context.Context, row *db.BackupArea) error {
	said := p.doing(ctx, BackupWork{Kind: "trial", Place: row.Place})
	rows, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPopcan, Limit: maxRows})
	if err != nil {
		return err
	}
	spots, err := p.q.BackupSpotsIn(ctx, row.ID)
	if err != nil {
		return err
	}
	good := map[string]string{}
	for _, s := range spots {
		if s.State == spotDone || s.State == spotKept {
			good[s.BackupID] = s.Snapshot
		}
	}
	i := slices.IndexFunc(rows, func(r db.BackupItem) bool { return good[r.ID] != "" })
	if i < 0 {
		return ErrNotFound
	}
	it := rows[i]
	dir := p.at(dirBackups, dirTrial, row.Place)
	defer func() { _, _ = os.RemoveAll(dir), os.Remove(filepath.Dir(dir)) }()
	err = errors.Join(os.RemoveAll(dir), os.MkdirAll(filepath.Dir(dir), 0o700))
	if free := p.s.freeBytes(); err == nil && free > 0 && free < it.Size+spare {
		err = errNoRoom
	}
	if err == nil {
		err = p.with(ctx, row, false, func(a engine.Area) error {
			return p.eng.Restore(ctx, a, good[it.ID], "", engine.Target{Folder: dir}, said)
		})
	}
	p.step("tried")
	if err == nil {
		err = p.proves(ctx, dir, it)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	row.TriedAt, row.TriedID, row.TriedError = p.s.now().UnixMilli(), it.ID, ""
	if err != nil {
		row.TriedError = string(TroubleOf(err))
		if errors.Is(err, ErrArchive) {
			p.tell(ctx, Notice{Place: row.Place, Why: TroubleDamaged})
		}
	}
	return errors.Join(err, p.put(ctx, row))
}

// proves says whether a restored backup would work: its names, its database page by page, and the key of Stash.
func (p *Popcan) proves(ctx context.Context, dir string, it db.BackupItem) error {
	m, err := checkTree(dir, p.lim)
	if err != nil {
		return err
	}
	if m.ID != it.ID {
		return ErrArchive
	}
	file := filepath.Join(dir, nameDB)
	if err := fits(ctx, file); err != nil {
		return err
	}
	conn, err := readOnly(file)
	if err != nil {
		return ErrArchive
	}
	defer func() { _ = conn.Close() }()
	return errors.Join(whole(ctx, conn), p.parts(ctx, dir, m, conn))
}

func whole(ctx context.Context, conn *sql.DB) error {
	var said string
	if err := conn.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&said); ctx.Err() != nil {
		return ctx.Err()
	} else if err != nil || said != "ok" {
		return ErrArchive
	}
	return nil
}

func (p *Popcan) parts(ctx context.Context, dir string, m Manifest, conn *sql.DB) error {
	for part, name := range map[string]string{"stash-key": nameKey, "skills": dirSkills, "pictures": dirPictures, partSound: dirCalls, "agent-data": dirData, "storage": dirStorage, "app-files": dirApps} {
		if _, err := os.Lstat(filepath.Join(dir, name)); slices.Contains(m.Parts, part) && err != nil {
			return ErrArchive
		}
	}
	if p.o.Opens == nil || !slices.Contains(m.Parts, "stash-key") {
		return nil
	}
	if err := p.o.Opens(ctx, conn, filepath.Join(dir, nameKey)); err != nil {
		return errors.Join(ErrArchive, err)
	}
	return nil
}

// Upkeep does by plan what belongs into the time of service: it frees room, reads a part of each place back, and tries
// a restore. It answers how many places it did something for.
func (p *Popcan) Upkeep(ctx context.Context) (int, error) {
	plans := map[string]BackupPlan{}
	things, err := p.things(ctx)
	if err != nil {
		return 0, err
	}
	for _, thing := range things {
		plan, err := p.planOf(ctx, thing)
		if err != nil {
			return 0, err
		}
		plans[thing] = plan
	}
	all, err := p.areas(ctx)
	if err != nil {
		return 0, err
	}
	at := map[string][]db.BackupArea{}
	for _, a := range all {
		at[a.Place] = append(at[a.Place], a)
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	n := 0
	var errs []error
	for place, areas := range at {
		if p.idle(ctx, place) {
			continue
		}
		wg.Go(func() {
			did, err := p.serve(ctx, place, areas, plans)
			mu.Lock()
			defer mu.Unlock()
			n, errs = n+did, append(errs, err)
		})
	}
	wg.Wait()
	return n, errors.Join(append(errs, ctx.Err())...)
}

// serve does in one place what is due there.
func (p *Popcan) serve(ctx context.Context, place string, areas []db.BackupArea, plans map[string]BackupPlan) (int, error) {
	n := 0
	var errs []error
	for _, a := range areas {
		plan := plans[a.Thing]
		_, away := spec.AwayIn(strings.TrimPrefix(a.Thing, appThing))
		if away {
			// Its copies are all there is of the app, and nothing else ever reads them.
			plan.Rules = RulesLight
		}
		if a.Old != 0 || plan.Preset == presetOff && !away {
			continue
		}
		did := false
		for _, x := range []struct {
			due bool
			do  func(context.Context, *db.BackupArea) error
		}{
			{p.s.now().Sub(time.UnixMilli(a.PrunedAt)) >= pruneEvery && a.KeepsAll == 0 && !away, p.prune},
			{due(plan.Rules.CheckEvery, a.CheckedAt, p.s.now()), func(ctx context.Context, row *db.BackupArea) error {
				return p.checkNext(ctx, row, plan.Rules.CheckParts, false)
			}},
			{a.Thing == ThingPopcan && due(plan.Rules.TrialEvery, a.TriedAt, p.s.now()), p.try},
		} {
			if !x.due || ctx.Err() != nil {
				continue
			}
			err := p.turn(ctx, place, a.ID, x.do)
			if errors.Is(err, ErrBusy) {
				return n, err
			}
			if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, errLater) {
				errs = append(errs, err)
				continue
			}
			did = did || err == nil
		}
		if did {
			n++
		}
	}
	return n, errors.Join(errs...)
}

func (p *Popcan) turn(ctx context.Context, place, area string, f func(context.Context, *db.BackupArea) error) error {
	ctx, end, err := p.turnOf(ctx, place, rankAsked)
	if err != nil {
		return err
	}
	defer end()
	row, err := p.q.BackupAreaGet(ctx, area)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return f(ctx, &row)
}
