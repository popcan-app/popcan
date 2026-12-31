package move

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/store/db"
)

// leave ends a move before its switch. What was copied is deleted by the work that follows, which needs the list for that.
func (j *job) leave(ctx context.Context) error {
	if moves(j.now()) {
		if from, err := j.end(ctx, j.row.FromStorage, j.row.FromBucket); err == nil {
			if err := j.unmark(ctx, from); err != nil {
				j.m.o.Log.Warn("the mark of a move was not taken away", "err", err)
			}
		}
	}
	_, err := j.m.o.Store.Q.StorageMoveLeave(ctx, db.StorageMoveLeaveParams{Now: j.m.o.Now().Unix(), ID: j.id})
	if err = errors.Join(err, j.m.o.Store.Flush()); err != nil {
		return err
	}
	j.quiet(ctx)
	return nil
}

func (j *job) clean(ctx context.Context, remove bool) error {
	step := j.now()
	switch {
	case step == objects.MoveOver && j.row.Old == "removing" && remove:
		return nil
	case step != objects.MoveOpen && (step != objects.MoveOver || j.row.Old == "" || j.row.Old == "removing"):
		return objects.ErrState
	}
	old := "kept"
	if remove {
		old = "removing"
		// The old files may be the only ones that can still be read.
		b, err := j.m.side(ctx, j.bucket)
		if err != nil && !errors.Is(err, objects.ErrNotFound) {
			return err
		}
		if err == nil && b.Closed != "" {
			return objects.ErrClosed
		}
		if err == nil && b.At.Storage == j.row.ToStorage && b.At.Bucket == j.row.ToBucket && j.dead(ctx) {
			return objects.ErrAway
		}
	}
	if step == objects.MoveOpen {
		return j.close(ctx, old)
	}
	_, err := j.m.o.Store.Q.StorageMoveOld(ctx, db.StorageMoveOldParams{Old: old, ID: j.id})
	return errors.Join(err, j.m.o.Store.Flush())
}

// errAgain lets the work look at the row once more.
var errAgain = errors.New("objects: the move changed")

// after is what is left to do for a move that is over.
func (j *job) after(ctx context.Context) error {
	if err := j.at("after"); err != nil {
		return err
	}
	if j.now() == objects.MoveEnded && j.row.Old == "removing" {
		if j.list != nil {
			j.quiet(ctx)
		}
		return j.removes(ctx)
	}
	if j.list != nil {
		j.shut(ctx)
	} else if err := removeTable(j.path()); err != nil {
		return err
	}
	if j.row.Old == "removing" {
		return j.removes(ctx)
	}
	if j.now() != objects.MoveOver || !j.data.Mark && !j.data.Unmark {
		return errOver
	}
	b, err := j.m.side(ctx, j.bucket)
	if err != nil && !errors.Is(err, objects.ErrNotFound) {
		return err
	}
	if err == nil && b.Closed != "" {
		if !pause(ctx, j.m.times.look) {
			return ctx.Err()
		}
		return nil
	}
	var bad error
	if j.data.Unmark {
		at, err := j.end(ctx, j.row.ToStorage, j.row.ToBucket)
		if err == nil {
			err = j.unmark(ctx, at)
		}
		j.data.Unmark, bad = err != nil, err
	}
	if j.data.Mark {
		from, err := j.end(ctx, j.row.FromStorage, j.row.FromBucket)
		if err == nil {
			to, e := j.end(ctx, j.row.ToStorage, j.row.ToBucket)
			if err = e; err == nil {
				ask, stop := context.WithTimeout(ctx, askWait)
				err = j.mark(ask, from, to)
				stop()
			}
		}
		if errors.Is(err, objects.ErrNotFound) {
			err = nil
		}
		j.data.Mark, bad = err != nil, cmp.Or(bad, err)
	}
	return errors.Join(j.save(ctx, objects.MoveOver, ""), bad)
}

// removes deletes the files of a side nobody uses: the old one, or the new one of a move that was stopped.
func (j *job) removes(ctx context.Context) error {
	storage, bucket, stopped := j.row.FromStorage, j.row.FromBucket, j.now() == objects.MoveEnded
	if stopped {
		storage, bucket = j.row.ToStorage, j.row.ToBucket
	}
	if j.data.Cleaned {
		return j.removed(ctx)
	}
	b, err := j.m.side(ctx, j.bucket)
	if err != nil && !errors.Is(err, objects.ErrNotFound) {
		return err
	}
	if err == nil && b.Closed != "" {
		// Nobody knows yet which side has the files that count.
		if !pause(ctx, j.m.times.look) {
			return ctx.Err()
		}
		return nil
	}
	rows, err := j.m.o.Store.Q.StorageBuckets(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if j.m.same(storage, bucket, r.Storage, r.Bucket) {
			j.m.o.Log.Error("the old files of a move are in use, so they stay", "move", j.id)
			return j.removed(ctx)
		}
	}
	at, err := j.end(ctx, storage, bucket)
	if errors.Is(err, objects.ErrNotFound) {
		return j.removed(ctx)
	}
	if err != nil {
		return err
	}
	if stopped {
		return j.undo(ctx, at)
	}
	if err := j.wipe(ctx, at); err != nil && !errors.Is(err, objects.ErrNotFound) {
		return err
	}
	if at.storage.Only == "" && at.storage.Can.MakeBuckets == objects.Yes {
		if err := at.RemoveBucket(ctx, at.bucket); err != nil && !errors.Is(err, objects.ErrNotFound) {
			return err
		}
	}
	return j.removed(ctx)
}

// late is how long a copy of a move that was stopped may still arrive. The row knows whole seconds only.
func (j *job) late() time.Duration {
	settle := j.m.times.settle + time.Second
	return min(time.Unix(j.row.EndedAt, 0).Add(settle).Sub(j.m.o.Now()), settle)
}

func (j *job) removed(ctx context.Context) error { return j.removedWith(ctx, "") }

func (j *job) removedWith(ctx context.Context, code string) error {
	var err error
	if j.now() == objects.MoveEnded {
		// Without this a stop between the list and the row would look like a list that was lost.
		if !j.data.Cleaned {
			j.data.Cleaned = true
			if err := j.save(ctx, objects.MoveEnded, code); err != nil {
				return err
			}
		}
		if err := removeTable(j.path()); err != nil {
			return err
		}
		_, err = j.m.o.Store.Q.StorageMoveOld(ctx, db.StorageMoveOldParams{ID: j.id})
	} else {
		_, err = j.m.o.Store.Q.StorageMoveEnd(ctx, db.StorageMoveEndParams{Now: j.m.o.Now().Unix(), ID: j.id})
	}
	if err = errors.Join(err, j.m.o.Store.Flush()); err != nil {
		return err
	}
	return errOver
}

func (j *job) wipe(ctx context.Context, at end) error {
	for {
		p, err := at.List(ctx, at.bucket, "", "", "", s3Page)
		if err != nil {
			return err
		}
		if len(p.Objects) == 0 {
			break
		}
		names := []string{}
		for _, o := range p.Objects {
			names = append(names, o.Key)
		}
		left, err := at.Delete(ctx, at.bucket, names)
		if err != nil {
			return err
		}
		if len(left) == len(names) {
			return objects.ErrDenied
		}
		// A list that comes late shows what is deleted already.
		if !pause(ctx, time.Millisecond) {
			return ctx.Err()
		}
	}
	return j.drop(ctx, at)
}
