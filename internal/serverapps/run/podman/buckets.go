package podman

import (
	"context"
	"errors"

	backup "github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var _ run.Buckets = (*Runtime)(nil)

// bucket is the folder of a bucket below those of all apps, and the disk of the storage it is in, once that is known here.
func (r *Runtime) bucket(b run.BucketAt) (string, ground, error) {
	if !spec.IsBucket(b.Name) || !spec.PopcansOwn(b.App) || !run.ValidDataPath(b.Folder) {
		return "", ground{}, run.ErrInvalid
	}
	x, err := r.find(b.App, b.Placement)
	if err != nil {
		return "", ground{}, err
	}
	g, err := r.ground(x.Seat)
	return b.App + "/" + b.Folder, g, err
}

func (r *Runtime) SaveBucket(ctx context.Context, b run.BucketAt, v run.Vault, said func(devices.Fetched)) (run.Saved, error) {
	at, g, err := r.bucket(b)
	if err != nil {
		return run.Saved{}, err
	}
	done, err := r.alone(ctx, b.Name)
	if err != nil {
		return run.Saved{}, err
	}
	defer done()
	about := dumps(b.Name)
	if _, err := r.work(ctx, g, folders.Job{Fresh: about, Put: &folders.Text{Path: about + "/" + noteName, Text: "{}"}}, nil, nil); err != nil {
		return run.Saved{}, err
	}
	defer r.undump(context.WithoutCancel(ctx), g, b.Name)
	e, area, err := r.engine(runner{r: r, mounts: []mount{bind(g.data(at), "/app", true), bind(g.data(about), "/copy", true)}}, v)
	if err != nil {
		return run.Saved{}, err
	}
	s, err := e.Backup(ctx, area, backup.Source{Volume: b.Name, At: v.At}, v.Tags, far(said))
	if err != nil && !errors.Is(err, backup.ErrPartly) {
		return run.Saved{}, err
	}
	return run.Saved{Snapshot: s.ID, Files: s.Files, Size: s.Size, Unread: s.Unread}, nil
}

func (r *Runtime) BringBucket(ctx context.Context, b run.BucketAt, job string, v run.Vault, said func(devices.Fetched)) error {
	at, g, err := r.bucket(b)
	if err != nil {
		return err
	}
	to, err := beside(b.Name, job)
	if err != nil {
		return err
	}
	done, err := r.alone(ctx, b.Name)
	if err != nil {
		return err
	}
	defer done()
	still, err := r.asides(ctx, b.Name)
	if err != nil {
		return err
	}
	defer still()
	if err := r.fits(ctx, g, v.Size); err != nil {
		return err
	}
	if _, err := r.swap(ctx, g, folders.Swap{App: at, Beside: to}, true); err != nil {
		return err
	}
	if _, err := r.work(ctx, g, folders.Job{Fresh: to}, nil, nil); err != nil {
		return err
	}
	e, area, err := r.engine(runner{r: r, write: true, mounts: []mount{bind(g.data(to), "", false)}}, v)
	if err != nil {
		return err
	}
	if err := e.Restore(ctx, area, v.Snapshot, "", backup.Target{Volume: b.Name}, far(said)); err != nil {
		if errors.Is(err, backup.ErrNotFound) {
			return run.ErrNotFound
		}
		return err
	}
	_, err = r.work(ctx, g, folders.Job{Mark: &folders.Swap{App: at, Beside: to}}, nil, nil)
	return err
}

func (r *Runtime) SwapBucket(ctx context.Context, b run.BucketAt, job string, back bool) error {
	at, g, err := r.bucket(b)
	if err != nil {
		return err
	}
	to, err := beside(b.Name, job)
	if err != nil {
		return err
	}
	done, err := r.alone(ctx, b.Name)
	if err != nil {
		return err
	}
	defer done()
	still, err := r.asides(ctx, b.Name)
	if err != nil {
		return err
	}
	defer still()
	_, err = r.swap(ctx, g, folders.Swap{App: at, Beside: to, Back: back}, false)
	return err
}

func (r *Runtime) DropBucket(ctx context.Context, b run.BucketAt, job string) error {
	if !spec.IsBucket(b.Name) {
		return run.ErrInvalid
	}
	var j folders.Job
	if job != "" {
		to, err := beside(b.Name, job)
		if err != nil {
			return err
		}
		j.Drop = to
	}
	done, err := r.asides(ctx, b.Name)
	if err != nil {
		return err
	}
	defer done()
	if job == "" {
		j.Besides = b.Name
		// A copy that runs reads the bucket and its own folder there, nothing else beside it.
		select {
		case r.live(b.Name).copying <- struct{}{}:
			defer func() { <-r.live(b.Name).copying }()
		default:
			j.Spare = dumps(b.Name)
		}
	}
	return r.dropOn(ctx, b.App, j)
}

// dropOn deletes on the disk of the storage, or on all there are when nobody knows any more which one it had.
func (r *Runtime) dropOn(ctx context.Context, app string, j folders.Job) error {
	if app != "" {
		g, err := r.groundOf(app)
		if err == nil {
			_, err = r.work(ctx, g, j, nil, nil)
		}
		return err
	}
	var errs []error
	for _, g := range r.grounds() {
		_, err := r.work(ctx, g, j, nil, nil)
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// asides is held by whoever changes what restores lay beside a bucket. Whoever needs alone too takes that first.
func (r *Runtime) asides(ctx context.Context, bucket string) (func(), error) {
	return r.alone(ctx, bucket+" beside")
}
