package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/cron"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/store/db"
)

// spare is the least room that stays free when a backup is made.
const spare = 64 << 20

// beforeKeep is how many backups made before a restore stay.
const beforeKeep = 2

// able says why no backup can be made now.
func (p *Popcan) able(ctx context.Context) error {
	if _, err := p.keys.read(); err != nil {
		return err
	}
	return p.prepare(ctx)
}

func (p *Popcan) Create(ctx context.Context) (OwnBackup, error) {
	if err := p.s.turn(ctx); errors.Is(err, ErrBusy) {
		return p.queue(ctx)
	} else if err != nil {
		return OwnBackup{}, err
	}
	err := p.able(ctx)
	id := ""
	if err == nil {
		id, err = p.record(ctx, ThingPopcan, triggerManual, "")
	}
	if err != nil {
		p.end()
		return OwnBackup{}, err
	}
	p.doing(ctx, BackupWork{Kind: "backup", Backup: id})
	it, err := p.Get(ctx, id)
	p.background(func(ctx context.Context) { _ = p.make(ctx, id, triggerManual, false) })
	return it, err
}

// queue lists a backup of Popcan that begins once the work going on is over. One that is being made, or waits already, is
// the answer to another wish. While something is put back or moves the answer stays ErrBusy.
func (p *Popcan) queue(ctx context.Context) (OwnBackup, error) {
	p.asking.Lock()
	defer p.asking.Unlock()
	p.mu.Lock()
	id, work, back := p.waiting, p.work, p.restoring != nil
	p.mu.Unlock()
	switch {
	case id != "":
	case back || work != nil && slices.Contains([]string{"restore", "move", "start-over"}, work.Kind):
		return OwnBackup{}, ErrBusy
	case work != nil && work.Kind == "backup" && work.Thing == "" && work.Backup != "":
		id = work.Backup
	}
	if id != "" {
		return p.Get(ctx, id)
	}
	id, err := p.record(ctx, ThingPopcan, triggerManual, "")
	if err != nil {
		return OwnBackup{}, err
	}
	p.waitsOwn(id)
	it, err := p.Get(ctx, id)
	p.s.spawn(func() {
		ctx := p.s.life
		err := p.turnOfApp(ctx)
		p.waitsOwn("")
		if err != nil {
			p.failed(ctx, id, triggerManual, err)
			return
		}
		defer p.kick()
		defer p.end()
		_ = p.make(ctx, id, triggerManual, false)
	})
	return it, err
}

func (p *Popcan) waitsOwn(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.waiting = id
}

// CreateNow answers when the backup is over.
func (p *Popcan) CreateNow(ctx context.Context) (OwnBackup, error) {
	return p.createNow(ctx, triggerManual)
}

func (p *Popcan) createNow(ctx context.Context, trigger string) (OwnBackup, error) {
	if err := p.s.turn(ctx); err != nil {
		return OwnBackup{}, err
	}
	defer p.kick()
	defer p.end()
	id, err := p.record(ctx, ThingPopcan, trigger, "")
	if err != nil {
		return OwnBackup{}, err
	}
	if err := p.make(ctx, id, trigger, false); err != nil && !erased(err) {
		p.o.Log.WarnContext(ctx, "a backup failed", "backup", id, "err", err)
	}
	return p.Get(context.WithoutCancel(ctx), id)
}

func (p *Popcan) record(ctx context.Context, thing, trigger, label string) (string, error) {
	id := ids.New(idPrefix)
	return id, p.q.BackupItemPut(ctx, db.BackupItemPutParams{
		ID: id, Thing: thing, Trigger: trigger, Status: itemRunning, CreatedAt: p.s.now().UnixMilli(), Parts: "[]", Contents: "[]", Label: label, Peer: noPeer,
	})
}

// make fills a recorded backup. A row says how it ended, also when nothing came of it.
func (p *Popcan) make(ctx context.Context, id, trigger string, anew bool) error {
	said := p.doing(ctx, BackupWork{Kind: "backup", Backup: id})
	err := p.able(ctx)
	if err == nil {
		if free, need := p.room(ctx); free > 0 && free < need {
			err = errNoRoom
		}
	}
	if err == nil {
		err = p.save(ctx, id, trigger, anew, said)
	}
	if err != nil {
		p.failed(ctx, id, trigger, err)
		return err
	}
	if p.o.Finished != nil {
		p.o.Finished(context.WithoutCancel(ctx), id)
	}
	return p.keep(ctx)
}

