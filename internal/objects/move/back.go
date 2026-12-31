package move

import (
	"bufio"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	kindNew     = 1
	kindChanged = 2
	kindDeleted = 3
	// askMost is up to how many changed names are asked for one by one. Above, the side is listed.
	askMost = 5000
)

var kinds = map[int64]string{kindNew: "new", kindChanged: "changed", kindDeleted: "deleted"}

// open keeps the list for the way back until its days are over.
func (j *job) open(ctx context.Context) error {
	if err := j.at(j.row.Step); err != nil {
		return err
	}
	if err := j.m.o.Changed(ctx, j.bucket); err != nil {
		return err
	}
	if err := j.list.mend(ctx); err != nil {
		return err
	}
	if err := j.list.turned(ctx); err != nil {
		return err
	}
	if !j.dropped {
		from, err := j.end(ctx, j.row.FromStorage, j.row.FromBucket)
		if err == nil {
			err = j.drop(ctx, from)
		}
		if err != nil {
			j.m.o.Log.Debug("the uploads of the old side were not ended yet", "err", err)
		}
		j.dropped = err == nil
	}
	if !j.m.o.Now().Before(time.Unix(j.row.UntilAt, 0)) {
		return j.close(ctx, "there")
	}
	dead := j.dead(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if whole, from, _ := j.list.state(); !whole && !j.rechecks && !dead && j.m.o.Now().Sub(from) >= j.m.times.settle {
		c, err := j.copier(ctx)
		if err != nil {
			return err
		}
		c.from, c.to = c.to, c.from
		if err := j.compare(ctx, c, true, false); err != nil {
			return err
		}
		j.rechecks = true
	}
	if err := j.fine(ctx); err != nil {
		return err
	}
	if !pause(ctx, j.m.times.look) {
		return ctx.Err()
	}
	return nil
}

// dead asks the side the bucket is on whether it still gives its files.
func (j *job) dead(ctx context.Context) bool {
	at, err := j.end(ctx, j.row.ToStorage, j.row.ToBucket)
	if err == nil {
		ask, stop := context.WithTimeout(ctx, min(askWait, j.m.times.hold))
		defer stop()
		_, err = at.List(ask, at.bucket, "", "", "", 1)
	}
	if ctx.Err() != nil {
		return false
	}
	j.m.died(j.row.ToStorage, err != nil)
	return err != nil
}

// close ends the way back. The table of the desk hears of it first, or writes would be refused without a list.
func (j *job) close(ctx context.Context, old string) error {
	_, err := j.m.o.Store.Q.StorageMoveOver(ctx, db.StorageMoveOverParams{Old: old, Data: j.text(), Now: j.m.o.Now().Unix(), Switched: j.row.SwitchedAt, ID: j.id})
	if err = errors.Join(err, j.m.o.Store.Flush()); err != nil {
		return err
	}
	j.shut(ctx)
	return nil
}

// shut drops the list of a move that no longer needs one.
func (j *job) shut(ctx context.Context) {
	j.quiet(ctx)
	if err := removeTable(j.path()); err != nil {
		j.m.o.Log.Warn("the list of a move was not deleted", "err", err)
	}
}

// quiet ends the watch of a bucket and leaves the list where it is.
func (j *job) quiet(ctx context.Context) {
	if err := j.m.o.Changed(context.WithoutCancel(ctx), j.bucket); err != nil {
		j.m.o.Log.Warn("the end of a move was not told", "err", err)
	}
	j.unwatch(true)
}

func (m *Mover) opened(ctx context.Context, bucket string) (*job, error) {
	r, err := m.o.Store.Q.StorageMoveOfBucket(ctx, bucket)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, objects.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	j := m.find(r.ID)
	if r.Step != string(objects.MoveOpen) || j == nil || j.watched() == nil {
		return nil, objects.ErrState
	}
	// The work goes on beside this, so it is a job of its own that only reads.
	r.Code = ""
	view := &job{m: m, id: r.ID, bucket: r.Bucket, list: j.watched()}
	view.set(r)
	return view, nil
}

func (m *Mover) LookBack(ctx context.Context, bucket string) (objects.BucketMoveBack, error) {
	defer m.lock(bucket)()
	j, err := m.opened(ctx, bucket)
	if err != nil {
		return objects.BucketMoveBack{}, err
	}
	return j.lookBack(ctx)
}

func (j *job) lookBack(ctx context.Context) (objects.BucketMoveBack, error) {
	out := objects.BucketMoveBack{Room: true}
	list := j.watched()
	to, err := j.end(ctx, j.row.ToStorage, j.row.ToBucket)
	if err != nil && !errors.Is(err, objects.ErrNotFound) {
		return out, err
	}
	if out.Dead = j.dead(ctx); out.Dead {
		err = list.do(ctx, "UPDATE names SET kind = CASE WHEN a_tag = '' THEN 1 ELSE 2 END, now_size = 0 WHERE todo = 1")
	} else {
		err = j.kinds(ctx, list, to)
	}
	if err != nil {
		return out, err
	}
	for kind, into := range map[int]*int64{kindNew: &out.New, kindChanged: &out.Changed, kindDeleted: &out.Deleted} {
		if *into, err = list.number(ctx, "SELECT count(*) FROM names WHERE todo = 1 AND kind = ?", kind); err != nil {
			return out, err
		}
	}
	if out.Bytes, err = list.number(ctx, "SELECT coalesce(sum(now_size), 0) FROM names WHERE todo = 1 AND kind IN (1, 2)"); err != nil {
		return out, err
	}
	if s, ok := j.m.o.Storages.Storage(j.row.FromStorage); ok {
		if free := j.m.free(ctx, s); free >= 0 {
			out.Free, out.Room = free, out.Bytes == 0 || free > out.Bytes+out.Bytes/10
		}
	}
	return out, nil
}

// kinds finds out what became of each name since the switch.
func (j *job) kinds(ctx context.Context, list *table, at end) error {
	n, err := list.left(ctx)
	if err != nil {
		return err
	}
	if n.todo > askMost {
		round, err := list.fact(ctx, factRound)
		if err != nil {
			return err
		}
		round++
		if err := list.setFact(ctx, factRound, round); err != nil {
			return err
		}
		if err := j.each(ctx, at, sideTo, func(all []objects.Object) error { return list.seen(ctx, round, true, all) }); err != nil {
			return err
		}
		return list.do(ctx, `UPDATE names SET now_size = CASE WHEN l_round = ?1 THEN l_size ELSE 0 END,
			kind = CASE WHEN l_round = ?1 THEN CASE WHEN a_tag = '' THEN 1 ELSE 2 END WHEN a_tag <> '' THEN 3 ELSE 0 END WHERE todo = 1`, round)
	}
	after := ""
	for {
		rows, err := list.read(ctx, true, "todo = 1 AND name > ?1 ORDER BY name LIMIT ?2", after, batch)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		after = rows[len(rows)-1].name
		if err := j.kindsOf(ctx, list, at, rows); err != nil {
			return err
		}
	}
}

func (*job) kindsOf(ctx context.Context, list *table, at end, rows []row) error {
	var (
		all   sync.WaitGroup
		mu    sync.Mutex
		first error
	)
	work := make(chan row)
	for range workers {
		all.Go(func() {
			for r := range work {
				o, err := at.Head(ctx, at.bucket, r.name)
				kind, size := kindChanged, o.Size
				switch gone := errors.Is(err, objects.ErrNotFound); {
				case gone:
					if err, kind, size = nil, kindDeleted, 0; r.dstTag == "" {
						kind = 0
					}
				case r.dstTag == "":
					kind = kindNew
				}
				if err == nil {
					err = list.do(ctx, "UPDATE names SET kind = ?, now_size = ? WHERE name = ?", kind, size, r.name)
				}
				if err != nil {
					mu.Lock()
					first = cmp.Or(first, err)
					mu.Unlock()
				}
			}
		})
	}
	for _, r := range rows {
		work <- r
	}
	close(work)
	all.Wait()
	return first
}

// Lost writes the names LookBack counted.
func (m *Mover) Lost(ctx context.Context, bucket string, w io.Writer) error {
	j, err := m.opened(ctx, bucket)
	if err != nil {
		return err
	}
	list := j.watched()
	out, after := bufio.NewWriter(w), ""
	for list != nil {
		db, err := list.reader()
		if err != nil {
			return err
		}
		n, err := lines(ctx, db, out, &after)
		if err != nil {
			return failed(ctx, err)
		}
		if n == 0 {
			break
		}
	}
	return out.Flush()
}

func lines(ctx context.Context, db *sql.DB, out io.StringWriter, after *string) (int, error) {
	rows, err := db.QueryContext(ctx, "SELECT name, kind FROM names WHERE todo = 1 AND kind > 0 AND name > ? ORDER BY name LIMIT ?", *after, batch)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	n := 0
	for rows.Next() {
		var name string
		var kind int64
		if err := rows.Scan(&name, &kind); err != nil {
			return n, err
		}
		n, *after = n+1, name
		if strings.ContainsAny(name, "\r\n") {
			name = strconv.Quote(name)
		}
		if _, err := out.WriteString(kinds[kind] + " " + name + "\n"); err != nil {
			return n, err
		}
	}
	return n, rows.Err()
}

// Back needs lossy while the side the bucket is on is dead.
func (m *Mover) Back(ctx context.Context, bucket string, lossy bool) (objects.BucketMove, error) {
	return m.change(ctx, bucket, func(j *job) error {
		if j.now() != objects.MoveOpen || j.list == nil || !m.o.Now().Before(time.Unix(j.row.UntilAt, 0)) {
			return objects.ErrState
		}
		b, err := j.lookBack(ctx)
		switch {
		case err != nil:
			return err
		case b.Dead && !lossy:
			return objects.ErrState
		case !b.Dead && !b.Room:
			return objects.ErrFull
		}
		d := &j.data
		d.Whole, d.WholeBytes, d.Files, d.Bytes = d.Files, d.Bytes, b.New+b.Changed+b.Deleted, b.Bytes
		d.Waits, d.Lossy = 0, b.Dead
		step := objects.MoveCopy
		if d.Lossy {
			step = objects.MoveSwitch
		}
		return j.turnAround(ctx, step, "")
	})
}

func (j *job) turnAround(ctx context.Context, step objects.MoveStep, old string) error {
	_, err := j.m.o.Store.Q.StorageMoveTurn(ctx, db.StorageMoveTurnParams{Step: string(step), Old: old, Data: j.text(), Now: j.m.o.Now().Unix(), ID: j.id})
	return errors.Join(err, j.m.o.Store.Flush())
}

// stay ends a way back before its switch. What was copied so far is in the list, so another one begins from there.
func (j *job) stay(ctx context.Context) error {
	if from, err := j.end(ctx, j.row.FromStorage, j.row.FromBucket); err == nil && !j.data.Lossy {
		if err := j.unmark(ctx, from); err != nil {
			j.m.o.Log.Warn("the mark of a move was not taken away", "err", err)
		}
	}
	d := &j.data
	d.Files, d.Bytes, d.Whole, d.WholeBytes, d.Lossy, d.Waits = d.Whole, d.WholeBytes, 0, 0, false, 0
	d.Mark = false
	return j.turnAround(ctx, objects.MoveOpen, "there")
}
