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

// bucket is the folder of a bucket below those of all apps, once the storage it is in is known here.
func (r *Runtime) bucket(b run.BucketAt) (string, error) {
	if !spec.IsBucket(b.Name) || !spec.PopcansOwn(b.App) || !run.ValidDataPath(b.Folder) {
		return "", run.ErrInvalid
	}
	if _, err := r.find(b.App, b.Placement); err != nil {
		return "", err
	}
	return b.App + "/" + b.Folder, nil
}

func (r *Runtime) SaveBucket(ctx context.Context, b run.BucketAt, v run.Vault, said func(devices.Fetched)) (run.Saved, error) {
	at, err := r.bucket(b)
	if err != nil {
		return run.Saved{}, err
	}
	done, err := r.alone(ctx, b.Name)
	if err != nil {
		return run.Saved{}, err
	}
	defer done()
	about := dumps(b.Name)
	if _, err := r.work(ctx, folders.Job{Fresh: about, Put: &folders.Text{Path: about + "/" + noteName, Text: "{}"}}, nil, nil); err != nil {
		return run.Saved{}, err
	}
	defer r.undump(context.WithoutCancel(ctx), b.Name)
	e, area, err := r.engine(runner{r: r, mounts: []mount{bind(r.c.Folders+"/data/"+at, "/app", true), bind(r.c.Folders+"/data/"+about, "/copy", true)}}, v)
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
	at, err := r.bucket(b)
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
	if free, all, ok := r.disk(ctx); r.full() || ok && free-v.Size < min(all/10, diskFloor) {
		return run.ErrDisk
	}
	if _, err := r.swap(ctx, folders.Swap{App: at, Beside: to}, true); err != nil {
		return err
	}
	if _, err := r.work(ctx, folders.Job{Fresh: to}, nil, nil); err != nil {
		return err
	}
	e, area, err := r.engine(runner{r: r, write: true, mounts: []mount{bind(r.c.Folders+"/data/"+to, "", false)}}, v)
	if err != nil {
		return err
	}
	if err := e.Restore(ctx, area, v.Snapshot, "", backup.Target{Volume: b.Name}, far(said)); err != nil {
		if errors.Is(err, backup.ErrNotFound) {
			return run.ErrNotFound
		}
		return err
	}
	_, err = r.work(ctx, folders.Job{Mark: &folders.Swap{App: at, Beside: to}}, nil, nil)
	return err
}

func (r *Runtime) SwapBucket(ctx context.Context, b run.BucketAt, job string, back bool) error {
	at, err := r.bucket(b)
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
	_, err = r.swap(ctx, folders.Swap{App: at, Beside: to, Back: back}, false)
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
	_, err = r.work(ctx, j, nil, nil)
	return err
}

// asides is held by whoever changes what restores lay beside a bucket. Whoever needs alone too takes that first.
func (r *Runtime) asides(ctx context.Context, bucket string) (func(), error) {
	return r.alone(ctx, bucket+" beside")
}
