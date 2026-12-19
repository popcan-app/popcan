package app

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/diskuse"
	"github.com/popcan-app/popcan/internal/fleet"
)

func (a *App) wireDiskUse(m *fleet.Manager) {
	svc := diskuse.New(diskuse.Options{
		Phone: fleet.PhoneID,
		PhoneDisk: func(ctx context.Context) (diskuse.Disk, bool) {
			d, err := m.Get(ctx)
			if err != nil || !d.Connected || !slices.Contains(d.Features, deviceapi.FeatureStorage) {
				return diskuse.Disk{}, false
			}
			var st deviceapi.Storage
			if m.Do(ctx, func(c *deviceapi.Client) error {
				var err error
				st, err = c.DeviceStorage(ctx)
				return err
			}) != nil || st.DataTotal <= 0 {
				return diskuse.Disk{}, false
			}
			return diskuse.Disk{Total: st.DataTotal, Free: st.DataTotal - st.DataBytes}, true
		},
		DataDisk: func(ctx context.Context) (diskuse.Disk, bool) {
			u, err := a.Housekeeping.Usage(ctx)
			return diskuse.Disk{Total: u.DiskTotal, Free: u.DiskFree}, err == nil && u.DiskTotal > 0
		},
		Popcan: func(ctx context.Context) (int64, error) {
			u, err := a.Housekeeping.Usage(ctx)
			var n int64
			for _, p := range u.Parts {
				n += p.Bytes
			}
			return n, err
		},
		Provider: m.DiskUsage,
	})
	diskuse.Register(a.API, svc)
}
