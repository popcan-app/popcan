package backup

import (
	"context"
	"sync"
)

type FakeDevices struct {
	mu       sync.Mutex
	Snaps    []DeviceSnapshot
	Restored [][]DeviceSnapshot
	Dropped  [][]DeviceSnapshot
	Err      error
}

func (f *FakeDevices) Snapshot(_ context.Context, backupID string) ([]DeviceSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	out := make([]DeviceSnapshot, len(f.Snaps))
	for i, s := range f.Snaps {
		s.Ref = backupID + "/" + s.Device
		out[i] = s
	}
	return out, nil
}

func (f *FakeDevices) Restore(_ context.Context, snaps []DeviceSnapshot) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Restored = append(f.Restored, snaps)
	return f.Err
}

func (f *FakeDevices) Drop(_ context.Context, snaps []DeviceSnapshot) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Dropped = append(f.Dropped, snaps)
	return nil
}
