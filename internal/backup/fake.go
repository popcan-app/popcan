package backup

import (
	"context"
	"sync"
)

type FakeDevices struct {
	mu       sync.Mutex
	Snaps    []BackupDeviceSnapshot
	Restored [][]BackupDeviceSnapshot
	Dropped  [][]BackupDeviceSnapshot
	Single   []string
	Err      error
	Hold     chan struct{}
}

func (f *FakeDevices) Snapshot(_ context.Context, backupID string) ([]BackupDeviceSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	out := make([]BackupDeviceSnapshot, len(f.Snaps))
	for i, s := range f.Snaps {
		s.Ref = backupID + "/" + s.Device
		out[i] = s
	}
	return out, nil
}

func (f *FakeDevices) SnapshotDevice(_ context.Context, device, backupID string) (BackupDeviceSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return BackupDeviceSnapshot{}, f.Err
	}
	f.Single = append(f.Single, device)
	return BackupDeviceSnapshot{Device: device, Name: "Device " + device, Ref: backupID + "/" + device}, nil
}

func (f *FakeDevices) Restore(_ context.Context, snaps []BackupDeviceSnapshot) error {
	if f.Hold != nil {
		<-f.Hold
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Restored = append(f.Restored, snaps)
	return f.Err
}

func (f *FakeDevices) Drop(_ context.Context, snaps []BackupDeviceSnapshot) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Dropped = append(f.Dropped, snaps)
	return nil
}
