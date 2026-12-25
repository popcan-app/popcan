package backup

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
)

type FakeDevices struct {
	mu       sync.Mutex
	Snaps    []BackupDeviceSnapshot
	Restored [][]BackupDeviceSnapshot
	Dropped  [][]BackupDeviceSnapshot
	Single   []string
	Ordered  []string
	Err      error
	// Late is the error of a phone that is not back after its copy.
	Late error
	// CopiesErr is a phone that cannot be asked.
	CopiesErr error
	Hold      chan struct{}
	Loose     []PhoneCopy
	// Busy is a copy that unfinished work may still put back.
	Busy string
}

func (f *FakeDevices) SnapshotPhone(_ context.Context, backupID string) (BackupDeviceSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return BackupDeviceSnapshot{}, f.Err
	}
	f.Single = append(f.Single, fleet.PhoneID)
	return BackupDeviceSnapshot{Device: fleet.PhoneID, Name: "Phone", Ref: backupID + "/" + fleet.PhoneID}, f.Late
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

func (f *FakeDevices) OrderRestore(_ context.Context, snap BackupDeviceSnapshot) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Ordered = append(f.Ordered, snap.Ref)
	return f.Err
}

func (f *FakeDevices) Drop(_ context.Context, snaps []BackupDeviceSnapshot) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Busy != "" && slices.ContainsFunc(snaps, func(d BackupDeviceSnapshot) bool { return d.Ref == f.Busy }) {
		return devices.ErrState
	}
	f.Dropped = append(f.Dropped, snaps)
	return nil
}

func (f *FakeDevices) Taken(context.Context, string) ([]string, error) { return nil, f.Err }

func (f *FakeDevices) Copies(context.Context) ([]PhoneCopy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Loose, errors.Join(f.Err, f.CopiesErr)
}
