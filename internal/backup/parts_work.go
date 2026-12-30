package backup

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	partApp   = "app"
	partSkill = "skill"
	partPage  = "page"

	partLooking = "looking"
	partKeeping = "keeping"
	partPutting = "putting"
	partDone    = "done"
	partUndoing = "undoing"
	partUndone  = "undone"
	partFailed  = "failed"

	partPrefix = "bp_"
	dirParts   = "parts"
	dirNew     = "new"
	dirKept    = "kept"
	restPart   = "part"
	mostParts  = 50
	mostSeen   = 4

	// partSpare is what putting one part back leaves free, since the rest of Popcan goes on meanwhile.
	partSpare = 1 << 30
)

var (
	errOtherSigner  = fmt.Errorf("the app here is signed by somebody else: %w", engine.ErrRefused)
	errNotInstalled = fmt.Errorf("the app is not on the phone: %w", engine.ErrNotFound)
	errOlderApp     = fmt.Errorf("the app here is older than its data in the backup: %w", ErrOlder)

	// ErrOldImage answers a phone whose system cannot hand out the data of an app.
	ErrOldImage = fmt.Errorf("the phone needs a newer system for this: %w", engine.ErrRefused)
)

// partsState is what is known of backups that were looked into, and what is needed to put a part back.
type partsState struct {
	mu    sync.Mutex
	code  Workspace
	apps  AppMover
	seen  []*partsSeen
	reads bool
	// looks is the part that is read out of its backup now, stop ends that.
	looks string
	stop  context.CancelFunc
}

type partsSeen struct {
	backup, area string
	err          error
	code         []codePart
	apps         map[string]savedApp
}

// SetWorkspace says where skills and pages are put back.
func (p *Popcan) SetWorkspace(w Workspace) {
	p.parted.mu.Lock()
	defer p.parted.mu.Unlock()
	p.parted.code = w
}

// SetAppMover says how the data of one app leaves the phone and comes back.
func (p *Popcan) SetAppMover(m AppMover) {
	p.parted.mu.Lock()
	defer p.parted.mu.Unlock()
	p.parted.apps = m
}

func (p *Popcan) workspace() Workspace {
	p.parted.mu.Lock()
	defer p.parted.mu.Unlock()
	return p.parted.code
}

func (p *Popcan) mover() AppMover {
	p.parted.mu.Lock()
	defer p.parted.mu.Unlock()
	return p.parted.apps
}

func (p *Popcan) partDir(id string, below ...string) string {
	return filepath.Join(append([]string{p.s.data, dirBackups, dirParts, id}, below...)...)
}

// PartsOf answers at once. What is in a backup is read once in the background, what is here now each time.
func (p *Popcan) PartsOf(ctx context.Context, id, place string) (BackupParts, error) {
	it, spot, err := p.sourceOf(ctx, id, place)
	if err != nil {
		return BackupParts{}, err
	}
	if it.Thing != ThingPopcan && it.Thing != ThingPhone {
		return BackupParts{}, ErrNotFound
	}
	s := p.seenOf(it, spot)
	switch {
	case s == nil:
		return BackupParts{Items: []BackupPart{}, Looks: true}, nil
	case s.err != nil:
		p.unsee(s)
		return BackupParts{}, s.err
	case it.Thing == ThingPhone:
		return BackupParts{Items: p.appParts(ctx, s.apps)}, nil
	}
	items, err := p.codeParts(ctx, it, s.code)
	return BackupParts{Items: items}, err
}