func (p *Popcan) failed(ctx context.Context, id, trigger string, err error) {
	cut := ctx.Err() != nil || p.s.life.Err() != nil
	ctx = context.WithoutCancel(ctx)
	why := TroubleOf(err)
	if cut {
		why = TroubleInterrupted
	}
	n, ended := p.q.BackupItemEnd(ctx, db.BackupItemEndParams{Status: itemFailed, FinishedAt: p.s.now().UnixMilli(), Error: string(why), ID: id})
	if ended == nil && n == 0 && erased(err) {
		return
	}
	p.o.Log.WarnContext(ctx, "a backup was not made", "backup", id, "why", string(why), "err", err)
	if err := ended; err != nil {
		p.o.Log.WarnContext(ctx, "a failed backup is not in the list", "backup", id, "err", err)
	}
	if why == TroubleInterrupted {
		return
	}
	if p.o.Failed != nil {
		p.o.Failed(ctx, id, string(why))
	}
	if r, err := p.q.BackupItemGet(ctx, id); err == nil && isApp(r.Thing) {
		// The job of the app says it.
		return
	}
	if why == TroubleNoSpace || why == TroubleKey || trigger == triggerSchedule && p.missedBefore(ctx, id) {
		p.tell(ctx, Notice{Backup: id, Why: why})
	}
}

// missedBefore says that the planned backup before this one failed too.
func (p *Popcan) missedBefore(ctx context.Context, id string) bool {
	rows, err := p.q.BackupItemPage(ctx, db.BackupItemPageParams{Thing: ThingPopcan, BeforeAt: page.Start().At, BeforeID: "", Lim: 100})
	if err != nil {
		return true
	}
	for _, r := range rows {
		if r.Trigger == triggerSchedule && r.ID != id {
			return r.Status == itemFailed
		}
	}
	return false
}

// room is what is free, and what the stage and the growth of the area may need.
func (p *Popcan) room(ctx context.Context) (free, need int64) {
	free = p.s.freeBytes()
	st, err := os.Stat(p.at(nameDB))
	if err != nil {
		return free, 0
	}
	grows, sound := st.Size()/3, linkedSize(p.at(dirCalls), validSound)
	had := false
	if last, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPopcan, Limit: 1}); err == nil && len(last) == 1 {
		grows = last[0].Added
		files := last[0].Size - st.Size() - linkedSize(p.at(dirPictures), validPicture)
		if had = strings.Contains(last[0].Parts, `"`+partSound+`"`); had {
			files -= sound
		}
		grows += max(files, 0)
	}
	if plan, err := p.Plan(ctx); err == nil && plan.Sound && !had {
		grows += sound
	}
	return free, st.Size() + grows + spare
}

// linkedSize is what the stage links instead of copying.
func linkedSize(dir string, ok func(name string) bool) int64 {
	files, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := int64(0)
	for _, e := range files {
		if st, err := e.Info(); err == nil && st.Mode().IsRegular() && ok(e.Name()) {
			n += st.Size()
		}
	}
	return n
}

func (p *Popcan) save(ctx context.Context, id, trigger string, anew bool, said func(engine.Progress)) error {
	plan, err := p.Plan(ctx)
	if err != nil {
		return err
	}
	it, err := p.q.BackupItemGet(ctx, id)
	if err != nil {
		return err
	}
	first := []string{places.Here}
	if !slices.Contains(plan.Places, places.Here) {
		first = plan.Places
	}
	rows := map[string]db.BackupArea{}
	var errs []error
	for _, place := range first {
		in, leave, err := p.claim(ctx, place)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		defer leave()
		ctx = in
		row, err := p.areaIn(ctx, ThingPopcan, place)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		rows[place] = row
	}
	if len(rows) == 0 {
		return errors.Join(errs...)
	}
	stage := p.at(dirBackups, dirStage, id)
	defer os.RemoveAll(stage)
	m, err := p.stage(ctx, stage, id, trigger, it.CreatedAt, plan.Sound)
	if err != nil {
		return err
	}
	p.step("staged")
	var made []db.BackupArea
	for _, place := range first {
		row, ok := rows[place]
		if !ok {
			continue
		}
		if err := p.saveIn(ctx, &row, stage, m, anew, len(made) == 0, said); err != nil {
			errs = append(errs, err)
			continue
		}
		made = append(made, row)
	}
	if len(made) == 0 {
		return errors.Join(errs...)
	}
	p.step("listed")
	for _, place := range plan.Places {
		if slices.Contains(first, place) {
			continue
		}
		if err := p.await(ctx, ThingPopcan, place, id); err != nil {
			p.o.Log.WarnContext(ctx, "a backup does not wait for a place yet", "place", place, "err", err)
		}
	}
	for i := range made {
		if anew {
			break
		}
		if err := p.check(ctx, &made[i], 0, 0); err != nil {
			p.o.Log.WarnContext(ctx, "a new backup was not checked", "place", made[i].Place, "err", err)
		}
	}
	return nil
}

