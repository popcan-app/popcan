package backup

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/store/db"
)

// ownLastFile holds the last restore of Popcan: the order from before anything happens, then how it ended.
const ownLastFile = "restore.popcan"

type ownLast struct {
	OwnRestore
	Place string `json:"place,omitempty"`
	// Open is true from the order until the backup waits for the restart.
	Open bool `json:"open,omitempty"`
}

func (p *Popcan) recall() {
	var l ownLast
	if !readNote(p.at(ownLastFile), &l) || l.ID == "" {
		return
	}
	if l.Open {
		l.Open, l.Error, l.Finished = false, TroubleInterrupted, p.s.now().Unix()
		p.noteLast(l)
		return
	}
	if l.NeedsRestart && p.pendingID() == "" {
		return
	}
	p.last = &l
}

func (p *Popcan) noteLast(l ownLast) {
	if err := writeNote(p.at(ownLastFile), l, p.s.sync, p.s.rename); err != nil {
		p.o.Log.Warn("how the restore stands was not written down", "err", err)
	}
	p.mu.Lock()
	p.last = &l
	p.mu.Unlock()
}

// sourceOf is where a backup is taken from: the given place, or the nearest that has it whole.
func (p *Popcan) sourceOf(ctx context.Context, id, place string) (db.BackupItem, db.BackupSpotsOfRow, error) {
	it, err := p.Get(ctx, id)
	if err != nil {
		return db.BackupItem{}, db.BackupSpotsOfRow{}, err
	}
	if it.Status != itemDone && it.Status != itemDeleting {
		return db.BackupItem{}, db.BackupSpotsOfRow{}, ErrNotDone
	}
	row, err := p.q.BackupItemGet(ctx, id)
	if err != nil {
		return db.BackupItem{}, db.BackupSpotsOfRow{}, err
	}
	spots, err := p.q.BackupSpotsOf(ctx, []string{id})
	if err != nil {
		return db.BackupItem{}, db.BackupSpotsOfRow{}, err
	}
	spots = slices.DeleteFunc(spots, func(s db.BackupSpotsOfRow) bool {
		if place == "" {
			return s.State != spotDone && s.State != spotKept
		}
		return s.Place != place || s.Snapshot == ""
	})
	near := func(s db.BackupSpotsOfRow) int {
		pl, err := p.book.Get(s.Place)
		switch {
		case err != nil:
			return 4
		case p.book.Gone(ctx, pl):
			return 3
		case pl.Kind == places.KindHere:
			return 0
		case pl.Kind == places.KindDisk:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(spots, func(a, b db.BackupSpotsOfRow) int { return near(a) - near(b) })
	if len(spots) == 0 {
		return db.BackupItem{}, db.BackupSpotsOfRow{}, engine.ErrNotFound
	}
	return row, spots[0], nil
}

func (p *Popcan) Restore(ctx context.Context, id, place string) (OwnRestoring, error) {
	it, spot, err := p.sourceOf(ctx, id, place)
	if err != nil {
		return OwnRestoring{}, err
	}
	if it.Thing != ThingPopcan {
		return OwnRestoring{}, ErrNotFound
	}
	if err := p.s.turn(ctx); err != nil {
		return OwnRestoring{}, err
	}
	if err := p.able(ctx); err != nil {
		p.end()
		return OwnRestoring{}, err
	}
	if err := p.clearStaging(); err != nil {
		p.end()
		return OwnRestoring{}, err
	}
	if err := writeNote(p.at(ownLastFile), ownLast{ID: id, Place: spot.Place, Open: true}, p.s.sync, p.s.rename); err != nil {
		p.end()
		return OwnRestoring{}, err
	}
	now := OwnRestoring{ID: id, Place: spot.Place, Step: "copy"}
	p.mu.Lock()
	live := now
	p.restoring = &live
	p.mu.Unlock()
	p.background(func(ctx context.Context) {
		res, err := p.bringBack(ctx, it, spot)
		if err != nil {
			res = OwnRestore{ID: id, Error: TroubleOf(err)}
			p.o.Log.WarnContext(ctx, "a restore was not prepared", "backup", id, "place", spot.Place, "err", err)
		}
		res.Finished = p.s.now().Unix()
		p.mu.Lock()
		p.restoring = nil
		p.mu.Unlock()
		// A server that ends leaves the order open; the next one calls it interrupted.
		if err == nil || p.s.life.Err() == nil {
			p.noteLast(ownLast{OwnRestore: res, Place: spot.Place})
		}
	})
	return now, nil
}

func (p *Popcan) restoreStep(step string) func(engine.Progress) {
	p.mu.Lock()
	if p.restoring != nil {
		p.restoring.Step, p.restoring.Progress = step, nil
	}
	p.mu.Unlock()
	return func(x engine.Progress) {
		pct := percent(x)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.restoring != nil {
			p.restoring.Progress = &pct
		}
	}
}

func (p *Popcan) bringBack(ctx context.Context, it db.BackupItem, spot db.BackupSpotsOfRow) (OwnRestore, error) {
	p.doing(ctx, BackupWork{Kind: "restore", Backup: it.ID, Place: spot.Place})
	ctx, leave, err := p.claim(ctx, spot.Place)
	if err != nil {
		return OwnRestore{}, err
	}
	defer leave()
	row, err := p.q.BackupAreaGet(ctx, spot.AreaID)
	if err != nil {
		return OwnRestore{}, err
	}
	if err := p.with(ctx, &row, false, func(a engine.Area) error {
		b, err := p.eng.Read(ctx, a, spot.Snapshot, nameManifest, maxManifest)
		if err != nil {
			return err
		}
		m, err := readManifest(b)
		if err == nil && m.ID != it.ID {
			err = ErrArchive
		}
		return err
	}); err != nil {
		return OwnRestore{}, err
	}
	p.step("manifest read")
	if free := p.s.freeBytes(); free > 0 && free < it.Size+spare {
		return OwnRestore{}, errNoRoom
	}
	res := OwnRestore{ID: it.ID, NeedsRestart: true}
	res.Copy, res.CopySkipped = p.copyFirst(ctx, it.Size)
	p.step("copied first")
	if err := p.fetch(ctx, &row, it, spot); err != nil {
		_ = os.RemoveAll(p.at(dirPart))
		if res.Copy != "" {
			_, _ = p.q.BackupItemGo(context.WithoutCancel(ctx), res.Copy)
		}
		return OwnRestore{}, err
	}
	return res, nil
}

// copyFirst backs up what is here now. A restore goes on without it and says why.
func (p *Popcan) copyFirst(ctx context.Context, size int64) (id string, skipped BackupTrouble) {
	if free, need := p.room(ctx); free > 0 && free < need+size {
		return "", TroubleNoSpace
	}
	id, err := p.record(ctx, ThingPopcan, triggerRestore, "")
	if err == nil {
		err = p.make(ctx, id, triggerRestore, false)
	}
	if err != nil {
		return "", TroubleOf(err)
	}
	return id, ""
}

// fetch restores beside the staging, looks at what came, and only then lets it wait for the restart.
func (p *Popcan) fetch(ctx context.Context, row *db.BackupArea, it db.BackupItem, spot db.BackupSpotsOfRow) error {
	p.doing(ctx, BackupWork{Kind: "restore", Backup: it.ID, Place: spot.Place})
	return p.unpack(ctx, it.ID, func(dir string, said func(engine.Progress)) error {
		return p.with(ctx, row, false, func(a engine.Area) error {
			return p.eng.Restore(ctx, a, spot.Snapshot, "", engine.Target{Folder: dir}, said)
		})
	}, nil)
}

// unpack lets get write a backup into a folder. last runs when all is well and nothing waits yet.
func (p *Popcan) unpack(ctx context.Context, id string, get func(dir string, said func(engine.Progress)) error, last func(dir string) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	said := p.restoreStep("read")
	dir := p.at(dirPart)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := get(dir, said); err != nil {
		return err
	}
	p.step("restored")
	p.restoreStep("check")
	m, err := checkTree(dir, p.lim)
	switch {
	case err != nil:
		return err
	case m.ID != id:
		return ErrArchive
	}
	if err := fits(ctx, filepath.Join(dir, nameDB)); err != nil {
		return err
	}
	if apps := cleanApps(m.Apps); len(apps) > 0 {
		b, _ := json.Marshal(apps)
		if err := os.WriteFile(filepath.Join(dir, appsFile), b, 0o600); err != nil {
			return err
		}
	}
	if err := errors.Join(own(dir), syncTree(dir, p.s.sync), ctx.Err()); err != nil {
		return err
	}
	p.step("checked")
	if err := p.clearStaging(); err != nil {
		return err
	}
	if err := errors.Join(p.s.rename(dir, p.s.staging()), p.s.sync(p.s.data)); err != nil {
		return err
	}
	p.step("placed")
	if last != nil {
		if err := last(p.s.staging()); err != nil {
			return errors.Join(err, p.clearStaging())
		}
	}
	if err := p.s.pending(id); err != nil {
		return errors.Join(err, p.clearStaging())
	}
	p.step("pending")
	return nil
}

// own gives the files the rights the server's own have, whatever the backup says.
func own(dir string) error {
	return filepath.WalkDir(dir, func(at string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.Chmod(at, 0o700)
		}
		return os.Chmod(at, 0o600)
	})
}

// clearStaging drops a prepared restore. Its mark goes first, so that no half of it is ever put in place.
func (p *Popcan) clearStaging() error {
	if err := os.Remove(filepath.Join(p.s.staging(), pendingFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Lstat(p.s.staging()); err == nil {
		if err := p.s.sync(p.s.staging()); err != nil {
			return err
		}
	}
	return os.RemoveAll(p.s.staging())
}

func (p *Popcan) CancelRestore(ctx context.Context) error {
	if err := p.s.turn(ctx); err != nil {
		return err
	}
	defer p.kick()
	defer p.end()
	p.mu.Lock()
	last := p.last
	p.last = nil
	p.mu.Unlock()
	if last != nil && last.NeedsRestart && last.Copy != "" {
		if _, err := p.q.BackupItemGo(ctx, last.Copy); err != nil {
			return err
		}
	}
	err := errors.Join(p.clearStaging(), os.RemoveAll(p.at(ownLastFile)), os.RemoveAll(p.at(waitingApps)), p.keys.giveBack())
	if err == nil && last != nil && last.NeedsRestart && p.o.Dropped != nil {
		p.o.Dropped()
	}
	return err
}

// ownRows are the lists of Popcan's own backups across a restore, which would bring back older ones.
type ownRows struct {
	Items []db.BackupItem `json:"items"`
	Areas []db.BackupArea `json:"areas"`
	Spots []db.BackupSpot `json:"spots"`
	Plans []db.BackupPlan `json:"plans,omitempty"`
	// Apps are the apps of the phone that were put back alone. The phone and what it may still have to get back stay.
	Apps []db.BackupPart `json:"apps,omitempty"`
}

func ownRowsOf(ctx context.Context, q *db.Queries) *ownRows {
	var o ownRows
	var errs [3]error
	o.Items, errs[0] = q.BackupItemsAll(ctx, maxRows)
	things, err := thingsOf(ctx, q)
	if err != nil {
		return nil
	}
	for _, thing := range things {
		rows, err := q.BackupAreasAll(ctx, thing)
		if err != nil {
			return nil
		}
		o.Areas = append(o.Areas, rows...)
		if plan, err := q.BackupPlanGet(ctx, thing); err == nil {
			o.Plans = append(o.Plans, plan)
		}
	}
	o.Spots, errs[1] = q.BackupSpotsAll(ctx)
	o.Apps, errs[2] = q.BackupPartsAll(ctx, maxRows)
	o.Apps = slices.DeleteFunc(o.Apps, func(r db.BackupPart) bool { return r.Kind != partApp })
	if errors.Join(errs[:]...) != nil {
		return nil
	}
	return &o
}

func (o *ownRows) put(ctx context.Context, q *db.Queries) error {
	restored, err := q.BackupItemsAll(ctx, maxRows)
	if err != nil {
		return err
	}
	pins := map[string]int64{}
	for _, r := range restored {
		pins[r.ID] = r.Pinned
	}
	if err := errors.Join(q.BackupItemsClear(ctx), q.BackupAreasClear(ctx)); err != nil {
		return err
	}
	items, areas := map[string]bool{}, map[string]bool{}
	for _, r := range o.Items {
		items[r.ID] = true
		if err := q.BackupItemPut(ctx, db.BackupItemPutParams{
			ID: r.ID, Thing: r.Thing, Trigger: r.Trigger, Status: r.Status, CreatedAt: r.CreatedAt, FinishedAt: r.FinishedAt, Size: r.Size, Added: r.Added,
			Unread: r.Unread, Parts: r.Parts, Contents: r.Contents, Error: r.Error, Label: r.Label, Peer: r.Peer, Image: r.Image,
		}); err != nil {
			return err
		}
		if was, ok := pins[r.ID]; ok && r.Pinned == pinnedFound {
			r.Pinned = was
		}
		if r.Pinned != 0 {
			if _, err := q.BackupItemPin(ctx, db.BackupItemPinParams{Pinned: r.Pinned, ID: r.ID}); err != nil {
				return err
			}
		}
	}
	for _, r := range o.Areas {
		areas[r.ID] = true
		if err := q.BackupAreaPut(ctx, db.BackupAreaPutParams(r)); err != nil {
			return err
		}
	}
	for _, r := range o.Spots {
		if !items[r.BackupID] || !areas[r.AreaID] {
			continue
		}
		if err := q.BackupSpotPut(ctx, db.BackupSpotPutParams(r)); err != nil {
			return err
		}
	}
	// A server without a plan of its own has just moved here and goes on with the one in the backup.
	for _, plan := range o.Plans {
		if err := q.BackupPlanPut(ctx, db.BackupPlanPutParams(plan)); err != nil {
			return err
		}
	}
	return putParts(ctx, q, o.Apps)
}