func (p *Popcan) seenOf(it db.BackupItem, spot db.BackupSpotsOfRow) *partsSeen {
	p.parted.mu.Lock()
	defer p.parted.mu.Unlock()
	if i := slices.IndexFunc(p.parted.seen, func(s *partsSeen) bool { return s.backup == it.ID && s.area == spot.AreaID }); i >= 0 {
		return p.parted.seen[i]
	}
	if p.parted.reads {
		return nil
	}
	p.parted.reads = true
	p.s.spawn(func() {
		s := p.see(p.s.life, it, spot)
		p.parted.mu.Lock()
		defer p.parted.mu.Unlock()
		p.parted.reads = false
		if s != nil {
			p.parted.seen = append(p.parted.seen, s)
			p.parted.seen = p.parted.seen[max(len(p.parted.seen)-mostSeen, 0):]
		}
	})
	return nil
}

func (p *Popcan) unsee(s *partsSeen) {
	p.parted.mu.Lock()
	defer p.parted.mu.Unlock()
	p.parted.seen = slices.DeleteFunc(p.parted.seen, func(x *partsSeen) bool { return x == s })
}

// see answers nil while other work on the backups goes on.
func (p *Popcan) see(ctx context.Context, it db.BackupItem, spot db.BackupSpotsOfRow) *partsSeen {
	s := &partsSeen{backup: it.ID, area: spot.AreaID}
	if spot.Place == places.Here {
		if !p.s.shortTurn() {
			return nil
		}
		defer p.end()
		s.err = p.able(ctx)
	} else {
		s.err = p.readied(ctx)
	}
	if errors.Is(s.err, ErrBusy) {
		return nil
	}
	if s.err != nil {
		return s
	}
	s.err = p.reads(ctx, spot, func(a engine.Area) (err error) {
		if it.Thing == ThingPhone {
			s.apps, err = p.savedApps(ctx, a, spot.Snapshot)
		} else {
			s.code, err = p.savedCode(ctx, a, spot.Snapshot)
		}
		return err
	})
	if errors.Is(s.err, ErrBusy) {
		return nil
	}
	return s
}

// reads runs f on the area a backup lies in. The caller has the turn, unless that area is elsewhere.
func (p *Popcan) reads(ctx context.Context, spot db.BackupSpotsOfRow, f func(engine.Area) error) error {
	ctx, leave, err := p.claim(ctx, spot.Place)
	if err != nil {
		return err
	}
	defer leave()
	row, err := p.q.BackupAreaGet(ctx, spot.AreaID)
	if err != nil {
		return err
	}
	return p.with(ctx, &row, false, f)
}

func (p *Popcan) lookIn(ctx context.Context, a engine.Area, snapshot, folder string) ([]engine.Entry, error) {
	l, ok := p.eng.(engine.Looker)
	if !ok {
		return nil, engine.ErrCannotRun
	}
	out, err := l.Look(ctx, a, snapshot, folder, DefaultLimits.Entries)
	if errors.Is(err, engine.ErrNotFound) {
		return nil, nil
	}
	return out, err
}

// fetchPart restores a folder of a backup and answers false when the backup has none of that name. It ends before the
// disk gets full.
func (p *Popcan) fetchPart(ctx context.Context, a engine.Area, snapshot, folder, to string) (bool, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	free := p.s.freeBytes()
	err := p.eng.Restore(ctx, a, snapshot, folder, engine.Target{Folder: to}, func(x engine.Progress) {
		if free > 0 && x.TotalBytes > max(free-partSpare, 0) {
			cancel(errNoRoom)
		}
	})
	switch {
	case errors.Is(context.Cause(ctx), errNoRoom):
		return false, errNoRoom
	case errors.Is(err, engine.ErrNotFound):
		return false, wipe(to)
	}
	return err == nil, err
}

// partWork puts one part back. look touches nothing here, and undo may run again after it was cut.
type partWork interface {
	look(ctx context.Context) error
	keep(ctx context.Context) error
	// put may answer a trouble that leaves the part in place.
	put(ctx context.Context) (BackupTrouble, error)
	undo(ctx context.Context) error
}