func (p *Popcan) stage(ctx context.Context, dir, id, trigger string, at int64, sound bool) (Manifest, error) {
	if err := os.RemoveAll(dir); err != nil {
		return Manifest{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Manifest{}, err
	}
	w := &stager{ctx: ctx, dir: dir, lim: p.lim}
	m := Manifest{Format: Format, ID: id, Trigger: trigger, Created: at, Version: p.o.Version, Parts: []string{"database"}}
	if p.o.About != nil {
		m.Owner, m.Address = p.o.About(ctx)
	}
	if err := copyDB(ctx, p.s.db, filepath.Join(dir, nameDB)); err != nil {
		return Manifest{}, err
	}
	if _, err := os.Stat(p.at(nameKey)); err == nil {
		if err := w.addFile(nameKey, p.at(nameKey)); err != nil {
			return Manifest{}, err
		}
		m.Parts = append(m.Parts, "stash-key")
	}
	for _, x := range []struct {
		part string
		add  func() (bool, error)
	}{
		{"skills", func() (bool, error) { return w.addTree(dirSkills, p.at(dirSkills)) }},
		{"pictures", func() (bool, error) { return w.addPictures(p.at(dirPictures)) }},
		{partSound, func() (bool, error) {
			if !sound {
				return false, nil
			}
			return w.addSound(p.at(dirCalls))
		}},
	} {
		added, err := x.add()
		if err != nil {
			return Manifest{}, err
		}
		if added {
			m.Parts = append(m.Parts, x.part)
		}
	}
	if list, err := p.book.Export(); err == nil && len(list) > 0 {
		if err := w.addBytes(namePlaces, list); err != nil {
			return Manifest{}, err
		}
	}
	p.mu.Lock()
	src := p.source
	p.mu.Unlock()
	more, err := collect(ctx, src, dir+".files", w)
	if err != nil {
		return Manifest{}, err
	}
	m.Parts, m.Contents, m.Apps = append(m.Parts, more.parts()...), more.contents, more.apps
	b, err := json.Marshal(m)
	if err != nil {
		return Manifest{}, err
	}
	return m, w.addBytes(nameManifest, b)
}

// saveIn brings the stage into an area and lists it. The row of a backup counts as finished with its first area.
func (p *Popcan) saveIn(ctx context.Context, row *db.BackupArea, stage string, m Manifest, anew, first bool, said func(engine.Progress)) error {
	var got engine.Snapshot
	tags := []string{tagFormat, tagWhy + m.Trigger, tagID + m.ID}
	err := p.with(ctx, row, true, func(a engine.Area) error {
		if err := p.roomAt(ctx, row.Place); err != nil && row.Place != places.Here {
			return err
		}
		var err error
		got, err = p.eng.Backup(ctx, a, engine.Source{Folder: stage, Anew: anew}, tags, said)
		if err == nil || errors.Is(err, engine.ErrPartly) {
			fitted(row)
			p.measure(ctx, row, a)
		}
		return err
	})
	if err != nil && !errors.Is(err, engine.ErrPartly) {
		return err
	}
	p.step("saved")
	it := itemRow(m, got)
	it.FinishedAt = p.s.now().UnixMilli()
	return p.tx(context.WithoutCancel(ctx), func(q *db.Queries) error {
		if first {
			if err := q.BackupItemPut(ctx, it); err != nil {
				return err
			}
		}
		return q.BackupSpotPut(ctx, db.BackupSpotPutParams{BackupID: m.ID, AreaID: row.ID, Snapshot: got.ID, State: spotDone, At: it.FinishedAt})
	})
}

// await notes that a backup has to be copied to a place. One without an area gets that first, in its own turn, and then
// the newest backup.
func (p *Popcan) await(ctx context.Context, thing, place, id string) error {
	row, ok, err := p.areaOf(ctx, thing, place)
	if err != nil || !ok {
		return err
	}
	return p.q.BackupSpotPut(ctx, db.BackupSpotPutParams{BackupID: id, AreaID: row.ID, State: spotWaiting})
}

// tellOnce is for a place without an area, where nothing keeps what was said already.
func (p *Popcan) tellOnce(ctx context.Context, place string, err error) {
	if t := TroubleOf(err); ctx.Err() == nil && !passing(t) && t != TroubleLimited && (t != TroubleAway || !p.gone(ctx, place)) {
		p.tell(ctx, Notice{Place: place, Why: t})
	}
}

// bringNewest lets the newest good backup be copied to a place that has none yet.
func (p *Popcan) bringNewest(ctx context.Context, thing, place string) error {
	if place == places.Here {
		return nil
	}
	row, ok, err := p.areaOf(ctx, thing, place)
	if err != nil || !ok {
		return err
	}
	newest, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: thing, Limit: 1})
	if err != nil || len(newest) == 0 {
		return err
	}
	spots, err := p.q.BackupSpotsOf(ctx, []string{newest[0].ID})
	if err != nil || slices.ContainsFunc(spots, func(s db.BackupSpotsOfRow) bool { return s.AreaID == row.ID }) {
		return err
	}
	return p.q.BackupSpotPut(ctx, db.BackupSpotPutParams{BackupID: newest[0].ID, AreaID: row.ID, State: spotWaiting})
}

