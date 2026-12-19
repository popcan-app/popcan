package app

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/diskuse"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/housekeeping"
)

type diskPhone interface {
	Get(ctx context.Context) (fleet.Device, error)
	Storage(ctx context.Context) (deviceapi.Storage, error)
}

type diskData interface {
	Usage(ctx context.Context) (housekeeping.StorageUsage, error)
}

type fleetStorage struct{ *fleet.Manager }

func (f fleetStorage) Storage(ctx context.Context) (deviceapi.Storage, error) {
	var st deviceapi.Storage
	err := f.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		st, err = c.DeviceStorage(ctx)
		return err
	})
	return st, err
}

func phoneDisk(p diskPhone) func(context.Context) (diskuse.Disk, bool) {
	return func(ctx context.Context) (diskuse.Disk, bool) {
		d, err := p.Get(ctx)
		if err != nil || !d.Connected || !slices.Contains(d.Features, deviceapi.FeatureStorage) {
			return diskuse.Disk{}, false
		}
		st, err := p.Storage(ctx)
		if err != nil || st.DataTotal <= 0 {
			return diskuse.Disk{}, false
		}
		return diskuse.Disk{Total: st.DataTotal, Free: st.DataTotal - st.DataBytes}, true
	}
}

func dataDir(h diskData) func(context.Context) (diskuse.DataDir, error) {
	return func(ctx context.Context) (diskuse.DataDir, error) {
		u, err := h.Usage(ctx)
		if err != nil {
			return diskuse.DataDir{}, err
		}
		d := diskuse.DataDir{Total: u.DiskTotal, Free: u.DiskFree}
		for _, p := range u.Parts {
			d.Bytes += max(p.Bytes, 0)
		}
		return d, nil
	}
}

func (a *App) wireDiskUse(m *fleet.Manager) {
	svc := diskuse.New(diskuse.Options{
		Phone:     fleet.PhoneID,
		PhoneDisk: phoneDisk(fleetStorage{m}),
		Data:      dataDir(a.Housekeeping),
		Provider:  m.DiskUsage,
	})
	diskuse.Register(a.API, svc)
}
