package move

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/desk"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	maxHoldOff = 30
	lookLarge  = time.Minute
	// maxLooked is how many uploads in parts are measured for the card.
	maxLooked = 20
)

// wait copies what changes and looks for a moment in which the app is quiet.
func (j *job) wait(ctx context.Context, c *copier) error {
	if j.now() == objects.MoveSwitch {
		if err := j.save(ctx, objects.MoveWait, ""); err != nil {
			return err
		}
	}
	for {
		if err := j.list.settled(ctx); err != nil {
			return err
		}
		n, err := j.round(ctx, c, false)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil && (n == 0 || errors.Is(err, errTable)) {
			return err
		}
		if err == nil {
			if err := j.fine(ctx); err != nil {
				return err
			}
		}
		now := j.m.o.Now()
		whole, from, _ := j.list.state()
		if !whole && now.Sub(from) >= j.m.times.settle {
			return j.save(ctx, objects.MoveCompare, "")
		}
		b, err := j.m.side(ctx, j.bucket)
		if err != nil {
			return err
		}
		if can := c.to.storage.Can; b.Asked && (can.IfMatch != objects.Yes || can.IfNoneMatch != objects.Yes) {
			return of(sideTo, errAsks)
		}
		left, err := j.list.left(ctx)
		if err != nil {
			return err
		}
		calm := j.calm(ctx, c)
		if (calm || j.force) && whole && left.todo <= few && left.waits == 0 && (j.force || !now.Before(j.nextTry)) {
			most := j.m.times.hold
			if j.force {
				most = j.m.times.now
			}
			j.force = false
			if done, err := j.turn(ctx, c, b, most); done || err != nil {
				return err
			}
		}
		if !pause(ctx, j.m.times.tick) {
			return ctx.Err()
		}
	}
}

// calm says that a switch would hold nobody for long, and notes what is in its way.
func (j *job) calm(ctx context.Context, c *copier) bool {
	now := j.m.o.Now()
	writes, uploads := j.m.o.Gate.Busy(j.bucket)
	oldest, any := j.list.oldest()
	j.m.mu.Lock()
	begun := j.m.begun
	j.m.mu.Unlock()
	j.mu.Lock()
	was, at := j.progress.busy, j.progress.uploadsAt
	j.mu.Unlock()
	var busy *objects.BucketMoveBusy
	if writes > 0 || uploads > 0 {
		busy = &objects.BucketMoveBusy{Writes: writes, Uploads: uploads, Since: now.Unix()}
		if was != nil {
			busy.Since, busy.Bytes = was.Since, was.Bytes
		}
		if any {
			busy.Since = min(busy.Since, oldest.Unix())
		}
		if uploads > 0 && now.Sub(at).Abs() >= lookLarge {
			largest(ctx, c.from, busy)
			at = now
		}
	}
	j.mu.Lock()
	j.progress.busy, j.progress.uploadsAt = busy, at
	j.mu.Unlock()
	return uploads == 0 && (!any || now.Sub(oldest) < j.m.times.quiet) && now.Sub(begun) >= j.m.times.settle
}

func largest(ctx context.Context, at end, busy *objects.BucketMoveBusy) {
	ctx, stop := context.WithTimeout(ctx, askWait)
	defer stop()
	all, err := at.Uploads(ctx, at.bucket)
	if err != nil {
		return
	}
	for _, u := range all[:min(len(all), maxLooked)] {
		parts, err := at.Parts(ctx, u)
		if err != nil {
			continue
		}
		size := int64(0)
		for _, p := range parts {
			size += p.Size
		}
		if size > busy.Bytes {
			busy.Bytes = size
			if !u.Began.IsZero() {
				busy.Since = u.Began.Unix()
			}
		}
	}
}

// turn holds the writes, copies the last names and points the bucket to the new side. It is false when it was called off:
// then the app goes on where it was.
func (j *job) turn(ctx context.Context, c *copier, b objects.Bucket, most time.Duration) (bool, error) {
	if err := j.save(ctx, objects.MoveSwitch, ""); err != nil {
		return false, err
	}
	began := time.Now()
	held, err := j.m.o.Gate.Hold(ctx, j.bucket, most)
	if err != nil {
		return false, j.callOff(ctx, c, false, err)
	}
	defer held.Release()
	if err := j.at("held"); err != nil {
		return false, err
	}
	last, stop := context.WithDeadline(ctx, began.Add(most))
	defer stop()
	if err := j.last(last, c); err != nil {
		held.Release()
		return false, j.callOff(ctx, c, false, err)
	}
	if err := j.at("last"); err != nil {
		return false, err
	}
	if err := j.mark(last, c.from, c.to); err != nil {
		held.Release()
		return false, j.callOff(ctx, c, true, err)
	}
	if err := j.at("marked"); err != nil {
		return false, err
	}
	return j.commit(ctx, c, held, b, began)
}

func (j *job) last(ctx context.Context, c *copier) error {
	for try := 0; ; try++ {
		_, err := j.round(ctx, c, true)
		if err == nil {
			err = ctx.Err()
		}
		left, bad := j.list.left(ctx)
		if bad != nil {
			return bad
		}
		if err == nil && left.todo == 0 && left.waits == 0 {
			break
		}
		// A name that was a folder can only be written once what was in it is gone.
		if try == 2 || left.waits > 0 || errors.Is(err, errTable) {
			return errors.Join(objects.ErrSlow, err)
		}
	}
	if whole, _, _ := j.list.state(); !whole {
		return errTable
	}
	if c.to.storage.Kind != objects.Own {
		return nil
	}
	return of(sideTo, j.m.o.Flush(ctx, c.to.storage.ID))
}