func (p *Popcan) areaOf(ctx context.Context, thing, place string) (db.BackupArea, bool, error) {
	all, err := p.areas(ctx)
	if i := slices.IndexFunc(all, func(a db.BackupArea) bool { return a.Thing == thing && a.Place == place && a.Old == 0 }); err == nil && i >= 0 {
		return all[i], true, nil
	}
	return db.BackupArea{}, false, err
}

// copyTo brings the backups that wait for a place there, from an area in a folder of this server.
func (p *Popcan) copyTo(ctx context.Context, row *db.BackupArea) error {
	if err := p.bring(ctx, row); err != nil {
		return err
	}
	return p.check(ctx, row, 0, 0)
}

func (p *Popcan) bring(ctx context.Context, row *db.BackupArea) error {
	waiting, err := p.q.BackupSpotsWaiting(ctx, row.ID)
	if err != nil || len(waiting) == 0 {
		return err
	}
	p.doing(ctx, BackupWork{Kind: "copy", Thing: row.Thing, Backup: waiting[len(waiting)-1], Place: row.Place})
	spots, err := p.q.BackupSpotsOf(ctx, waiting)
	if err != nil {
		return err
	}
	target, err := p.book.Get(row.Place)
	if err != nil {
		return err
	}
	from := map[string][]string{}
	away := false
	for _, id := range waiting {
		i, off := -1, false
		for n, s := range spots {
			if s.BackupID != id || s.AreaID == row.ID || s.State != spotDone && s.State != spotKept {
				continue
			}
			src, err := p.book.Get(s.Place)
			if err != nil || !inFolder(src) && !inFolder(target) {
				continue
			}
			if p.book.Gone(ctx, src) {
				off = true
				continue
			}
			i = n
			break
		}
		if i < 0 && off {
			away = true
			continue
		}
		if i < 0 {
			if _, err := p.q.BackupSpotDelete(ctx, db.BackupSpotDeleteParams{BackupID: id, AreaID: row.ID}); err != nil {
				return err
			}
			continue
		}
		from[spots[i].AreaID] = append(from[spots[i].AreaID], spots[i].Snapshot)
	}
	for id, snaps := range from {
		if err := p.copyFrom(ctx, row, id, snaps); err != nil {
			return err
		}
	}
	if len(from) == 0 {
		if away {
			return errLater
		}
		return nil
	}
	p.step("copied")
	return p.look(ctx, row)
}

// copyFrom reads an area of another place, whose turn others may have meanwhile.
func (p *Popcan) copyFrom(ctx context.Context, row *db.BackupArea, id string, snaps []string) error {
	done, err := p.reading(ctx, id)
	if err != nil {
		return err
	}
	defer done()
	if !p.marked(p.unlocked, id) {
		p.mark(p.looked, id, false)
		return errLater
	}
	src, err := p.q.BackupAreaGet(ctx, id)
	if err != nil {
		return err
	}
	there, err := p.q.BackupSpotsIn(ctx, id)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(snaps, func(snap string) bool {
		return !slices.ContainsFunc(there, func(s db.BackupSpot) bool { return s.Snapshot == snap })
	}) {
		return errLater
	}
	at, err := p.peek(ctx, &src)
	if err == nil {
		_, err = p.eng.Keys(ctx, at)
	}
	if err != nil {
		if !errors.Is(err, errLater) && ctx.Err() == nil {
			p.mark(p.looked, id, false)
		}
		return err
	}
	// What a copy that is cut sent already is in no index and stays until a prune.
	pruned := row.PrunedAt
	row.PrunedAt = 0
	if err := p.put(ctx, row); err != nil {
		return err
	}
	err = p.with(ctx, row, true, func(a engine.Area) error {
		err := p.roomAt(ctx, row.Place)
		if err == nil {
			err = p.eng.Copy(ctx, at, a, snaps)
		}
		if p.pulled(ctx, src.Place, err) {
			err = errLater
		}
		if err == nil {
			row.PrunedAt = pruned
			fitted(row)
		}
		p.measure(ctx, row, a)
		return err
	})
	if errors.Is(err, engine.ErrDamaged) || errors.Is(err, engine.ErrNotFound) {
		p.mark(p.looked, id, false)
		p.mark(p.suspect, id, true)
	}
	return err
}