func (p *Popcan) partOf(row db.BackupPart, it db.BackupItem, spot db.BackupSpotsOfRow) partWork {
	if row.Kind == partApp {
		return &appWork{p: p, id: row.ID, pkg: row.What, m: p.mover(), it: it, spot: spot}
	}
	return &codeWork{p: p, id: row.ID, kind: row.Kind, what: row.What, w: p.workspace(), it: it, spot: spot}
}

func workOf(r db.BackupPart) BackupPartWork {
	return BackupPartWork{
		ID: r.ID, Backup: r.BackupID, Kind: r.Kind, What: r.What, State: r.State, Error: BackupTrouble(r.Error),
		Created: r.CreatedAt / 1000, Finished: r.FinishedAt / 1000, Kept: r.KeptUntil / 1000, Bytes: r.KeptBytes,
	}
}

func (p *Popcan) PartWorks(ctx context.Context) (BackupPartWorks, error) {
	rows, err := p.q.BackupPartsAll(ctx, mostParts)
	if err != nil {
		return BackupPartWorks{}, err
	}
	out := BackupPartWorks{Items: make([]BackupPartWork, 0, len(rows))}
	for _, r := range rows {
		out.Items = append(out.Items, workOf(r))
	}
	return out, nil
}

func goesOn(state string) bool {
	return slices.Contains([]string{partLooking, partKeeping, partPutting, partUndoing}, state)
}

func (p *Popcan) partGoesOn(ctx context.Context) (bool, error) {
	rows, err := p.q.BackupPartsAll(ctx, maxRows)
	return slices.ContainsFunc(rows, func(r db.BackupPart) bool { return goesOn(r.State) }), err
}

func (p *Popcan) PutPart(ctx context.Context, in BackupPartStart) (BackupPartWork, error) {
	it, spot, err := p.sourceOf(ctx, in.Backup, in.Place)
	if err != nil {
		return BackupPartWork{}, err
	}
	switch {
	case in.Kind == partApp && it.Thing == ThingPhone && deviceapi.ValidPackage(in.What):
		if p.mover() == nil {
			return BackupPartWork{}, errPhoneAway
		}
	case (in.Kind == partSkill || in.Kind == partPage) && it.Thing == ThingPopcan && dataOwner(in.Kind, in.What).Valid():
		if p.workspace() == nil {
			return BackupPartWork{}, ErrInvalid
		}
	default:
		return BackupPartWork{}, ErrNotFound
	}
	if err := p.s.turn(ctx); err != nil {
		return BackupPartWork{}, err
	}
	err = p.able(ctx)
	if err == nil {
		var busy bool
		if busy, err = p.partGoesOn(ctx); busy {
			err = ErrBusy
		}
	}
	row := db.BackupPart{ID: ids.New(partPrefix), BackupID: it.ID, Place: spot.Place, Kind: in.Kind, What: in.What, State: partLooking, CreatedAt: p.s.now().UnixMilli()}
	if err == nil {
		err = p.q.BackupPartAdd(ctx, db.BackupPartAddParams{ID: row.ID, BackupID: row.BackupID, Place: row.Place, Kind: row.Kind, What: row.What, State: row.State, CreatedAt: row.CreatedAt})
	}
	if err != nil {
		p.end()
		return BackupPartWork{}, err
	}
	p.step("part listed")
	if spot.Place != places.Here {
		p.bringFar(row, it, spot)
		return workOf(row), nil
	}
	p.partDoing(ctx, row)
	p.background(func(ctx context.Context) {
		w := p.partOf(row, it, spot)
		look, stop := context.WithCancel(ctx)
		defer stop()
		p.partLooks(row.ID, stop)
		err := looked(look, w)
		p.partLooks("", nil)
		p.bringPart(ctx, row, w, err)
	})
	return workOf(row), nil
}

