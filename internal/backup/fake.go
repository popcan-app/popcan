package backup

import (
	"context"
	"errors"
	"sync"

	"github.com/popcan-app/popcan/internal/fleet"
)

type FakeDevices struct {
	mu       sync.Mutex
	Snaps    []BackupDeviceSnapshot
	Restored [][]BackupDeviceSnapshot
	Dropped  [][]BackupDeviceSnapshot
	Single   []string
	Err      error
	Skipped  string
	// TakenErr is a phone that cannot be asked, Gone one whose snapshots were deleted.
	TakenErr error
	Gone     bool
	Hold     chan struct{}
}

func (f *FakeDevices) Snapshot(_ context.Context, backupID string) ([]BackupDeviceSnapshot, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil || f.Skipped != "" {
		return nil, f.Skipped, f.Err
	}
	out := make([]BackupDeviceSnapshot, len(f.Snaps))
	for i, s := range f.Snaps {
		s.Ref = backupID + "/" + s.Device
		out[i] = s
	}
	return out, "", nil
}

func (f *FakeDevices) SnapshotPhone(_ context.Context, backupID string) (BackupDeviceSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return BackupDeviceSnapshot{}, f.Err
	}
	f.Single = append(f.Single, fleet.PhoneID)
	return BackupDeviceSnapshot{Device: fleet.PhoneID, Name: "Phone", Ref: backupID + "/" + fleet.PhoneID}, nil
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

func (f *FakeDevices) Taken(_ context.Context, backupID string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := errors.Join(f.Err, f.TakenErr); err != nil || f.Gone {
		return nil, err
	}
	out := make([]string, 0, len(f.Snaps))
	for _, s := range f.Snaps {
		out = append(out, backupID+"/"+s.Device)
	}
	return out, nil
}