func inFolder(p places.Place) bool { return p.Kind == places.KindHere || p.Kind == places.KindDisk }

// keep marks what no rule keeps. It goes from each place as soon as that answers.
func (p *Popcan) keep(ctx context.Context) error {
	plan, err := p.Plan(ctx)
	if err != nil {
		return err
	}
	if _, err := p.q.BackupItemsForget(ctx, p.s.now().Add(-failedKeep).UnixMilli()); err != nil {
		return err
	}
	rows, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: ThingPopcan, Limit: maxRows})
	if err != nil || len(rows) == 0 {
		return err
	}
	whole, free, err := p.lies(ctx, rows)
	if err != nil {
		return err
	}
	last := lastGood(plan, rows, whole)
	before := 0
	for _, r := range rows {
		if r.Trigger != triggerRestore || r.Pinned != 0 {
			continue
		}
		if before++; before <= beforeKeep || r.ID == last {
			continue
		}
		if _, err := p.q.BackupItemGo(ctx, r.ID); err != nil {
			return err
		}
	}
	if plan.Preset == presetOff {
		return nil
	}
	now := p.s.now()
	var counted []string
	var times []time.Time
	for _, r := range rows {
		at := time.UnixMilli(r.CreatedAt)
		if r.Pinned != 0 || r.Trigger == triggerRestore || r.Trigger == triggerManual && now.Before(endOfNextDay(at.In(now.Location()))) || at.After(now) || !whole[r.ID] || !free[r.ID] {
			continue
		}
		counted, times = append(counted, r.ID), append(times, at.In(now.Location()))
	}
	for i, stays := range keepers(times, plan.Rules.Keep) {
		if stays {
			continue
		}
		if _, err := p.q.BackupItemGo(ctx, counted[i]); err != nil {
			return err
		}
	}
	return nil
}

// lastGood is the newest whole backup when the plan makes none: nothing would come after it, so no rule takes it.
func lastGood(plan BackupPlan, rows []db.BackupItem, whole map[string]bool) string {
	if plan.Preset != presetOff {
		return ""
	}
	for _, r := range rows {
		if whole[r.ID] {
			return r.ID
		}
	}
	return ""
}

// lies says which backups are whole in some place, and which can be deleted in some place.
func (p *Popcan) lies(ctx context.Context, rows []db.BackupItem) (whole, free map[string]bool, err error) {
	names := make([]string, 0, len(rows))
	for _, r := range rows {
		names = append(names, r.ID)
	}
	whole, free = map[string]bool{}, map[string]bool{}
	for part := range slices.Chunk(names, 500) {
		spots, err := p.q.BackupSpotsOf(ctx, part)
		if err != nil {
			return nil, nil, err
		}
		for _, s := range spots {
			whole[s.BackupID] = whole[s.BackupID] || s.State == spotDone || s.State == spotKept
			free[s.BackupID] = free[s.BackupID] || s.State != spotKept
		}
	}
	return whole, free, nil
}

func endOfNextDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d+2, 0, 0, 0, 0, t.Location())
}

