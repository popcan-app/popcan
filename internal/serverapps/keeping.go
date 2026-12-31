package serverapps

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/objects"
)

// ServerAppKeptFiles is what can come back of the files an app has in buckets.
type ServerAppKeptFiles struct {
	Own     int              `json:"own" doc:"Buckets on servers of the owner; they are backed up with the app"`
	Outside int              `json:"outside" doc:"Buckets at a provider; they are in no backup and stay as they are"`
	Moving  bool             `json:"moving" doc:"One of them moves or can still go back, so its files cannot be put back now"`
	Made    map[string]int64 `json:"made" doc:"For the id of a copy, when the backup of the files that goes with it was made; absent when there is none"`
}

// BucketKeeper keeps the files an app has in buckets with its copies.
type BucketKeeper interface {
	BucketsBeside(ctx context.Context, app string, copies []ServerAppCopy) (ServerAppKeptFiles, error)
	// SaveBuckets with halts copies the files once while the app runs, calls halts, which stops the app and copies it, and
	// copies what changed. No other bucket is in the way then. Without halts it copies them once.
	SaveBuckets(ctx context.Context, app string, why CopyTrigger, halts func(ctx context.Context) error) error
	// SaveStill is for an app that stands still already: it ends the copy of another bucket, calls copies, which copies the
	// app, and copies the files once. No other backup begins meanwhile.
	SaveStill(ctx context.Context, app string, why CopyTrigger, copies func(ctx context.Context) error) error
	// ChooseBuckets answers the copy for each bucket that comes back with one of the app made at that time. Without all only
	// those whose files are gone do.
	ChooseBuckets(ctx context.Context, app string, at int64, all bool) (map[string]string, error)
	// LostBuckets are those whose files are gone now.
	LostBuckets(ctx context.Context, app string) ([]string, error)
	// BringBucket puts a copy beside, SwapBucket exchanges both, DropBucket deletes what lies beside. Each can be repeated.
	// lost is one of LostBuckets from before the first exchange. DropBuckets deletes what any job left beside.
	BringBucket(ctx context.Context, bucket, id, job string, said func(devices.Fetched)) error
	SwapBucket(ctx context.Context, bucket, job string, back, lost bool) error
	DropBucket(ctx context.Context, bucket, job string) error
	DropBuckets(ctx context.Context, app string) error
	// EndCopies ends the copy of a bucket of an app that is deleted and begins none for a while.
	EndCopies(ctx context.Context, app string)
}

func (m *Manager) keptFiles(ctx context.Context, app string, copies []ServerAppCopy) *ServerAppKeptFiles {
	if m.o.Keeper == nil {
		return nil
	}
	out, err := m.o.Keeper.BucketsBeside(ctx, app, copies)
	if err != nil && !errors.Is(err, objects.ErrNotBuilt) {
		m.warn(ctx, "the backups of the files of an app were not read", app, err)
	}
	if err != nil || out.Own+out.Outside == 0 {
		return nil
	}
	return &out
}

// mayFiles refuses files that cannot be put back now.
func (m *Manager) mayFiles(ctx context.Context, app string) error {
	if m.o.Keeper == nil {
		return ErrNotBuilt
	}
	f, err := m.o.Keeper.BucketsBeside(ctx, app, nil)
	if err == nil && f.Moving {
		return ErrState
	}
	return err
}

func filesErr(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, objects.ErrAway), errors.Is(err, objects.ErrSlow), errors.Is(err, objects.ErrState):
		return fmt.Errorf("%w: %w", ErrStorage, err)
	}
	return copyErr(ctx, err)
}

// fetchBuckets chooses the copies of the files once and puts them beside, while the app goes on.
func (w *work) fetchBuckets(ctx context.Context) error {
	k, c := w.m.o.Keeper, w.d.Copy
	if k == nil {
		return nil
	}
	if c.Buckets == nil {
		made := int64(0)
		if x, err := w.m.copyOf(ctx, w.app, c.ID); err == nil {
			made = x.Created
		}
		all, err := k.ChooseBuckets(ctx, w.app, made, c.Files)
		if errors.Is(err, objects.ErrNotBuilt) {
			return nil
		}
		if err != nil {
			return filesErr(ctx, err)
		}
		if c.Buckets = all; c.Buckets == nil {
			c.Buckets = map[string]string{}
		}
		if err := w.save(ctx); err != nil {
			return err
		}
	}
	return w.eachBucket(ctx, func(bucket string) error { return k.BringBucket(ctx, bucket, c.Buckets[bucket], w.id, w.moved) })
}

func (w *work) eachBucket(ctx context.Context, do func(bucket string) error) error {
	if w.m.o.Keeper == nil || w.d.Copy == nil {
		return nil
	}
	for _, b := range slices.Sorted(maps.Keys(w.d.Copy.Buckets)) {
		if err := do(b); err != nil {
			return filesErr(ctx, err)
		}
	}
	return nil
}

func (w *work) swapBuckets(ctx context.Context, back bool) error {
	return w.eachBucket(ctx, func(b string) error {
		return w.m.o.Keeper.SwapBucket(ctx, b, w.id, back, slices.Contains(w.d.Copy.Lost, b))
	})
}

// noteLost writes down which buckets are empty places before the first exchange hides it.
func (w *work) noteLost(ctx context.Context) error {
	if w.m.o.Keeper == nil || w.d.Copy.Swapped || len(w.d.Copy.Buckets) == 0 {
		return nil
	}
	lost, err := w.m.o.Keeper.LostBuckets(ctx, w.app)
	w.d.Copy.Lost = lost
	return filesErr(ctx, err)
}

func (m *Manager) dropAllBeside(ctx context.Context, app string) error {
	if m.o.Keeper == nil {
		return nil
	}
	ctx, stop := context.WithTimeout(ctx, cleanWithin)
	defer stop()
	return m.o.Keeper.DropBuckets(ctx, app)
}

func (m *Manager) dropBucketsOf(ctx context.Context, job string) error {
	j, err := m.o.Store.Q.ServerJobGet(ctx, job)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return (&work{m: m, id: job, d: decodeJob(j.Data)}).dropBuckets(ctx)
}

func (w *work) dropBuckets(ctx context.Context) error {
	return w.eachBucket(ctx, func(b string) error { return w.m.o.Keeper.DropBucket(ctx, b, w.id) })
}

// withBuckets makes the copy of the app a restore makes first, and that of its files when it replaces them too. runs says
// that copies stops the app.
func (w *work) withBuckets(ctx context.Context, runs bool, copies func(ctx context.Context) error) error {
	k := w.m.o.Keeper
	if k == nil || !w.d.Copy.Files {
		return copies(ctx)
	}
	saves := k.SaveBuckets
	switch {
	case w.d.Copy.Halted:
		saves = k.SaveStill
	case !runs:
		if err := copies(ctx); err != nil {
			return err
		}
		return filesErr(ctx, k.SaveBuckets(ctx, w.app, CopyBeforeRestore, nil))
	}
	var failed error
	err := saves(ctx, w.app, CopyBeforeRestore, func(ctx context.Context) error {
		failed = copies(ctx)
		return failed
	})
	if failed != nil {
		return failed
	}
	return filesErr(ctx, err)
}
