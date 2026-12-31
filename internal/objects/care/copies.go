package care

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/desk"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	copyPrefix = "bk_"
	copyDone   = "done"
	planOff    = "off"
	// spare is what a copy leaves free on the server, whose own database is on that disk.
	spare = 1 << 30
)

var _ serverapps.BucketKeeper = (*Care)(nil)

func done(all []serverapps.ServerAppCopy) []serverapps.ServerAppCopy {
	return slices.DeleteFunc(slices.Clone(all), func(x serverapps.ServerAppCopy) bool { return x.Status != copyDone })
}

func newest(all []serverapps.ServerAppCopy) (serverapps.ServerAppCopy, bool) {
	if all = done(all); len(all) == 0 {
		return serverapps.ServerAppCopy{}, false
	}
	return slices.MaxFunc(all, func(a, b serverapps.ServerAppCopy) int { return int(a.Created - b.Created) }), true
}

// beside is the copy of a bucket that goes with one of its app: the first made after it, since a file is there before the
// database names it. Without one it is the newest.
func beside(all []serverapps.ServerAppCopy, at int64) (serverapps.ServerAppCopy, bool) {
	out, ok := newest(all)
	for _, x := range done(all) {
		if x.Created >= at && at > 0 && x.Created < out.Created {
			out = x
		}
	}
	return out, ok
}