// delete takes what goes out of an area and frees its room.
func (p *Popcan) delete(ctx context.Context, row *db.BackupArea) error {
	p.doing(ctx, BackupWork{Kind: "delete", Thing: row.Thing, Place: row.Place})
	going, err := p.q.BackupItemsGoing(ctx, row.ID)
	if err != nil || len(going) == 0 {
		return err
	}
	out := map[string]bool{}
	for _, g := range going {
		out[g.BackupID] = true
	}
	ctx, free, err := p.sole(ctx, row.ID, row.Error == string(TroubleNoSpace))
	if err != nil {
		return err
	}
	defer free()
	row.PrunedAt = 0
	if err := p.put(ctx, row); err != nil {
		return err
	}
	stays := false
	err = p.with(ctx, row, true, func(a engine.Area) error {
		snaps, err := p.eng.List(ctx, a)
		if err != nil {
			return err
		}
		var all []string
		for _, x := range snaps {
			if id, ok := backupOf(x); ok && out[id] {
				all = append(all, x.ID)
			}
		}
		if len(all) == 0 {
			return nil
		}
		if err := p.eng.Forget(ctx, a, all); !errors.Is(err, engine.ErrRefused) {
			return err
		}
		stays, row.KeepsAll, row.PrunedAt = true, 1, p.s.now().UnixMilli()
		return nil
	})
	if err != nil {
		return err
	}
	p.step("forgotten")
	if err := p.tx(ctx, func(q *db.Queries) error {
		for id := range out {
			var err error
			if stays {
				err = q.BackupSpotKept(ctx, db.BackupSpotKeptParams{BackupID: id, AreaID: row.ID})
			} else {
				_, err = q.BackupSpotDelete(ctx, db.BackupSpotDeleteParams{BackupID: id, AreaID: row.ID})
			}
			if err != nil {
				return err
			}
		}
		if _, err := q.BackupItemsKept(ctx); err != nil {
			return err
		}
		_, err := q.BackupItemsLost(ctx, row.Thing)
		return err
	}); err != nil || stays {
		return err
	}
	if err := p.prune(ctx, row); err != nil {
		return err
	}
	// Only now there is more room. After a prune alone a copy that does not fit would begin again at once, for ever.
	p.rested("copy "+row.ID, nil)
	return nil
}

// prune frees what no backup needs any more, also what runs that were cut left behind.
func (p *Popcan) prune(ctx context.Context, row *db.BackupArea) error {
	ctx, free, err := p.sole(ctx, row.ID, row.Error == string(TroubleNoSpace))
	if err != nil {
		return err
	}
	defer free()
	p.doing(ctx, BackupWork{Kind: "clean", Thing: row.Thing, Place: row.Place})
	err = p.with(ctx, row, true, func(a engine.Area) error {
		if err := p.eng.Prune(ctx, a); errors.Is(err, engine.ErrRefused) {
			row.KeepsAll = 1
		} else if err != nil {
			return err
		}
		p.measure(ctx, row, a)
		return nil
	})
	if err != nil {
		return err
	}
	row.PrunedAt = p.s.now().UnixMilli()
	waiting, err := p.q.BackupSpotsWaiting(ctx, row.ID)
	if err != nil {
		return err
	}
	if len(waiting) == 0 {
		fitted(row)
	}
	return p.put(ctx, row)
}

func (p *Popcan) baseline(ctx context.Context) time.Time {
	last, err := p.q.BackupItemLastPlanned(ctx, ThingPopcan)
	if err != nil || last == 0 {
		return p.began
	}
	return time.UnixMilli(last).In(p.s.now().Location())
}

func (p *Popcan) nextPlanned(ctx context.Context) (time.Time, error) {
	plan, err := p.Plan(ctx)
	if err != nil || plan.Preset == presetOff {
		return time.Time{}, err
	}
	when, err := cron.Parse(plan.Schedule)
	if err != nil {
		return time.Time{}, err
	}
	return when.Next(p.baseline(ctx)), nil
}

func (p *Popcan) planned(ctx context.Context) error {
	plan, err := p.Plan(ctx)
	if err != nil || p.nowhere(ctx, ThingPopcan, plan) {
		return err
	}
	if did, err := p.begin(ctx); did {
		return err
	}
	next, err := p.nextPlanned(ctx)
	if err != nil || next.IsZero() || p.s.now().Before(next) && !p.wants(ctx, plan, p.baseline(ctx)) {
		return err
	}
	_, err = p.createNow(ctx, triggerSchedule)
	return err
}

func (p *Popcan) Get(ctx context.Context, id string) (OwnBackup, error) {
	if !ids.Valid(id, idPrefix) {
		return OwnBackup{}, ErrNotFound
	}
	r, err := p.q.BackupItemGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return OwnBackup{}, ErrNotFound
	}
	if err != nil {
		return OwnBackup{}, err
	}
	out, err := p.shown(ctx, r)
	if err != nil {
		return OwnBackup{}, err
	}
	return out[0], p.promise(ctx, r.Thing, out)
}

