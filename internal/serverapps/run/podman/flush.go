package podman

import (
	"context"
	"io"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

// Flush writes everything the disk of the apps still owes. An app that runs does it, with the sync of its first service.
func (r *Runtime) Flush(ctx context.Context, app string, placement int64) error {
	x := r.record(app)
	if x.Removed || placement != x.Placement {
		return run.ErrPlacement
	}
	there, err := r.list(ctx)
	if err != nil {
		return err
	}
	for name, c := range there {
		if c.Labels[labelApp] == app && c.Labels[labelRole] == roleService && c.runs() {
			code, err := r.session(ctx, name, "0", []string{"sync"}, io.Discard)
			if err == nil && code != 0 {
				err = run.ErrDisk
			}
			return err
		}
	}
	return run.ErrNotFound
}
