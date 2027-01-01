package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// areaOld is only read from. areaLeft is given up and goes as soon as its place lets it, areaParted once a new backup
	// lies in its place.
	areaOld    = 1
	areaLeft   = 2
	areaParted = 3

	spotWaiting = "waiting"
	spotDone    = "done"
	spotFailed  = "failed"
	spotDamaged = "damaged"
	spotKept    = "kept"

	itemRunning  = "running"
	itemDone     = "done"
	itemFailed   = "failed"
	itemDeleting = "deleting"

	// pinnedFound keeps a backup this database did not know, from a move, a reset or a place that was added again: no
	// rule thins it out before the owner has seen it.
	pinnedFound = 2

	tagID      = "popcan.id:"
	tagWhy     = "popcan.why:"
	tagFormat  = "popcan.format:3"
	writerKeys = "popcan-writer-"
	keyName    = "popcan"
)

func (p *Popcan) areas(ctx context.Context) ([]db.BackupArea, error) {
	var out []db.BackupArea
	things, err := p.things(ctx)
	if err != nil {
		return nil, err
	}
	for _, thing := range things {
		rows, err := p.q.BackupAreasAll(ctx, thing)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

func (p *Popcan) put(ctx context.Context, row *db.BackupArea) error {
	return p.q.BackupAreaPut(context.WithoutCancel(ctx), db.BackupAreaPutParams(*row))
}

// opensWith is the key an area opens with. A second one stands after it while the area opens with the key before too.
func opensWith(row *db.BackupArea) string {
	id, _, _ := strings.Cut(row.OpensWith, "+")
	return id
}

func (p *Popcan) door(ctx context.Context, row *db.BackupArea, text, hint string) (engine.Area, error) {
	pl, err := p.book.Get(row.Place)
	if err != nil {
		return engine.Area{}, err
	}
	return p.book.Area(ctx, pl, row.Name, engine.NewSecret(text), hint)
}

// with runs f on an area, notes how the place is and tells the owner when it turned bad.
func (p *Popcan) with(ctx context.Context, row *db.BackupArea, write bool, f func(engine.Area) error) error {
	err := p.open(ctx, row, write, f)
	if p.pulled(ctx, row.Place, err) {
		err = engine.ErrPlaceGone
	}
	p.engine(err)
	return p.note(ctx, row, err)
}

func (p *Popcan) open(ctx context.Context, row *db.BackupArea, write bool, f func(engine.Area) error) error {
	keys, err := p.keys.read()
	if err != nil {
		return err
	}
	text, known := keys.text(opensWith(row))
	hint := row.Hint
	if !known {
		if text, hint, err = p.probe(ctx, row, keys); err != nil {
			return err
		}
	}
	for range 2 {
		a, err := p.door(ctx, row, text, hint)
		if err != nil {
			return err
		}
		if err := p.admit(ctx, row, a, write); err != nil && !errors.Is(err, engine.ErrKey) {
			return err
		} else if err == nil {
			err = f(a)
			switch {
			case errors.Is(err, engine.ErrInterrupted), errors.Is(err, engine.ErrMemory):
				p.mark(p.unlocked, row.ID, false)
				return err
			case errors.Is(err, engine.ErrLocked) && ctx.Err() == nil:
				p.mark(p.unlocked, row.ID, false)
				continue
			case !errors.Is(err, engine.ErrKey):
				return err
			}
		}
		if text, hint, err = p.probe(ctx, row, keys); err != nil {
			return err
		}
	}
	return engine.ErrLocked
}

// admit puts lost key files back, looks who writes there, and takes the locks away an earlier run of this server left.
func (p *Popcan) admit(ctx context.Context, row *db.BackupArea, a engine.Area, write bool) error {
	if a.Reach.Folder != "" {
		back, err := p.book.MendKeys(a)
		if err != nil && !errors.Is(err, engine.ErrNoArea) {
			return err
		}
		if len(back) > 0 && !strings.Contains(row.OpensWith, "+") {
			p.tell(ctx, Notice{Place: row.Place, Mended: true})
		}
	}
	if !write && p.marked(p.unlocked, row.ID) {
		return nil
	}
	err := p.book.Hold(ctx, p.eng, a)
	if errors.Is(err, places.ErrTaken) && !write {
		return nil
	}
	if err != nil || p.marked(p.unlocked, row.ID) {
		return err
	}
	if err := p.eng.Unlock(ctx, a); err != nil {
		return err
	}
	p.mark(p.unlocked, row.ID, true)
	return nil
}

// probe looks which of the known keys opens an area, after a change that was cut or a restore.
func (p *Popcan) probe(ctx context.Context, row *db.BackupArea, keys keyState) (text, hint string, err error) {
	for _, text := range append([]string{keys.Key}, keys.Old...) {
		a, err := p.door(ctx, row, text, "")
		if err != nil {
			return "", "", err
		}
		all, err := p.eng.Keys(ctx, a)
		if errors.Is(err, engine.ErrKey) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		row.OpensWith, row.Hint = keyID(text), current(all)
		if text == keys.Key && len(keys.Old) > 0 {
			row.OpensWith += "+"
		}
		return text, row.Hint, p.put(ctx, row)
	}
	return "", "", engine.ErrKey
}

func current(all []engine.Key) string {
	for _, k := range all {
		if k.Current {
			return k.ID
		}
	}
	return ""
}

// limitedMost is how long a limit of a cloud may last before the owner hears of it. A limit of a day passes by itself.
const limitedMost = 3 * 24 * time.Hour

// passing are troubles that say nothing about the place.
func passing(t BackupTrouble) bool {
	return slices.Contains([]BackupTrouble{TroubleInterrupted, TroubleEngine, TroubleFailed, TroubleLocked, TroubleTooLarge, TroubleOlder, TroubleNewer, TroublePlaces}, t)
}

// fitted says that a place had room for new data. Nothing less shows that it is not full any more.
func fitted(row *db.BackupArea) {
	if row.Error == string(TroubleNoSpace) {
		row.Error, row.Since = "", 0
	}
}

func (p *Popcan) note(ctx context.Context, row *db.BackupArea, err error) error {
	if err == nil || errors.Is(err, engine.ErrPartly) {
		row.LastOk = p.s.now().UnixMilli()
		p.mark(p.limited, row.ID, false)
		if row.Error != string(TroubleDamaged) && row.Error != string(TroubleNoSpace) {
			row.Error, row.Since = "", 0
		}
		return errors.Join(err, p.put(ctx, row))
	}
	if errors.Is(err, engine.ErrElsewhere) && errors.Is(err, engine.ErrDamaged) {
		// It is only the word of the other machine, so this one looks for itself.
		p.mark(p.suspect, row.ID, true)
	}
	t := TroubleOf(err)
	if t == TroubleLimited && row.Error == string(t) && p.s.now().Sub(time.UnixMilli(row.Since)) >= limitedMost && !p.marked(p.limited, row.ID) {
		p.mark(p.limited, row.ID, true)
		p.tell(ctx, Notice{Place: row.Place, Why: t})
	}
	disk := t == TroubleAway && p.gone(ctx, row.Place)
	if ctx.Err() != nil || disk && p.idle(ctx, row.Place) || passing(t) || errors.Is(err, engine.ErrElsewhere) || errors.Is(err, engine.ErrNotFound) || errors.Is(err, places.ErrNotFound) || string(t) == row.Error {
		return err
	}
	if row.Error == string(TroubleDamaged) && (t == TroubleAway || t == TroubleSlow || t == TroubleLimited) {
		return err
	}
	row.Error, row.Since = string(t), p.s.now().UnixMilli()
	// The disks tell themselves that one is away.
	if !disk && t != TroubleDamaged && t != TroubleLimited && !p.saidOf(ctx, row, t) {
		p.tell(ctx, Notice{Place: row.Place, Why: t})
	}
	return errors.Join(err, p.put(ctx, row))
}

// saidOf says that the owner heard of this trouble already by another area of the place.
func (p *Popcan) saidOf(ctx context.Context, row *db.BackupArea, t BackupTrouble) bool {
	all, err := p.areas(ctx)
	return err == nil && slices.ContainsFunc(all, func(a db.BackupArea) bool {
		return a.Place == row.Place && a.ID != row.ID && a.Error == string(t)
	})
}

// areaIn answers the area new backups in a place go to and makes the first one. An area that was there and is gone is
// never made again by itself: that would hide the loss.
func (p *Popcan) areaIn(ctx context.Context, thing, place string) (db.BackupArea, error) {
	pl, err := p.book.Get(place)
	if err != nil {
		return db.BackupArea{}, err
	}
	all, err := p.areas(ctx)
	if err != nil {
		return db.BackupArea{}, err
	}
	for _, a := range all {
		if a.Thing == thing && a.Place == place && a.Old == 0 {
			return a, nil
		}
	}
	keys, err := p.keys.read()
	if err != nil {
		return db.BackupArea{}, err
	}
	name := p.freeName(all, thing, place, false)
	for {
		a, err := p.book.Area(ctx, pl, name, keys.secret(), "")
		if err != nil {
			return db.BackupArea{}, err
		}
		like, err := p.like(ctx, all, thing, place)
		if err != nil {
			return db.BackupArea{}, err
		}
		err = p.eng.Init(ctx, a, like)
		p.engine(err)
		p.step("made")
		fresh := name != nameOf(thing)
		if errors.Is(err, engine.ErrBegun) && !fresh {
			name = p.freeName(all, thing, place, true)
			continue
		}
		if err != nil && !errors.Is(err, engine.ErrExists) {
			return db.BackupArea{}, err
		}
		got, err := p.eng.Keys(ctx, a)
		if errors.Is(err, engine.ErrKey) && !fresh {
			name = p.freeName(all, thing, place, true)
			continue
		}
		if err != nil {
			return db.BackupArea{}, err
		}
		return p.enter(ctx, thing, places.Place{ID: place}, name, current(got), false)
	}
}

// like is the area copies to a new one come from, so that both share data.
func (p *Popcan) like(ctx context.Context, all []db.BackupArea, thing, place string) (*engine.Area, error) {
	from := func(ok func(a db.BackupArea) bool) int {
		return slices.IndexFunc(all, func(a db.BackupArea) bool {
			return a.Thing == thing && a.Place != place && a.Old == 0 && a.Error == "" && ok(a)
		})
	}
	i := from(func(a db.BackupArea) bool { return a.Place == places.Here })
	if i < 0 && isApp(thing) {
		i = from(func(a db.BackupArea) bool { return p.onDisk(a.Place) && !p.gone(ctx, a.Place) })
	}
	if i < 0 || place == places.Here && !isApp(thing) {
		return nil, nil
	}
	a, err := p.peek(ctx, &all[i])
	return &a, err
}

func (p *Popcan) freeName(all []db.BackupArea, thing, place string, fresh bool) string {
	if !fresh && !slices.ContainsFunc(all, func(a db.BackupArea) bool { return a.Place == place && a.Name == nameOf(thing) }) {
		return nameOf(thing)
	}
	return nameOf(thing) + ends(thing) + ids.New("")[:4]
}

// enter lists an area that is there and opens with the present key.
func (p *Popcan) enter(ctx context.Context, thing string, pl places.Place, name, hint string, keepsAll bool) (db.BackupArea, error) {
	keys, err := p.keys.read()
	if err != nil {
		return db.BackupArea{}, err
	}
	now := p.s.now().UnixMilli()
	row := db.BackupArea{ID: ids.New("ba_"), Thing: thing, Place: pl.ID, Name: name, Hint: hint, OpensWith: keys.id(), LastOk: now, PrunedAt: now}
	if keepsAll {
		row.KeepsAll = 1
	}
	if err := p.put(ctx, &row); err != nil {
		return db.BackupArea{}, err
	}
	return row, p.guard(ctx, &row)
}

// guard keeps copies of the key files of an area in a folder.
func (p *Popcan) guard(ctx context.Context, row *db.BackupArea) error {
	keys, err := p.keys.read()
	if err != nil {
		return err
	}
	text, _ := keys.text(opensWith(row))
	a, err := p.door(ctx, row, text, row.Hint)
	if err != nil || a.Reach.Folder == "" {
		return err
	}
	all, err := p.eng.Keys(ctx, a)
	if err != nil {
		return err
	}
	var keep []string
	for _, k := range all {
		keep = append(keep, k.ID)
	}
	if err := p.book.GuardKeys(a, keep); err != nil && !errors.Is(err, engine.ErrNoArea) {
		return err
	}
	return nil
}

// find lists areas on this server no row names, after a reset or a database that was lost.
func (p *Popcan) find(ctx context.Context) error {
	dirs, err := os.ReadDir(AreasDir(p.s.data))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	all, err := p.areas(ctx)
	if err != nil {
		return err
	}
	keys, err := p.keys.read()
	if err != nil {
		return err
	}
	for _, d := range dirs {
		thing := thingOf(d.Name())
		if !d.IsDir() || thing == "" ||
			slices.ContainsFunc(all, func(a db.BackupArea) bool { return a.Place == places.Here && a.Name == d.Name() }) {
			continue
		}
		row := db.BackupArea{ID: ids.New("ba_"), Thing: thing, Place: places.Here, Name: d.Name(), PrunedAt: p.s.now().UnixMilli()}
		if slices.ContainsFunc(all, func(a db.BackupArea) bool { return a.Thing == thing && a.Place == places.Here && a.Old == 0 }) {
			row.Old = areaOld
		}
		_, _, err := p.probe(ctx, &row, keys)
		if errors.Is(err, engine.ErrNoArea) || errors.Is(err, engine.ErrKey) {
			continue
		}
		if err != nil {
			return err
		}
		all = append(all, row)
	}
	p.setFound(true)
	return p.forgetPlaces(ctx)
}

func backupOf(x engine.Snapshot) (id string, ok bool) {
	for _, t := range x.Tags {
		if id, ok := strings.CutPrefix(t, tagID); ok && ids.Valid(id, idPrefix) {
			return id, true
		}
	}
	return "", false
}

// look makes the list say what lies in an area. The area is right: a restored or lost database knows less.
func (p *Popcan) look(ctx context.Context, row *db.BackupArea) error {
	err := p.with(ctx, row, false, func(a engine.Area) error {
		err := p.read(ctx, row, a)
		if err == nil && row.Bytes == 0 {
			p.mark(p.unsized, row.ID, true)
		}
		return err
	})
	if err != nil {
		return err
	}
	p.mark(p.looked, row.ID, true)
	if isApp(row.Thing) {
		p.tellComing(ctx)
	}
	if row.Old != 0 {
		return nil
	}
	plan, err := p.planOf(ctx, row.Thing)
	if err != nil {
		return err
	}
	for _, place := range plan.Places {
		if err := p.bringNewest(ctx, row.Thing, place); err != nil {
			return err
		}
	}
	return nil
}

// size is apart from the look, which others wait for.
func (p *Popcan) size(ctx context.Context, row *db.BackupArea) error {
	return p.with(ctx, row, false, func(a engine.Area) error {
		p.measure(ctx, row, a)
		if ctx.Err() == nil {
			p.mark(p.unsized, row.ID, false)
		}
		return ctx.Err()
	})
}

func (p *Popcan) read(ctx context.Context, row *db.BackupArea, a engine.Area) error {
	snaps, err := p.eng.List(ctx, a)
	if err != nil {
		return err
	}
	return p.know(ctx, row, a, snaps)
}

// know lists what lies in an area.
func (p *Popcan) know(ctx context.Context, row *db.BackupArea, a engine.Area, snaps []engine.Snapshot) error {
	if err := p.settleThing(ctx, row, snaps); err != nil {
		return err
	}
	spots, err := p.q.BackupSpotsIn(ctx, row.ID)
	if err != nil {
		return err
	}
	known, there := map[string]db.BackupSpot{}, map[string]bool{}
	for _, s := range spots {
		known[s.BackupID] = s
	}
	for _, x := range slices.Backward(snaps) {
		id, ok := backupOf(x)
		if !ok || there[id] {
			continue
		}
		there[id] = true
		it, err := p.q.BackupItemGet(ctx, id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		spot := known[id]
		lists := err == nil && (it.Status == itemDone || it.Status == itemDeleting)
		if lists && spot.Snapshot == x.ID && spot.State != spotWaiting && spot.State != spotFailed {
			continue
		}
		spot = db.BackupSpot{BackupID: id, AreaID: row.ID, Snapshot: x.ID, State: spotDone, At: p.s.now().UnixMilli()}
		if lists {
			if err := p.q.BackupSpotPut(ctx, db.BackupSpotPutParams(spot)); err != nil {
				return err
			}
			continue
		}
		stranger := err != nil
		var found db.BackupItemPutParams
		switch {
		case isApp(row.Thing):
			found, err = appItem(row.Thing, id, x), nil
		case row.Thing == ThingPhone:
			found = phoneItem(id, x)
			// The server ended while the phone was read, and nobody knows whether it stayed off until the end of that.
			if !stranger {
				found.Status = itemDeleting
			}
			err = nil
		default:
			found, err = p.itemOf(ctx, a, x, id)
		}
		if errors.Is(err, engine.ErrNotFound) || errors.Is(err, engine.ErrTooLarge) || errors.Is(err, ErrArchive) || errors.Is(err, ErrNewer) {
			continue
		}
		if err != nil {
			return err
		}
		if err := p.tx(ctx, func(q *db.Queries) error {
			if err := errors.Join(q.BackupItemPut(ctx, found), q.BackupSpotPut(ctx, db.BackupSpotPutParams(spot))); err != nil || !stranger {
				return err
			}
			_, err := q.BackupItemPin(ctx, db.BackupItemPinParams{Pinned: pinnedFound, ID: id})
			return err
		}); err != nil {
			return err
		}
	}
	return p.tx(ctx, func(q *db.Queries) error {
		for _, s := range spots {
			if there[s.BackupID] || s.State == spotWaiting || s.State == spotFailed {
				continue
			}
			if _, err := q.BackupSpotDelete(ctx, db.BackupSpotDeleteParams{BackupID: s.BackupID, AreaID: row.ID}); err != nil {
				return err
			}
		}
		_, err := q.BackupItemsLost(ctx, row.Thing)
		return err
	})
}

// itemOf is the row of a backup nothing here knows, from what its manifest says.
func (p *Popcan) itemOf(ctx context.Context, a engine.Area, x engine.Snapshot, id string) (db.BackupItemPutParams, error) {
	b, err := p.eng.Read(ctx, a, x.ID, nameManifest, maxManifest)
	if err != nil {
		return db.BackupItemPutParams{}, err
	}
	m, err := readManifest(b)
	if err != nil {
		return db.BackupItemPutParams{}, err
	}
	if m.ID != id {
		return db.BackupItemPutParams{}, ErrArchive
	}
	return itemRow(m, x), nil
}

func itemRow(m Manifest, x engine.Snapshot) db.BackupItemPutParams {
	m = m.clean()
	why := m.Trigger
	if !slices.Contains([]string{triggerManual, triggerSchedule, triggerRestore}, why) {
		why = triggerManual
	}
	parts, _ := json.Marshal(m.Parts)
	contents, _ := json.Marshal(m.Contents)
	return db.BackupItemPutParams{
		ID: m.ID, Thing: ThingPopcan, Trigger: why, Status: itemDone, CreatedAt: max(m.Created, 0), FinishedAt: max(x.At.UnixMilli(), m.Created),
		Size: max(x.Size, 0), Added: max(x.Added, 0), Unread: int64(max(x.Unread, 0)), Parts: string(parts), Contents: string(contents), Peer: noPeer,
	}
}

// measure notes what an area takes: its files in a folder, elsewhere what the engine counts.
func (p *Popcan) measure(ctx context.Context, row *db.BackupArea, a engine.Area) {
	if a.Reach.Folder == "" {
		if n, err := p.eng.Size(ctx, a); err == nil {
			row.Bytes = n
		} else if ctx.Err() == nil {
			p.o.Log.WarnContext(ctx, "how much the backups in a place take is not known", "place", row.Place, "err", err)
		}
		return
	}
	row.Bytes = 0
	_ = filepath.WalkDir(a.Reach.Folder, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // what cannot be read is not counted
		}
		if st, err := d.Info(); err == nil && d.Type().IsRegular() {
			row.Bytes += st.Size()
		}
		return nil
	})
}

// leave deletes an area that was given up, or everything in it where only that is possible.
func (p *Popcan) leave(ctx context.Context, row *db.BackupArea) error {
	ctx, free, err := p.sole(ctx, row.ID, true)
	if err != nil {
		return err
	}
	defer free()
	p.doing(ctx, BackupWork{Kind: "delete", Place: row.Place})
	keys, err := p.keys.read()
	if err != nil {
		return err
	}
	a, err := p.door(ctx, row, keys.Key, "")
	if err != nil {
		return p.note(ctx, row, err)
	}
	stays := false
	switch _, known := keys.text(opensWith(row)); {
	case a.Reach.Folder == "" && !known:
		stays = true
	case a.Reach.Folder != "":
		err = os.RemoveAll(a.Reach.Folder)
		if row.Place != places.Here && (errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS)) {
			stays, err = true, nil
		}
	default:
		err = p.with(ctx, row, true, func(a engine.Area) error {
			err := p.empty(ctx, a)
			if errors.Is(err, engine.ErrDamaged) {
				err = p.emptyDamaged(ctx, a)
			}
			if stays = errors.Is(err, engine.ErrRefused); stays {
				return nil
			}
			return err
		})
	}
	if err != nil {
		return err
	}
	p.step("left")
	if stays {
		p.tell(ctx, Notice{Place: row.Place, Kept: true})
	}
	if err := p.drop(ctx, row); err != nil {
		return err
	}
	return p.settle(ctx)
}