func (p *Popcan) shown(ctx context.Context, rows ...db.BackupItem) ([]OwnBackup, error) {
	out := make([]OwnBackup, 0, len(rows))
	names := make([]string, 0, len(rows))
	for _, r := range rows {
		names = append(names, r.ID)
	}
	var spots []db.BackupSpotsOfRow
	if len(names) > 0 {
		var err error
		if spots, err = p.q.BackupSpotsOf(ctx, names); err != nil {
			return nil, err
		}
	}
	for _, r := range rows {
		x := OwnBackup{
			ID: r.ID, Trigger: r.Trigger, Status: r.Status, Created: r.CreatedAt / 1000, Finished: r.FinishedAt / 1000, Size: r.Size, Added: r.Added, Unread: int(r.Unread),
			Parts: []string{}, Contents: decodeContents(r.Contents), Label: r.Label, Error: BackupTrouble(r.Error), Pinned: r.Pinned != 0, Places: []BackupSpot{},
		}
		_ = json.Unmarshal([]byte(r.Parts), &x.Parts)
		for _, s := range spots {
			if s.BackupID != r.ID || s.Old == areaLeft {
				continue
			}
			at := BackupSpot{Place: s.Place, State: s.State, Error: BackupTrouble(s.Error), At: s.At / 1000}
			i := slices.IndexFunc(x.Places, func(o BackupSpot) bool { return o.Place == s.Place })
			if i < 0 {
				x.Places = append(x.Places, at)
			} else if s.Old == 0 {
				x.Places[i] = at
			}
		}
		out = append(out, x)
	}
	return out, nil
}

func (p *Popcan) List(ctx context.Context, cursor string, limit int) (OwnBackups, error) {
	return p.listOf(ctx, ThingPopcan, cursor, limit)
}

func (p *Popcan) listOf(ctx context.Context, thing, cursor string, limit int) (OwnBackups, error) {
	c, ok := page.Parse(cursor)
	if !ok {
		return OwnBackups{}, ErrInvalid
	}
	if c.ID == "" {
		c.ID = "\U0010FFFF"
	}
	lim := page.Limit(limit)
	rows, err := p.q.BackupItemPage(ctx, db.BackupItemPageParams{Thing: thing, BeforeAt: c.At, BeforeID: c.ID, Lim: int64(lim) + 1})
	if err != nil {
		return OwnBackups{}, err
	}
	out := OwnBackups{}
	if len(rows) > lim {
		rows = rows[:lim]
		out.Next = page.Cursor{At: rows[lim-1].CreatedAt, ID: rows[lim-1].ID}.String()
	}
	if out.Items, err = p.shown(ctx, rows...); err == nil {
		err = p.promise(ctx, thing, out.Items)
	}
	return out, err
}

// promised are the places the newest whole backup of a thing still goes to although nothing there is written down for it,
// because they have no area of the thing yet.
func (p *Popcan) promised(ctx context.Context, thing string) (id string, to []string, err error) {
	plan, err := p.planOf(ctx, thing)
	if err != nil {
		return "", nil, err
	}
	newest, err := p.q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: thing, Limit: 1})
	if err != nil || len(newest) == 0 {
		return "", nil, err
	}
	spots, err := p.q.BackupSpotsOf(ctx, []string{newest[0].ID})
	if err != nil {
		return "", nil, err
	}
	for _, place := range plan.Places {
		if _, err := p.book.Get(place); err != nil || place == places.Here || slices.ContainsFunc(spots, func(s db.BackupSpotsOfRow) bool { return s.Place == place && s.Old != areaLeft }) {
			continue
		}
		to = append(to, place)
	}
	return newest[0].ID, to, nil
}

func (p *Popcan) promise(ctx context.Context, thing string, items []OwnBackup) error {
	id, to, err := p.promised(ctx, thing)
	for i := range items {
		for _, place := range to {
			if items[i].ID == id {
				items[i].Places = append(items[i].Places, BackupSpot{Place: place, State: spotWaiting})
			}
		}
	}
	return err
}

func (p *Popcan) Pin(ctx context.Context, id string, pinned bool) (OwnBackup, error) {
	it, err := p.Get(ctx, id)
	if err != nil {
		return OwnBackup{}, err
	}
	if it.Status != itemDone {
		return OwnBackup{}, ErrNotDone
	}
	v := int64(0)
	if pinned {
		v = 1
	}
	if _, err := p.q.BackupItemPin(ctx, db.BackupItemPinParams{Pinned: v, ID: id}); err != nil {
		return OwnBackup{}, err
	}
	return p.Get(ctx, id)
}