// bringFar gives the turn of this server back while a part comes from a place elsewhere, which may be slow.
func (p *Popcan) bringFar(row db.BackupPart, it db.BackupItem, spot db.BackupSpotsOfRow) {
	ctx, stop := context.WithCancel(p.s.life)
	p.partLooks(row.ID, stop)
	p.end()
	p.s.spawn(func() {
		defer stop()
		w := p.partOf(row, it, spot)
		err := looked(ctx, w)
		terr := p.turnOfApp(p.s.life)
		p.partLooks("", nil)
		if terr != nil {
			return
		}
		p.partDoing(p.s.life, row)
		p.background(func(ctx context.Context) { p.bringPart(ctx, row, w, err) })
	})
}

func looked(ctx context.Context, w partWork) error {
	err := w.look(ctx)
	if err != nil && ctx.Err() != nil {
		return engine.ErrInterrupted
	}
	return err
}

func (p *Popcan) partLooks(id string, stop context.CancelFunc) {
	p.parted.mu.Lock()
	defer p.parted.mu.Unlock()
	p.parted.looks, p.parted.stop = id, stop
}

func (p *Popcan) isLooking(id string) bool {
	p.parted.mu.Lock()
	defer p.parted.mu.Unlock()
	return p.parted.looks == id
}

func (p *Popcan) partDoing(ctx context.Context, row db.BackupPart) {
	w := BackupWork{Kind: "restore", Backup: row.BackupID, Place: row.Place}
	if row.Kind == partApp {
		w.Thing = ThingPhone
	}
	p.doing(ctx, w)
}

// bringPart goes on after the look of w, which answered err.
func (p *Popcan) bringPart(ctx context.Context, row db.BackupPart, w partWork, err error) {
	p.step("part read")
	if err == nil {
		err = p.partStep(ctx, &row, partKeeping, "")
	}
	if err == nil {
		err = w.keep(ctx)
		p.step("part kept")
	}
	if err == nil {
		err = p.partStep(ctx, &row, partPutting, "")
	}
	if err != nil {
		p.partEnds(ctx, row, partFailed, err)
		return
	}
	p.step("part begins")
	trouble, err := w.put(ctx)
	p.step("part put")
	if err == nil {
		until := p.s.now().Add(PartKept).UnixMilli()
		if err = p.q.BackupPartKept(ctx, db.BackupPartKeptParams{KeptBytes: sizeOf(p.partDir(row.ID, dirKept)), KeptUntil: until, ID: row.ID}); err == nil {
			err = errors.Join(wipe(p.partDir(row.ID, dirNew)), wipe(p.partDir(row.ID, fetchedPre)), p.partStep(ctx, &row, partDone, trouble))
		}
		p.step("part done")
	}
	if err == nil {
		return
	}
	if p.s.life.Err() != nil {
		return
	}
	p.o.Log.WarnContext(ctx, "a part of a backup was not put back", "kind", row.Kind, "part", row.What, "err", err)
	if err := p.partStep(ctx, &row, partUndoing, TroubleOf(err)); err != nil {
		return
	}
	p.goBack(ctx, row, w)
}

func (p *Popcan) partStep(ctx context.Context, row *db.BackupPart, to string, why BackupTrouble) error {
	at := int64(0)
	if !goesOn(to) {
		at = p.s.now().UnixMilli()
	}
	n, err := p.q.BackupPartStep(context.WithoutCancel(ctx), db.BackupPartStepParams{State: to, Error: string(why), FinishedAt: at, ID: row.ID, Was: row.State})
	if err == nil && n == 0 {
		err = ErrNotFound
	}
	if err == nil {
		row.State, row.Error = to, string(why)
	}
	return err
}