// copies follows the copies of the apps: a bucket is copied once a newer one of its app is there.
func (c *Care) copies(ctx context.Context) error {
	from, err := c.copier()
	if errors.Is(err, objects.ErrNotBuilt) {
		return nil
	}
	if err != nil {
		return err
	}
	all, err := c.o.Desk.Kept(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, k := range all {
		if !k.Own || !k.Backup || k.Closed != "" || k.App == "" {
			continue
		}
		app, err := from.List(ctx, k.App)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		last, ok := newest(app.Copies)
		if !ok || c.rests(k.Name, last.ID) {
			continue
		}
		mine, err := from.List(ctx, spec.BucketOf(k.Name))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if is, ok := newest(mine.Copies); ok && is.Created >= last.Created {
			continue
		}
		err = c.save(ctx, from, k, mine, last.Trigger)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.noted(k.Name, last.ID, err)
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (c *Care) save(ctx context.Context, to serverapps.Copier, k desk.Kept, have serverapps.ServerAppCopies, why serverapps.CopyTrigger) error {
	c.one.Lock()
	defer c.one.Unlock()
	need := k.Bytes
	if last, ok := newest(have.Copies); ok {
		need -= last.Size
	}
	if s, ok := to.(serverapps.SharedCopier); ok {
		if free := s.Free(); need > 0 && free > 0 && need > free-spare {
			return run.ErrDisk
		}
	}
	rt, err := c.runtime(ctx, k)
	if err != nil {
		return err
	}
	_, err = to.Save(ctx, rt, serverapps.CopyOrder{
		ID: ids.New(copyPrefix), App: k.At.Name, Machine: k.Machine, Placement: k.At.Placement, Trigger: why, Mode: serverapps.CopyCold,
	}, func(devices.Fetched) {})
	return err
}

// SaveBuckets copies the buckets of an app now.
func (c *Care) SaveBuckets(ctx context.Context, app string, why serverapps.CopyTrigger) error {
	to, err := c.copier()
	if err != nil {
		return err
	}
	all, err := c.ofApp(ctx, app)
	if err != nil {
		return err
	}
	for _, k := range all {
		if !k.Backup || k.Closed != "" {
			continue
		}
		have, err := to.List(ctx, k.At.Name)
		if err != nil {
			return err
		}
		if err := c.save(ctx, to, k, have, why); err != nil {
			return err
		}
	}
	return nil
}

// BucketsBeside says for each copy of an app which of its files in buckets can come back with it.
func (c *Care) BucketsBeside(ctx context.Context, app string, copies []serverapps.ServerAppCopy) (serverapps.ServerAppKeptFiles, error) {
	out := serverapps.ServerAppKeptFiles{Made: map[string]int64{}}
	from, err := c.copier()
	if err != nil {
		return out, err
	}
	all, err := c.o.Desk.Kept(ctx)
	if err != nil {
		return out, err
	}
	for _, k := range all {
		switch {
		case k.App != app:
			continue
		case !k.Own:
			out.Outside++
			continue
		}
		out.Own++
		out.Moving = out.Moving || k.Moving
		have, err := from.List(ctx, k.At.Name)
		if err != nil {
			return out, err
		}
		for _, x := range copies {
			is, ok := beside(have.Copies, x.Created)
			if was, there := out.Made[x.ID]; ok && (!there || is.Created < was) {
				out.Made[x.ID] = is.Created
			}
		}
	}
	return out, nil
}

// ChooseBuckets names the copy each bucket of an app comes back from. Without all only those whose files are gone come. It
// brings their storages up first. For files that are gone it waits while the copies of another server are still read, unless one that
// goes with the app is there.
func (c *Care) ChooseBuckets(ctx context.Context, app string, at int64, all bool) (map[string]string, error) {
	from, err := c.copier()
	if err != nil {
		return nil, err
	}
	have, err := c.ofApp(ctx, app)
	if err != nil {
		return nil, err
	}
	up := map[string]bool{}
	for _, k := range have {
		if !up[k.Storage] {
			if err := c.o.Desk.Up(ctx, k.Storage); err != nil {
				return nil, err
			}
			up[k.Storage] = true
		}
	}
	if have, err = c.ofApp(ctx, app); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, k := range have {
		lost := k.Closed == objects.ClosedGone
		if k.Moving || !lost && (!all || k.Closed != "") {
			continue
		}
		x, err := from.List(ctx, k.At.Name)
		if err != nil {
			return nil, err
		}
		is, ok := beside(x.Copies, at)
		if lost && (!ok || is.Created < at) {
			if err := c.known(ctx, k.At.Name); err != nil {
				return nil, err
			}
			if x, err = from.List(ctx, k.At.Name); err != nil {
				return nil, err
			}
			is, ok = beside(x.Copies, at)
		}
		if ok {
			out[k.Name] = is.ID
		}
	}
	return out, nil
}

func (c *Care) known(ctx context.Context, name string) error {
	if c.o.Read == nil {
		return nil
	}
	late := time.NewTimer(readWait)
	defer late.Stop()
	t := time.NewTicker(readLook)
	defer t.Stop()
	for {
		if read, err := c.o.Read(ctx, name); err != nil || read {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-late.C:
			// A place that does not answer must not keep the app away. What is known counts.
			return nil
		case <-t.C:
		}
	}
}

// BringBucket puts a copy beside a bucket, which goes on being used.
func (c *Care) BringBucket(ctx context.Context, bucket, id, job string, said func(devices.Fetched)) error {
	from, err := c.copier()
	if err != nil {
		return err
	}
	k, err := c.kept(ctx, bucket)
	if err != nil {
		return err
	}
	rt, err := c.runtime(ctx, k)
	if err != nil {
		return err
	}
	return from.Bring(ctx, rt, k.At.Name, k.At.Placement, job, id, said)
}

// SwapBucket exchanges the files of a bucket with those a job put beside it. Nothing writes meanwhile. It can be repeated.
func (c *Care) SwapBucket(ctx context.Context, bucket, job string, back bool) error {
	h, err := c.o.Gate.Hold(ctx, bucket, holdWait)
	if err != nil {
		return err
	}
	defer h.Release()
	k, err := c.kept(ctx, bucket)
	if err != nil {
		return err
	}
	if k.Moving {
		return objects.ErrState
	}
	rt, err := c.runtime(ctx, k)
	if err != nil {
		return err
	}
	x, err := run.CopiesOf(rt)
	if err != nil {
		return err
	}
	if err := x.Swap(ctx, k.At.Name, k.At.Placement, job, back); err != nil {
		if back && errors.Is(err, run.ErrNotFound) {
			return nil
		}
		return err
	}
	if back {
		return nil
	}
	return c.o.Desk.Reopen(ctx, bucket)
}

func (c *Care) DropBucket(ctx context.Context, bucket, job string) error {
	k, err := c.kept(ctx, bucket)
	if errors.Is(err, objects.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	rt, err := c.runtime(ctx, k)
	if err != nil {
		return err
	}
	x, err := run.CopiesOf(rt)
	if err != nil {
		return err
	}
	return x.DropBeside(ctx, k.At.Name, k.At.Placement, job)
}

// Backed is what the page of the storages says about the backup of a bucket.
func (c *Care) Backed(ctx context.Context, bucket string) (objects.BucketBackup, objects.Warning) {
	from, err := c.copier()
	if err != nil {
		return objects.BucketBackup{}, objects.NoBackup
	}
	all, err := from.List(ctx, spec.BucketOf(bucket))
	if err != nil {
		c.o.Log.Warn("the backups of a bucket were not read", "err", err)
		return objects.BucketBackup{}, objects.NoBackup
	}
	last, ok := newest(all.Copies)
	switch {
	case !ok:
		return objects.BucketBackup{}, objects.NoBackup
	case all.Plan.Preset == planOff:
		return objects.BucketBackup{Last: last.Created}, objects.NoBackup
	case c.o.OnThisDisk == nil || c.o.OnThisDisk(last.Places):
		return objects.BucketBackup{Last: last.Created}, objects.SameDisk
	}
	return objects.BucketBackup{Last: last.Created}, ""
}

// Forget deletes the copies of a bucket that was deleted with its files.
func (c *Care) Forget(ctx context.Context, bucket string) {
	from, err := c.copier()
	if err == nil {
		err = from.Forget(ctx, spec.BucketOf(bucket))
	}
	if err != nil && !errors.Is(err, objects.ErrNotBuilt) {
		c.o.Log.Warn("the backups of a bucket that was deleted stay", "err", err)
	}
}