func (p *Popcan) Delete(ctx context.Context, id string) (OwnBackup, error) {
	it, err := p.Get(ctx, id)
	if err != nil {
		return OwnBackup{}, err
	}
	switch {
	case it.Status == itemRunning:
		return OwnBackup{}, ErrBusy
	case it.Pinned:
		return OwnBackup{}, ErrPinned
	case it.Status == itemFailed:
		_, err := p.q.BackupItemDelete(ctx, id)
		it.Status = itemDeleting
		return it, err
	}
	n, err := p.q.BackupItemGo(ctx, id)
	if err != nil {
		return OwnBackup{}, err
	}
	if n == 0 && it.Status == itemDone {
		return OwnBackup{}, ErrPinned
	}
	defer p.again()
	return p.Get(ctx, id)
}

func (p *Popcan) Status(ctx context.Context) (OwnBackupStatus, error) {
	st := OwnBackupStatus{Pending: p.pendingID(), AppFiles: len(p.waitingApps())}
	st.Free, st.Needed = p.room(ctx)
	st.Light, st.Full = p.about(ctx)
	st.Sound, _ = p.q.CallLogMediaBytes(ctx)
	plan, err := p.Plan(ctx)
	if err != nil {
		return st, err
	}
	if next, err := p.nextPlanned(ctx); err == nil && !next.IsZero() {
		st.Next = next.Unix()
	}
	newest, err := p.q.BackupItemPage(ctx, db.BackupItemPageParams{Thing: ThingPopcan, BeforeAt: page.Start().At, Lim: 1})
	if err != nil {
		return st, err
	}
	if len(newest) == 1 {
		last, err := p.shown(ctx, newest[0])
		if err != nil {
			return st, err
		}
		st.Last = &last[0]
	}
	n, err := p.q.BackupItemsCount(ctx, ThingPopcan)
	if err != nil {
		return st, err
	}
	st.Count, st.LastGood = int(n.N), n.Newest/1000
	areas, err := p.q.BackupAreas(ctx, ThingPopcan)
	if err != nil {
		return st, err
	}
	bad, has := map[string]bool{}, map[string]bool{}
	for _, a := range areas {
		has[a.Place] = has[a.Place] || a.Old == 0
		if a.Place == places.Here {
			st.Bytes += a.Bytes
		}
		bad[a.Place] = bad[a.Place] || a.Old == 0 && a.Error != ""
	}
	key, err := p.keys.read()
	if _, derr := os.Stat(p.at(dirBackups, dirAreas)); err != nil && errors.Is(derr, os.ErrNotExist) {
		st.Count, st.LastGood, st.Bytes, st.Last, has = 0, 0, 0, nil, map[string]bool{}
		for _, id := range plan.Places {
			bad[id] = true
		}
	}
	st.OneDisk = true
	for _, id := range plan.Places {
		st.Places++
		if !bad[id] && (has[id] || st.Count == 0) {
			st.PlacesGood++
		}
		if pl, err := p.book.Get(id); err == nil && !p.book.OnThisDisk(ctx, pl) {
			st.OneDisk = false
		}
	}
	if c, err := p.Copied(ctx); err == nil {
		st.Copied = &c
	}
	readable := p.readableUntil(ctx)
	st.KeySaved, st.First = err == nil && key.Saved, p.first(ctx)
	p.mu.Lock()
	defer p.mu.Unlock()
	switch _, lerr := p.book.Export(); {
	case err != nil:
		st.Blocked = TroubleKey
	case p.cannot:
		st.Blocked = TroubleEngine
	case errors.Is(lerr, places.ErrFile) && !slices.Contains(plan.Places, places.Here):
		st.Blocked = TroublePlaces
	}
	if p.work != nil {
		// What stops the phone is told where the phone is.
		if w := *p.work; w.Thing != ThingPhone || w.Kind != "backup" && w.Kind != "restore" {
			st.Work = &w
		}
	}
	if p.restoring != nil {
		r := *p.restoring
		st.Restoring = &r
	}
	if p.last != nil && !p.last.Open {
		l := p.last.OwnRestore
		if !readable.IsZero() && !l.NeedsRestart {
			if now := p.s.now(); readable.Before(now) {
				readable = now
			}
			l.Readable = readable.Unix()
		}
		st.LastRestore = &l
	}
	return st, nil
}

func (p *Popcan) pendingID() string {
	b, err := os.ReadFile(p.at(dirStaging, pendingFile))
	if err != nil || len(b) > 64 {
		return ""
	}
	return strings.TrimSpace(string(b))
}