// callOff lets the app go on at the old side. The next try comes later each time, since each lets the app wait.
func (j *job) callOff(ctx context.Context, c *copier, marked bool, why error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	j.m.o.Log.Info("the switch of a bucket was called off", "move", j.id, "err", why)
	if marked {
		if err := j.unmark(ctx, c.from); err != nil {
			j.m.o.Log.Warn("the mark of a move was not taken away", "err", err)
		}
	}
	j.holdOff = min(max(2*j.holdOff, j.m.times.again), maxHoldOff*j.m.times.again)
	j.nextTry = j.m.o.Now().Add(j.holdOff)
	return j.save(ctx, objects.MoveWait, "")
}

// mark tells an older backup, restored on another server, that the files went on elsewhere.
func (j *job) mark(ctx context.Context, at, to end) error {
	raw, err := json.Marshal(desk.Moved{Storage: to.storage.ID, Bucket: to.bucket})
	if err != nil {
		return err
	}
	_, err = at.Put(ctx, at.bucket, objects.Mark+j.id, bytes.NewReader(raw), int64(len(raw)), objects.Object{Type: "application/json"}, objects.Condition{})
	return of(sideFrom, err)
}

func (j *job) unmark(ctx context.Context, at end) error {
	ctx, stop := context.WithTimeout(ctx, askWait)
	defer stop()
	left, err := at.Delete(ctx, at.bucket, []string{objects.Mark + j.id})
	if err == nil && len(left) > 0 {
		err = objects.ErrStorage
	}
	return err
}

// commit writes the switch and what the move is then in one transaction. Whatever its answer, the row says what holds.
func (j *job) commit(ctx context.Context, c *copier, held objects.Held, b objects.Bucket, began time.Time) (bool, error) {
	ctx = context.WithoutCancel(ctx)
	d := j.data
	if a, err := j.list.amounts(ctx); err == nil {
		d.Files, d.Bytes = a.files, a.bytes
	}
	if j.back() {
		d.Unmark = true
		d.Files, d.Bytes = max(d.Files, d.Whole), max(d.Bytes, d.WholeBytes)
	} else {
		d.NoBackup = d.Plan != nil && d.Plan.EndsBackup
	}
	err := held.Switch(ctx, func(ctx context.Context) error {
		return j.m.o.Desk.Switch(ctx, j.bucket, b.At, objects.Side{Storage: j.row.ToStorage, Bucket: j.row.ToBucket}, func(tx *sql.Tx) error {
			d.Waited = time.Since(began).Milliseconds()
			return j.written(ctx, tx, d, c)
		})
	})
	if e := j.at("switched"); e != nil {
		return false, e
	}
	if e := j.reread(ctx); e != nil {
		return false, errors.Join(err, e)
	}
	if s := j.now(); s != objects.MoveOpen && s != objects.MoveOver {
		return false, j.callOff(ctx, c, true, err)
	}
	j.dropped = false
	if j.m.o.Switched != nil {
		j.m.o.Switched(ctx, j.bucket)
	}
	return true, nil
}

func (j *job) written(ctx context.Context, tx *sql.Tx, d data, c *copier) error {
	q, now := j.m.o.Store.Q.WithTx(tx), j.m.o.Now()
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if j.back() {
		_, err := q.StorageMoveOver(ctx, db.StorageMoveOverParams{Old: "there", Data: string(raw), Now: now.Unix(), Switched: now.Unix(), ID: j.id})
		return err
	}
	if _, err := q.StorageMoveStep(ctx, db.StorageMoveStepParams{Step: string(objects.MoveOpen), Now: now.Unix(), Data: string(raw), ID: j.id}); err != nil {
		return err
	}
	if _, err := q.StorageMoveSwitched(ctx, db.StorageMoveSwitchedParams{Now: now.Unix(), Until: now.Add(j.m.times.keeps).Unix(), ID: j.id}); err != nil {
		return err
	}
	if c.from.storage.Kind == objects.Outside && c.to.storage.Kind == objects.Own {
		_, err = q.StorageBucketBackup(ctx, db.StorageBucketBackupParams{Backup: 1, Name: j.bucket})
	}
	return err
}

// lossy goes back without a side that is dead. Nothing can be copied, so only running writes are waited for.
func (j *job) lossy(ctx context.Context, c *copier) error {
	b, err := j.m.side(ctx, j.bucket)
	if err != nil {
		return err
	}
	began := time.Now()
	held, err := j.m.o.Gate.Hold(ctx, j.bucket, j.m.times.now)
	if err != nil {
		return of(sideFrom, err)
	}
	defer held.Release()
	if err := j.at("held"); err != nil {
		return err
	}
	ask, stop := context.WithTimeout(ctx, min(askWait, j.m.times.hold))
	j.data.Mark = j.mark(ask, c.from, c.to) != nil
	stop()
	_, err = j.commit(ctx, c, held, b, began)
	return err
}
