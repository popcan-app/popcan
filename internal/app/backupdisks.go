package app

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/disks"
	"github.com/popcan-app/popcan/internal/home/host"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	// orderLook is how often the end of an order about a disk is asked for, orderMost for how long.
	orderLook = time.Second
	orderMost = 2 * time.Minute
)

var errStaysIn = errors.New("the disk was not taken out")

// backupDisks are the disks of this server for the places of the backups.
type backupDisks struct{ a *App }

func (d backupDisks) Ready(ctx context.Context, id string) (string, error) {
	return d.a.Disks.Ready(ctx, id)
}

func (d backupDisks) SharesDrive(ctx context.Context, machine, a, b string) (bool, error) {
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

type diskOrders interface {
	Orders(ctx context.Context, disk string) ([]disks.DiskOrder, error)
}

type diskCloser interface {
	diskOrders
	UsedBy(ctx context.Context, id string) ([]disks.DiskThing, error)
	Close(ctx context.Context, id string, anyway bool) (disks.DiskOrder, error)
}

type diskOpener interface {
	diskOrders
	Use(ctx context.Context, id string, in disks.DiskUseInput) (disks.DiskOrder, error)
}

func (a *App) unplugDisk(ctx context.Context, id string) (bool, error) {
	return unplugged(ctx, a.Disks, id, orderLook)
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
	code, err := ended(ctx, d, id, o, every)
	if err != nil {
		return false, err
	}
	if code != "ok" {
		return false, errors.Join(errStaysIn, errors.New(code))
	}
	return true, nil
}

func (a *App) openDisk(ctx context.Context, id string) error {
	return openedDisk(ctx, a.Disks, id, orderLook)
}

// openedDisk begins to use a disk another Popcan left backups on.
func openedDisk(ctx context.Context, d diskOpener, id string, every time.Duration) error {
	o, err := d.Use(ctx, id, disks.DiskUseInput{UsedFor: "backups"})
	if errors.Is(err, disks.ErrNotFound) {
		return errors.Join(engine.ErrPlaceGone, err)
	}
	if err != nil {
		return err
	}
	code, err := ended(ctx, d, id, o, every)
	switch {
	case err != nil:
		return err
	case code == "ok":
		return nil
	case code == "away":
		return engine.ErrPlaceGone
	}
	return errors.Join(engine.ErrFailed, errors.New("the disk was not opened: "+code))
}

// ended waits for the end of an order about a disk.
func ended(ctx context.Context, d diskOrders, id string, o disks.DiskOrder, every time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, orderMost)
	defer cancel()
	for o.Code == "" {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(every):
		}
		all, err := d.Orders(ctx, id)
		if err != nil {
			return "", err
		}
		if i := slices.IndexFunc(all, func(x disks.DiskOrder) bool { return x.Number == o.Number }); i >= 0 {
			o = all[i]
		}
	}
	return o.Code, nil
}

// popcanDisks are the connected disks a Popcan used, this one or another.
func (a *App) popcanDisks(ctx context.Context) ([]backup.ArrivalDisk, error) {
	l, err := a.Disks.List(ctx)
	if err != nil {
		return nil, err
	}
	return onesOfPopcan(l), nil
}

func onesOfPopcan(l disks.DiskList) []backup.ArrivalDisk {
	var out []backup.ArrivalDisk
	for _, s := range l.Servers {
		if !s.Main {
			continue
		}
		drives := slices.Clone(s.New)
		for _, d := range s.Disks {
			if !d.Main {
				drives = append(drives, d.Drives...)
			}
		}
		for _, v := range drives {
			i := slices.IndexFunc(v.Parts, func(p disks.DiskDrivePart) bool { return p.Disk != "" })
			if v.Print == "" || v.Contents != string(wire.DrivePopcan) || i < 0 {
				continue
			}
			id := v.Parts[i].Disk
			if !slices.ContainsFunc(out, func(x backup.ArrivalDisk) bool { return x.ID == id }) {
				out = append(out, backup.ArrivalDisk{ID: id, Model: strings.TrimSpace(v.Maker + " " + v.Model), Serial: v.Serial, Size: v.Size})
			}
		}
	}
	return out
}