// partEnds is the end of work that left everything here as it was. A server that ends leaves it to the next one.
func (p *Popcan) partEnds(ctx context.Context, row db.BackupPart, state string, why error) {
	if p.s.life.Err() != nil {
		return
	}
	trouble := BackupTrouble(row.Error)
	if why != nil {
		trouble = TroubleOf(why)
		p.o.Log.WarnContext(ctx, "a part of a backup was not put back", "kind", row.Kind, "part", row.What, "err", why)
	}
	if err := p.q.BackupPartKept(context.WithoutCancel(ctx), db.BackupPartKeptParams{ID: row.ID}); err != nil {
		p.o.Log.WarnContext(ctx, "a part that ended is still listed as kept", "err", err)
	}
	if err := p.partStep(ctx, &row, state, trouble); err != nil {
		p.o.Log.WarnContext(ctx, "the end of a part was not written down", "err", err)
		return
	}
	p.step("part ended")
	if err := wipe(p.partDir(row.ID)); err != nil {
		p.o.Log.WarnContext(ctx, "files of a part stay", "err", err)
	}
}

// goBack puts back what was here before. What it cannot do now is tried again later.
func (p *Popcan) goBack(ctx context.Context, row db.BackupPart, w partWork) {
	err := w.undo(ctx)
	if p.s.life.Err() != nil {
		return
	}
	p.rested(restPart, err)
	if err != nil {
		p.o.Log.WarnContext(ctx, "what was here before a part of a backup is not back yet", "kind", row.Kind, "part", row.What, "err", err)
		return
	}
	p.step("part went back")
	state := partUndone
	if row.Error != "" {
		state = partFailed
	}
	p.partEnds(ctx, row, state, nil)
}

func (p *Popcan) UndoPart(ctx context.Context, id string) (BackupPartWork, error) {
	row, err := p.partRow(ctx, id)
	if err != nil {
		return BackupPartWork{}, err
	}
	if row.State != partDone || row.KeptUntil <= p.s.now().UnixMilli() {
		return BackupPartWork{}, ErrNotFound
	}
	if row.Kind == partApp {
		if p.mover() == nil {
			return BackupPartWork{}, errPhoneAway
		}
		if _, err := p.mover().Installed(ctx); err != nil {
			return BackupPartWork{}, err
		}
	} else if p.workspace() == nil {
		return BackupPartWork{}, ErrInvalid
	}
	if err := p.s.turn(ctx); err != nil {
		return BackupPartWork{}, err
	}
	busy, err := p.partGoesOn(ctx)
	if busy {
		err = ErrBusy
	}
	if err == nil {
		err = p.partStep(ctx, &row, partUndoing, "")
	}
	if err != nil {
		p.end()
		return BackupPartWork{}, err
	}
	p.step("part goes back")
	p.partDoing(ctx, row)
	p.background(func(ctx context.Context) { p.goBack(ctx, row, p.partOf(row, db.BackupItem{}, db.BackupSpotsOfRow{})) })
	return workOf(row), nil
}

func (p *Popcan) partRow(ctx context.Context, id string) (db.BackupPart, error) {
	row, err := p.q.BackupPartGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return row, err
}

func (p *Popcan) DropPart(ctx context.Context, id string) error {
	if _, err := p.partRow(ctx, id); err != nil {
		return err
	}
	p.parted.mu.Lock()
	looks, stop := p.parted.looks == id, p.parted.stop
	p.parted.mu.Unlock()
	if looks {
		stop()
		return nil
	}
	if err := p.s.turn(ctx); err != nil {
		return err
	}
	defer p.end()
	return p.dropPart(ctx, id)
}

func (p *Popcan) dropPart(ctx context.Context, id string) error {
	if _, err := p.q.BackupPartDelete(ctx, id); err != nil {
		return err
	}
	p.step("part dropped")
	return wipe(p.partDir(id))
}

// phoneBackSince says that a backup of the whole phone was put back after at.
func (p *Popcan) phoneBackSince(at int64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.ph.last
	return l != nil && l.Error == "" && l.Finished*1000 > at
}

