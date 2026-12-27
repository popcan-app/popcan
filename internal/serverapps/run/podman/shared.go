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

// sharedAt is where the shared folders lie in a copy of them.
const sharedAt = "/files"

var _ run.Shares = (*Runtime)(nil)

func (r *Runtime) saveShared(ctx context.Context, name string, v run.Vault, said func(devices.Fetched)) (run.Saved, error) {
	done, err := r.alone(ctx, name)
	if err != nil {
		return run.Saved{}, err
	}
	defer done()
	// Without a file of its own the copy of empty folders would count as none.
	about := dumps(name)
	if _, err := r.work(ctx, folders.Job{Fresh: about, Put: &folders.Text{Path: about + "/" + noteName, Text: "{}"}}, nil, nil); err != nil {
		return run.Saved{}, err
	}
	defer r.undump(context.WithoutCancel(ctx), name)
	e, area, err := r.engine(runner{r: r, mounts: []mount{bind(r.c.Folders+"/shared", sharedAt, true), bind(r.c.Folders+"/data/"+about, "/copy", true)}}, v)
	if err != nil {
		return run.Saved{}, err
	}
	s, err := e.Backup(ctx, area, backup.Source{Volume: name, At: v.At}, v.Tags, far(said))
	if err != nil && !errors.Is(err, backup.ErrPartly) {
		return run.Saved{}, err
	}
	return run.Saved{Snapshot: s.ID, Files: s.Files, Size: s.Size, Unread: s.Unread}, nil
}

func (r *Runtime) bringShared(ctx context.Context, name, to string, v run.Vault, said func(devices.Fetched)) error {
	if free, all, ok := r.disk(ctx); r.full() || ok && free-v.Size < min(all/10, diskFloor) {
		return run.ErrDisk
	}
	if _, err := r.work(ctx, folders.Job{Fresh: to}, nil, nil); err != nil {
		return err
	}
	e, area, err := r.engine(runner{r: r, write: true, mounts: []mount{bind(r.c.Folders+"/data/"+to, "", false)}}, v)
	if err != nil {
		return err
	}
	err = e.Restore(ctx, area, v.Snapshot, "", backup.Target{Volume: name}, far(said))
	if errors.Is(err, backup.ErrNotFound) {
		return run.ErrNotFound
	}
	return err
}

func (r *Runtime) Settle(ctx context.Context, name, job string, s run.Settling) error {
	to, err := beside(name, job)
	if _, ok := spec.SharedIn(name); err != nil || !ok || s.Into == "" {
		return run.ErrInvalid
	}
	done, err := r.alone(ctx, name)
	if err != nil {
		return err
	}
	defer done()
	_, err = r.work(ctx, folders.Job{Settle: &folders.Settled{From: to + sharedAt, Into: s.Into, Over: s.Over}}, []mount{bind(r.c.Folders, folders.Root, false)}, nil)
	if errors.Is(err, folders.ErrNone) {
		return run.ErrNotFound
	}
	return err
}