func (p *Popcan) empty(ctx context.Context, a engine.Area) error {
	snaps, err := p.eng.List(ctx, a)
	if err != nil {
		return err
	}
	var all []string
	for _, x := range snaps {
		all = append(all, x.ID)
	}
	if len(all) > 0 {
		if err := p.eng.Forget(ctx, a, all); err != nil {
			return err
		}
	}
	return p.eng.Prune(ctx, a)
}

// emptyDamaged empties an area some of whose files are broken. One that cannot be mended stays there, as in a place that
// lets nothing go.
func (p *Popcan) emptyDamaged(ctx context.Context, a engine.Area) error {
	rep, err := p.eng.Check(ctx, a, 0, 0)
	if errors.Is(err, engine.ErrDamaged) {
		err = p.eng.Repair(ctx, a, rep)
	}
	if err == nil {
		err = p.empty(ctx, a)
	}
	if errors.Is(err, engine.ErrDamaged) {
		return engine.ErrRefused
	}
	return err
}

// drop takes an area from the list with what the list said of it.
func (p *Popcan) drop(ctx context.Context, row *db.BackupArea) error {
	if err := p.tx(ctx, func(q *db.Queries) error {
		if _, err := q.BackupAreaDelete(ctx, row.ID); err != nil {
			return err
		}
		_, err := q.BackupItemsLost(ctx, row.Thing)
		return err
	}); err != nil {
		return err
	}
	return p.book.DropKeys(row.Name + "-" + row.Place)
}