// putParts makes these the only parts after a restore. What was kept of a skill or a page went with the data around it.
func putParts(ctx context.Context, q *db.Queries, rows []db.BackupPart) error {
	restored, err := q.BackupPartsAll(ctx, maxRows)
	if err != nil {
		return err
	}
	for _, r := range restored {
		if _, err := q.BackupPartDelete(ctx, r.ID); err != nil {
			return err
		}
	}
	for _, r := range rows {
		if err := q.BackupPartAdd(ctx, db.BackupPartAddParams{ID: r.ID, BackupID: r.BackupID, Place: r.Place, Kind: r.Kind, What: r.What, State: r.State, CreatedAt: r.CreatedAt}); err != nil {
			return err
		}
		if err := q.BackupPartKept(ctx, db.BackupPartKeptParams{KeptBytes: r.KeptBytes, KeptUntil: r.KeptUntil, ID: r.ID}); err != nil {
			return err
		}
		if _, err := q.BackupPartStep(ctx, db.BackupPartStepParams{State: r.State, Error: r.Error, FinishedAt: r.FinishedAt, ID: r.ID, Was: r.State}); err != nil {
			return err
		}
	}
	return nil
}

// tidyParts ends what the last server began, tries again what could not go back, and drops what was kept long enough.
// The caller has the turn.
func (p *Popcan) tidyParts(ctx context.Context) error {
	rows, err := p.q.BackupPartsAll(ctx, maxRows)
	if err != nil {
		return err
	}
	now, known := p.s.now(), map[string]bool{}
	var errs []error
	for _, r := range rows {
		known[r.ID] = goesOn(r.State) || r.State == partDone
		if p.isLooking(r.ID) {
			continue
		}
		_, gone := os.Lstat(p.partDir(r.ID))
		switch {
		case r.State == partLooking, r.State == partKeeping:
			r.Error = string(TroubleInterrupted)
			p.partEnds(ctx, r, partFailed, nil)
			continue
		case r.State == partDone && r.Kind == partApp && p.phoneBackSince(r.CreatedAt):
			errs = append(errs, p.dropPart(ctx, r.ID))
			continue
		case goesOn(r.State) && (errors.Is(gone, fs.ErrNotExist) || r.Kind == partApp && p.phoneBackSince(r.CreatedAt)):
			// Nothing was kept here, or the whole phone is of another time now, so nothing can go back.
			p.partEnds(ctx, r, partFailed, nil)
			continue
		case r.State == partPutting:
			if err := p.partStep(ctx, &r, partUndoing, TroubleInterrupted); err != nil {
				errs = append(errs, err)
				continue
			}
		case r.State == partDone && (r.KeptUntil <= now.UnixMilli() || errors.Is(gone, fs.ErrNotExist)),
			!goesOn(r.State) && now.Sub(time.UnixMilli(cmp.Or(r.FinishedAt, r.CreatedAt))) >= PartKept:
			errs = append(errs, p.dropPart(ctx, r.ID))
			continue
		}
		if r.State != partUndoing || p.resting(restPart) {
			continue
		}
		if r.Kind == partApp && p.mover() == nil || r.Kind != partApp && p.workspace() == nil {
			continue
		}
		p.partDoing(ctx, r)
		p.goBack(ctx, r, p.partOf(r, db.BackupItem{}, db.BackupSpotsOfRow{}))
	}
	left, err := os.ReadDir(p.partDir(""))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, err)
	}
	for _, d := range left {
		if !known[d.Name()] {
			errs = append(errs, wipe(p.partDir(d.Name())))
		}
	}
	return errors.Join(errs...)
}

// wipe removes a folder whatever the rights of the folders in it are.
func wipe(dir string) error {
	if os.RemoveAll(dir) == nil {
		return nil
	}
	_ = filepath.WalkDir(dir, func(at string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(at, 0o700) //nolint:gosec // a folder needs its x
		}
		if err != nil {
			return fs.SkipDir
		}
		return nil
	})
	return os.RemoveAll(dir)
}

func sizeOf(dir string) int64 {
	n := int64(0)
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil //nolint:nilerr // what cannot be read is not counted
		}
		if st, err := d.Info(); err == nil {
			n += st.Size()
		}
		return nil
	})
	return n
}
