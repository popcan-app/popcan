package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
)

type snapFleet struct {
	list  []devices.Snapshot
	dev   *fleet.Device
	calls []string
	fail  string
	held  int
}

func (f *snapFleet) Hold() func() {
	f.held++
	return func() { f.held-- }
}

func (f *snapFleet) Get(context.Context) (fleet.Device, error) {
	if f.dev == nil {
		return fleet.Device{}, devices.ErrNotFound
	}
	return *f.dev, nil
}

func (f *snapFleet) call(op string) error {
	name := op
	if op != "delete" && f.held == 0 {
		name += " unheld"
	}
	f.calls = append(f.calls, name)
	if f.fail == op {
		return errors.New(op + " failed")
	}
	return nil
}

func (f *snapFleet) Stop(context.Context) error {
	f.dev.State, f.dev.Desired = devices.Stopped, "stopped"
	return f.call("stop")
}

func (f *snapFleet) Start(context.Context) error {
	f.dev.State, f.dev.Desired, f.dev.Connected, f.dev.Ready = devices.Running, "running", f.fail != "connect", f.fail != "connect"
	return f.call("start")
}

func (f *snapFleet) CreateSnapshot(_ context.Context, name string) (devices.Snapshot, error) {
	if f.dev.State != devices.Stopped {
		return devices.Snapshot{}, devices.ErrState
	}
	return devices.Snapshot{ID: "s-phone", Name: name}, f.call("snapshot")
}

func (f *snapFleet) RestoreSnapshot(context.Context, string) error {
	if f.dev.State != devices.Stopped {
		return devices.ErrState
	}
	return f.call("restore")
}

func (f *snapFleet) DeleteSnapshot(context.Context, string) error {
	return f.call("delete")
}

func (f *snapFleet) Snapshots(context.Context) ([]devices.Snapshot, error) {
	return f.list, f.call("list")
}

func TestOnlySnapshotsOfABackupCountAsItsOwn(t *testing.T) {
	t.Parallel()
	f := &snapFleet{list: []devices.Snapshot{{ID: "s-1", Name: "backup-bk_1"}, {ID: "s-2", Name: "backup-bk_12"}, {ID: "s-3", Name: "Before the trip"}}}
	refs, err := snapshots{m: f}.Taken(t.Context(), "bk_1")
	if err != nil || !slices.Equal(refs, []string{"s-1"}) {
		t.Fatal(refs, err)
	}
	f.fail = "list"
	if refs, err := (snapshots{m: f}).Taken(t.Context(), "bk_1"); err == nil || refs != nil {
		t.Fatal(refs, err)
	}
}

func TestArchivesOfBackupsAreLookedAtAgainAfterAnError(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ fails, calls int }{{0, 1}, {1, 2}, {9, 3}} {
		calls := 0
		adoptBackups(t.Context(), func(context.Context) error {
			calls++
			if calls <= tc.fails {
				return errors.New("the engine does not answer")
			}
			return nil
		}, []time.Duration{0, 0}, store.NopLogger())
		if calls != tc.calls {
			t.Errorf("%d failures: looked %d times", tc.fails, calls)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	adoptBackups(ctx, func(context.Context) error { cancel(); return errors.New("late") }, []time.Duration{time.Hour}, store.NopLogger())
}

func TestSnapshotsStopAndStartRunningDevices(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	f := &snapFleet{dev: &fleet.Device{ID: fleet.PhoneID, Name: "Phone", State: devices.Stopped, Desired: "stopped"}}
	s := snapshots{m: f, ready: time.Second, log: store.NopLogger()}
	full, _, err := s.Snapshot(ctx, "bk_1")
	if err != nil || len(full) != 1 || full[0].Device != fleet.PhoneID || full[0].Name != "Phone" {
		t.Fatalf("stopped phone snapshot: %+v %v", full, err)
	}
	f.dev = &fleet.Device{ID: fleet.PhoneID, Name: "Phone", State: devices.Running, Desired: "running"}
	full, _, err = s.Snapshot(ctx, "bk_run")
	if err != nil || len(full) != 0 {
		t.Fatalf("scheduled backups leave running phone alone: %+v %v", full, err)
	}
	f.calls = nil
	one, err := s.SnapshotPhone(ctx, "bk_2")
	if err != nil || one.Name != "Phone" || strings.Join(f.calls, ",") != "stop,snapshot,start" {
		t.Fatalf("%+v %v %v", one, err, f.calls)
	}
	f.dev.State, f.dev.Desired, f.calls = devices.Stopped, "stopped", nil
	if _, err := s.SnapshotPhone(ctx, "bk_3"); err != nil || strings.Join(f.calls, ",") != "snapshot" {
		t.Fatalf("a stopped phone stays stopped: %v %v", err, f.calls)
	}
	f.dev.State, f.dev.Desired, f.calls = devices.Running, "running", nil
	if err := s.Restore(ctx, []backup.BackupDeviceSnapshot{{Device: fleet.PhoneID, Ref: "s-phone"}}); err != nil || strings.Join(f.calls, ",") != "stop,restore,start" {
		t.Fatalf("%v %v", err, f.calls)
	}
	f.fail, f.calls = "start", nil
	if _, err := s.SnapshotPhone(ctx, "bk_4"); err == nil || !slices.Contains(f.calls, "delete") {
		t.Fatalf("a snapshot whose phone did not come back is dropped: %v %v", err, f.calls)
	}
	f.fail, f.calls = "connect", nil
	s.ready = 10 * time.Millisecond
	if _, err := s.SnapshotPhone(ctx, "bk_6"); !errors.Is(err, fleet.ErrNotRunning) {
		t.Fatalf("a phone that does not reconnect fails the backup: %v", err)
	}
	f.dev = nil
	if _, err := s.SnapshotPhone(ctx, "bk_5"); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestBackupBeforeUpdateFollowsTheSetting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.backupBeforeUpdate(ctx, "image"); err != nil {
		t.Fatalf("off by default: %v", err)
	}
	if err := a.Settings.Set(ctx, "backups.beforeUpdates", "true"); err != nil {
		t.Fatal(err)
	}
	if err := a.backupBeforeUpdate(ctx, "image"); err == nil {
		t.Fatal("a backup that cannot be taken must stop the update")
	}
	l, _ := a.Surfaces.Backups.List(ctx, "", 10)
	if len(l.Items) != 1 || l.Items[0].Status != "failed" || !l.Items[0].PhoneOnly || l.Items[0].Trigger != "before-update" {
		t.Fatalf("%+v", l.Items)
	}
}
