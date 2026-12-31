package move

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/objects"
)

var (
	// errForeign is a file at the new side the app does not have, while the list that would say whose it is was lost.
	errForeign = errors.New("objects: nobody knows whose file this is")
	errLost    = errors.New("objects: the list of a move is lost")
)

// brought is what a list says of a file of the new side. A loose one may be there as any write of the move left it.
type brought struct {
	name  string
	size  int64
	tag   string
	loose bool
}

func (b brought) is(o objects.Object) bool { return b.loose || o.ETag == b.tag && o.Size == b.size }

const broughtSQL = "SELECT name, size, b_tag, loose <> 0 OR open = 1 FROM names WHERE (b_tag <> '' OR loose <> 0 OR open = 1) AND "

func (t *table) brought(ctx context.Context, where string, args ...any) ([]brought, error) {
	db, err := t.reader()
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, broughtSQL+where, args...)
	if err != nil {
		return nil, failed(ctx, err)
	}
	defer func() { _ = rows.Close() }()
	out := []brought{}
	for rows.Next() {
		var b brought
		if err := rows.Scan(&b.name, &b.size, &b.tag, &b.loose); err != nil {
			return nil, failed(ctx, err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, failed(ctx, err)
	}
	return out, nil
}

// begins notes that a name is about to be written. Nothing is sent when that fails.
func (t *table) begins(name string) error {
	return t.do(context.Background(), "INSERT INTO names (name, todo, open) VALUES (?, 1, 1) ON CONFLICT (name) DO UPDATE SET open = 1", name)
}

func (t *table) refused(name string) error {
	return t.do(context.Background(), "UPDATE names SET open = 0 WHERE name = ?", name)
}

func (t *table) unanswered(name string) error {
	return t.do(context.Background(), "UPDATE names SET open = 0, loose = ? WHERE name = ?", t.now().Add(t.settle).Unix(), name)
}

// forget is called for files that are gone or are of somebody else. A write that may still arrive stays in the list.
func (t *table) forget(ctx context.Context, all []brought) error {
	names := []objects.Object{}
	for _, b := range all {
		names = append(names, objects.Object{Key: b.name})
	}
	return t.many(ctx, func(tx *sql.Tx) error {
		return each(ctx, tx, "UPDATE names SET b_tag = '' WHERE name = ?", names, func(o objects.Object) []any { return []any{o.Key} })
	})
}

// uploading notes an upload in parts before it is asked for, with an empty id until there is one.
func (t *table) uploading(name, id string) error {
	return t.do(context.Background(), "INSERT INTO uploads (name, id) VALUES (?, ?) ON CONFLICT DO NOTHING", name, id)
}

func (t *table) uploaded(u objects.Upload) error {
	return t.do(context.Background(), "DELETE FROM uploads WHERE name = ? AND id = ?", u.Key, u.ID)
}

func (t *table) uploads(ctx context.Context) (map[[2]string]bool, error) {
	db, err := t.reader()
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, "SELECT name, id FROM uploads")
	if err != nil {
		return nil, failed(ctx, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[[2]string]bool{}
	for rows.Next() {
		var u [2]string
		if err := rows.Scan(&u[0], &u[1]); err != nil {
			return nil, failed(ctx, err)
		}
		out[u] = true
	}
	if err := rows.Err(); err != nil {
		return nil, failed(ctx, err)
	}
	return out, nil
}

func (c *copier) begins(name string) error {
	if c.list == nil {
		return nil
	}
	return c.list.begins(name)
}

// failed notes whether a write that failed may still arrive.
func (c *copier) failed(name string, why error) error {
	if c.list == nil {
		return why
	}
	note := c.list.refused
	if errors.Is(why, errDoubt) {
		note = c.list.unanswered
	}
	return errors.Join(why, note(name))
}

func (c *copier) upload(ctx context.Context, name string, o objects.Object) (objects.Upload, error) {
	before := int64(0)
	if c.list != nil {
		var err error
		if before, err = c.list.number(ctx, "SELECT count(*) FROM uploads WHERE name = ? AND id = ''", name); err == nil {
			err = c.list.uploading(name, "")
		}
		if err != nil {
			return objects.Upload{}, err
		}
	}
	u, err := c.to.Upload(ctx, c.to.bucket, name, o)
	if c.list == nil {
		return u, of(sideTo, err)
	}
	if err == nil {
		if err := c.list.uploading(name, u.ID); err != nil {
			return u, err
		}
	} else if errors.Is(c.why(ctx, nil, err), errDoubt) {
		return u, of(sideTo, err)
	}
	if before > 0 {
		return u, of(sideTo, err)
	}
	return u, errors.Join(of(sideTo, err), c.list.uploaded(objects.Upload{Key: name}))
}

// ours says whether a file of the new side is there and from this move, so that it may be deleted.
func (c *copier) ours(ctx context.Context, name string) (bool, error) {
	if c.list == nil {
		return true, nil
	}
	all, err := c.list.brought(ctx, "name = ?", name)
	if err != nil {
		return false, err
	}
	if len(all) > 0 && all[0].loose {
		return true, nil
	}
	o, err := c.to.Head(ctx, c.to.bucket, name)
	if errors.Is(err, objects.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, of(sideTo, err)
	}
	if len(all) > 0 {
		return all[0].is(o), nil
	}
	first, err := c.list.fact(ctx, factFirst)
	if err == nil && first == 0 {
		// It may be one the app deleted meanwhile, which would be back after the switch.
		err = of(sideTo, &stranger{name})
	}
	return false, err
}

// kept opens the list of a move that was stopped. Unlike a move that goes on it never begins a new one.
func (j *job) kept(ctx context.Context) (*table, error) {
	if _, err := os.Stat(j.path()); errors.Is(err, os.ErrNotExist) {
		return nil, errLost
	}
	t := &table{path: j.path(), settle: j.m.times.settle, now: j.m.o.Now, log: j.m.o.Log, writes: map[string]*running{}, claims: map[string]bool{}}
	t.mu.Lock()
	err := t.open(ctx)
	t.mu.Unlock()
	if err != nil {
		return nil, j.lost(ctx, err)
	}
	return t, nil
}

// lost turns an error of the list into errLost when another try would not help.
func (j *job) lost(ctx context.Context, err error) error {
	if ctx.Err() == nil && unreadable(err) {
		return errors.Join(errLost, err)
	}
	return errors.Join(errTable, err)
}

// undo deletes at the new side of a move that was stopped what it brought there, and nothing else.
func (j *job) undo(ctx context.Context, at end) error {
	if !j.data.Began {
		if _, err := j.takeAway(ctx, at, nil); err != nil {
			return err
		}
		return j.cleaned(ctx, "")
	}
	list, err := j.kept(ctx)
	if err != nil {
		return j.undone(ctx, err)
	}
	code, err := j.takeBack(ctx, at, list)
	if e := list.close(true); e != nil {
		j.m.o.Log.Warn("the list of a move was not closed", "err", e)
	}
	if err != nil {
		return j.undone(ctx, err)
	}
	return j.cleaned(ctx, code)
}

func (j *job) takeBack(ctx context.Context, at end, list *table) (code string, err error) {
	first, err := list.fact(ctx, factFirst)
	if err != nil {
		return "", err
	}
	if first == 0 {
		code = "not-trusted"
	}
	early := j.late() > 0
	gone, err := j.takeAway(ctx, at, list)
	if err == nil && !gone && early {
		// A write nobody answered may still come, and the next move to a storage with one bucket gets the same one.
		if !pause(ctx, j.late()) {
			return "", ctx.Err()
		}
		_, err = j.takeAway(ctx, at, list)
	}
	return code, err
}

// undone ends the cleaning when the list is lost: then nobody knows what the move brought, so everything stays.
func (j *job) undone(ctx context.Context, err error) error {
	if errors.Is(err, errTable) {
		err = j.lost(ctx, err)
	}
	if !errors.Is(err, errLost) {
		return err
	}
	j.m.o.Log.Error("what a stopped move copied stays, since its list is lost", "move", j.id, "err", err)
	return j.cleaned(ctx, "not-trusted")
}

func (j *job) cleaned(ctx context.Context, code string) error {
	j.data.Side, j.data.File, j.data.Since = "", "", 0
	if code != "" {
		j.data.Side, j.data.Since = sideTo, j.m.o.Now().Unix()
	}
	return j.removedWith(ctx, code)
}

// takeAway says whether the bucket is gone as well.
func (j *job) takeAway(ctx context.Context, at end, list *table) (bool, error) {
	var err error
	if list != nil {
		err = j.takeFiles(ctx, at, list)
	}
	if err == nil {
		err = tried(ctx, at)
	}
	if err == nil && list != nil {
		err = dropOf(ctx, at, list)
	}
	if err == nil {
		return j.unmake(ctx, at)
	}
	if errors.Is(err, objects.ErrNotFound) {
		return true, nil
	}
	return false, err
}

func (j *job) takeFiles(ctx context.Context, at end, list *table) error {
	after, foreign := "", 0
	for {
		all, err := list.brought(ctx, "name > ? ORDER BY name LIMIT ?", after, batch)
		if err != nil {
			return err
		}
		if len(all) == 0 {
			break
		}
		after = all[len(all)-1].name
		names, others, err := mine(ctx, at, all)
		if err != nil {
			return err
		}
		foreign += others
		if len(names) > 0 {
			left, err := at.Delete(ctx, at.bucket, names)
			if err != nil {
				return err
			}
			if len(left) > 0 {
				return objects.ErrDenied
			}
		}
		if err := list.forget(ctx, all); err != nil {
			return err
		}
	}
	if foreign > 0 {
		j.m.o.Log.Info("files at the new side of a stopped move are no longer what it wrote, so they stay", "move", j.id, "files", foreign)
	}
	return nil
}

// mine asks for each file, since a list may come late.
func mine(ctx context.Context, at end, rows []brought) (names []string, others int, err error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var (
		all sync.WaitGroup
		mu  sync.Mutex
	)
	work := make(chan brought)
	for range workers {
		all.Go(func() {
			for b := range work {
				o, bad := at.Head(ctx, at.bucket, b.name)
				mu.Lock()
				switch {
				case errors.Is(bad, objects.ErrNotFound):
				case bad != nil:
					if err == nil {
						err = bad
					}
					stop()
				case b.is(o):
					names = append(names, b.name)
				default:
					others++
				}
				mu.Unlock()
			}
		})
	}
	for _, b := range rows {
		work <- b
	}
	close(work)
	all.Wait()
	return names, others, err
}

func (j *job) dropOwn(ctx context.Context, at end) error { return dropOf(ctx, at, j.list) }

// dropOf ends the uploads in parts this move began, and what tests left.
func dropOf(ctx context.Context, at end, list *table) error {
	ours, err := list.uploads(ctx)
	if err != nil {
		return err
	}
	all, err := at.Uploads(ctx, at.bucket)
	if errors.Is(err, objects.ErrUnsupported) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, u := range all {
		if !ours[[2]string{u.Key, u.ID}] && !ours[[2]string{u.Key, ""}] && !strings.HasPrefix(u.Key, objects.TryFolder) {
			continue
		}
		if err := at.Abort(ctx, u); err != nil && !errors.Is(err, objects.ErrNotFound) {
			return err
		}
	}
	return nil
}

// unmake removes a bucket Popcan made for this move once nothing is in it, and says whether it is gone.
func (j *job) unmake(ctx context.Context, at end) (bool, error) {
	if !j.data.Made || at.storage.Only != "" {
		return false, nil
	}
	p, err := at.List(ctx, at.bucket, "", "", "", s3Page)
	if errors.Is(err, objects.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	for _, o := range p.Objects {
		if _, err := at.Head(ctx, at.bucket, o.Key); !errors.Is(err, objects.ErrNotFound) {
			return false, err
		}
	}
	open, err := at.Uploads(ctx, at.bucket)
	if err != nil && !errors.Is(err, objects.ErrUnsupported) || len(open) > 0 {
		return false, err
	}
	switch err := at.RemoveBucket(ctx, at.bucket); {
	case err == nil, errors.Is(err, objects.ErrNotFound):
		return true, nil
	case errors.Is(err, objects.ErrInUse), errors.Is(err, objects.ErrDenied):
		j.m.o.Log.Info("the bucket of a stopped move stays", "move", j.id, "err", err)
		return false, nil
	default:
		return false, err
	}
}
