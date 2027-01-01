package app

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/disks"
	"github.com/popcan-app/popcan/internal/home/host"
)

const (
	// unplugLook is how often the end of taking a disk out is asked for, unplugMost for how long.
	unplugLook = time.Second
	unplugMost = 2 * time.Minute
)

var errStaysIn = errors.New("the disk was not taken out")

// backupDisks are the disks of this server for the places of the backups, which are opened before the disks are.
type backupDisks struct{ a *App }

func (d backupDisks) Ready(ctx context.Context, id string) (string, error) {
	if d.a.Disks == nil {
		return "", disks.ErrNotReady
	}
	return d.a.Disks.Ready(ctx, id)
}

func (d backupDisks) SharesDrive(ctx context.Context, machine, a, b string) (bool, error) {
	if d.a.Disks == nil {
		return true, disks.ErrNotReady
	}
	return d.a.Disks.SharesDrive(ctx, machine, a, b)
}

func freeAt(folder string) (int64, error) {
	_, free, err := host.OS{}.Statfs(folder)
	return int64(min(free, math.MaxInt64)), err
}

func (a *App) diskComes(ctx context.Context, id string) bool {
	d, err := a.Store.Q.DiskGet(ctx, id)
	return err == nil && d.Comes != 0
}

type diskCloser interface {
	UsedBy(ctx context.Context, id string) ([]disks.DiskThing, error)
	Close(ctx context.Context, id string, anyway bool) (disks.DiskOrder, error)
	Orders(ctx context.Context, disk string) ([]disks.DiskOrder, error)
}

func (a *App) unplugDisk(ctx context.Context, id string) (bool, error) {
	if a.Disks == nil {
		return false, disks.ErrNotReady
	}
	return unplugged(ctx, a.Disks, id, unplugLook)
}

// unplugged takes a disk out on which nothing but backups lies, and waits for the end of that.
func unplugged(ctx context.Context, d diskCloser, id string, every time.Duration) (bool, error) {
	things, err := d.UsedBy(ctx, id)
	if err != nil || slices.ContainsFunc(things, func(x disks.DiskThing) bool { return x.Kind != "backups" }) {
		return false, err
	}
	o, err := d.Close(ctx, id, true)
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, unplugMost)
	defer cancel()
	for o.Code == "" {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(every):
		}
		all, err := d.Orders(ctx, id)
		if err != nil {
			return false, err
		}
		if i := slices.IndexFunc(all, func(x disks.DiskOrder) bool { return x.Number == o.Number }); i >= 0 {
			o = all[i]
		}
	}
	if o.Code != "ok" {
		return false, errors.Join(errStaysIn, errors.New(o.Code))
	}
	return true, nil
}
