package podman

import (
	"context"
	"io"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

var _ run.Hands = (*Runtime)(nil)

// handInto answers the folder of the plan, and the mount of nothing but the app's own folders.
func (r *Runtime) handInto(app string, placement int64) (string, ground, []mount, error) {
	x, err := r.find(app, placement)
	if err != nil {
		return "", ground{}, nil, err
	}
	p, err := r.f.plan(app, x.Next)
	if err != nil {
		return "", ground{}, nil, run.ErrNotFound
	}
	if p.Takes == "" || !p.CanTake(p.Takes) {
		return "", ground{}, nil, run.ErrInvalid
	}
	g, err := r.ground(x.Seat)
	return app + "/" + p.Takes, g, []mount{bind(g.data(app), folders.Apps+"/"+app, false)}, err
}

func (r *Runtime) Hand(ctx context.Context, app string, placement int64, name string, size int64, body io.Reader) (string, error) {
	done, err := r.alone(ctx, app)
	if err != nil {
		return "", err
	}
	defer done()
	folder, g, mounts, err := r.handInto(app, placement)
	if err != nil {
		return "", err
	}
	if err := r.fits(ctx, g, size); err != nil {
		return "", err
	}
	got, err := r.work(ctx, g, folders.Job{Hand: &folders.Handed{Folder: folder, Name: folders.HandName(name)}}, mounts, body)
	return got.Text, err
}

func (r *Runtime) Handed(ctx context.Context, app string, placement int64, name string, wait time.Duration) (bool, error) {
	folder, g, mounts, err := r.handInto(app, placement)
	if err != nil {
		return false, err
	}
	got, err := r.work(ctx, g, folders.Job{Handed: &folders.Handed{Folder: folder, Name: name, Wait: wait}}, mounts, nil)
	return got.In, err
}
