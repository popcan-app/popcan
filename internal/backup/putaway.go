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

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// noteErased names the folders of copies that go with "Erase everything": those of apps that were put away.
const noteErased = "erased.json"

type erasedAreas struct {
	Areas []string `json:"areas"`
}

// PutAwayApp keeps the copies of an app under another name from now on, all of them, where they lie. No rule thins them out
// there. in are the places its file chose; those the owner chose come before them, and none means those of Popcan itself. It answers the plan of before.
func (p *Popcan) PutAwayApp(ctx context.Context, q *db.Queries, app, name string, in []string) (string, error) {
	was := ""
	r, err := q.BackupPlanGet(ctx, appThing+app)
	if err == nil {
		b, _ := json.Marshal(r)
		was = string(b)
		var chosen []string
		if _ = json.Unmarshal([]byte(r.Places), &chosen); len(chosen) > 0 {
			in = chosen
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	at, _ := json.Marshal(append([]string{}, in...))
	return was, errors.Join(
		renameApp(ctx, q, app, name),
		q.BackupPlanDelete(ctx, appThing+app),
		q.BackupPlanPut(ctx, db.BackupPlanPutParams{Thing: appThing + name, Preset: presetOff, Cron: defaultCron, Places: string(at)}),
	)
}

// TakeBackApp ends that. plan is what PutAwayApp answered.
func (p *Popcan) TakeBackApp(ctx context.Context, q *db.Queries, name, app, plan string) error {
	if err := errors.Join(renameApp(ctx, q, name, app), q.BackupPlanDelete(ctx, appThing+name)); err != nil || plan == "" {
		return err
	}
	var r db.BackupPlan
	if err := json.Unmarshal([]byte(plan), &r); err != nil {
		return err
	}
	r.Thing = appThing + app
	return q.BackupPlanPut(ctx, db.BackupPlanPutParams(r))
}

func renameApp(ctx context.Context, q *db.Queries, from, to string) error {
	before, after := appThing+from, appThing+to
	all, err := q.BackupAreasAll(ctx, before)
	for _, a := range all {
		// One that is given up belongs to an app of before.
		if err == nil && a.Old != areaLeft {
			_, err = q.BackupAreaThing(ctx, db.BackupAreaThingParams{Thing: after, ID: a.ID})
		}
	}
	return errors.Join(err, q.BackupItemsRename(ctx, db.BackupItemsRenameParams{After: after, Before: before}))
}

// putAwayIn is the thing of an area that is named after an app and has the last copy of one that was put away as its newest.
// The name of a folder does not change when its app is put away, and a database that came from a backup knows no areas.
func putAwayIn(ctx context.Context, q *db.Queries, thing string, snaps []engine.Snapshot) (string, error) {
	app, ok := strings.CutPrefix(thing, appThing)
	if _, away := spec.AwayIn(app); !ok || away || !spec.ValidApp(app) || len(snaps) == 0 {
		return thing, nil
	}
	newest := slices.MaxFunc(snaps, func(a, b engine.Snapshot) int { return a.At.Compare(b.At) })
	id, ok := backupOf(newest)
	if !ok {
		return thing, nil
	}
	away, err := q.ServerAppAwayOfCopy(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return thing, nil
	}
	if err != nil {
		return "", err
	}
	return appThing + spec.AwayOf(away), nil
}

// settleThing has an area say what it is of by now: its app may have been put away or brought back since the row was read, or
// the area was only just found by its name.
func (p *Popcan) settleThing(ctx context.Context, row *db.BackupArea, snaps []engine.Snapshot) error {
	if now, err := p.q.BackupAreaGet(ctx, row.ID); err == nil {
		row.Thing = now.Thing
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	thing, err := putAwayIn(ctx, p.q, row.Thing, snaps)
	if err != nil || thing == row.Thing {
		return err
	}
	all, err := p.q.BackupAreasAll(ctx, thing)
	if err != nil {
		return err
	}
	row.Thing = thing
	if !slices.ContainsFunc(all, func(a db.BackupArea) bool { return a.Place == row.Place && a.Old == 0 }) {
		row.Old = 0
	}
	if _, err := p.q.BackupAreaThing(ctx, db.BackupAreaThingParams{Thing: thing, ID: row.ID}); err != nil {
		return err
	}
	return p.put(ctx, row)
}

// NoteErased writes down which folders on this server have copies of apps that were put away and of their buckets, before the
// database is emptied. Nothing else has these apps any more, so "Erase everything" takes them with it.
func (p *Popcan) NoteErased(ctx context.Context) error {
	all, err := p.areas(ctx)
	if err != nil {
		return err
	}
	buckets, err := p.q.StorageBuckets(ctx)
	if err != nil {
		return err
	}
	files := map[string]bool{}
	for _, b := range buckets {
		if _, away := spec.AwayIn(b.App); away {
			files[appThing+spec.BucketOf(b.Name)] = true
		}
	}
	at, x := p.at(dirBackups, noteErased), erasedAreas{}
	for _, a := range all {
		if _, away := spec.AwayIn(strings.TrimPrefix(a.Thing, appThing)); (away || files[a.Thing]) && a.Place == places.Here {
			x.Areas = append(x.Areas, a.Name)
		}
	}
	if err := os.RemoveAll(at); err != nil || len(x.Areas) == 0 {
		return err
	}
	return writeNote(at, x, p.s.sync, p.s.rename)
}

// EraseNoted deletes the folders of NoteErased. It is only called once the database is empty.
func EraseNoted(data string) error {
	root, err := os.OpenRoot(data)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	note := filepath.Join(dirBackups, noteErased)
	b, err := root.ReadFile(note)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var x erasedAreas
	_ = json.Unmarshal(b, &x)
	below, err := filepath.Rel(data, AreasDir(data))
	if err != nil {
		return err
	}
	var errs []error
	for _, name := range x.Areas {
		if thingOf(name) != "" && filepath.Base(name) == name {
			errs = append(errs, root.RemoveAll(filepath.Join(below, name)))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return root.Remove(note)
}
