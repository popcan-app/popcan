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
	devs  map[string]*fleet.Device
	calls []string
	fail  string
	held  map[string]int
}

func (f *snapFleet) Hold(id string) func() {
	if f.held == nil {
		f.held = map[string]int{}
	}
	f.held[id]++
	return func() { f.held[id]-- }
}

func (f *snapFleet) List(context.Context) ([]fleet.Device, error) {
	out := []fleet.Device{}
	for _, id := range []string{"a", "b"} {
		if d, ok := f.devs[id]; ok {
			out = append(out, *d)
		}
	}
	return out, nil
}

func (f *snapFleet) Get(_ context.Context, id string) (fleet.Device, error) {
	d, ok := f.devs[id]
	if !ok {
		return fleet.Device{}, devices.ErrNotFound
	}
	return *d, nil
}

func (f *snapFleet) call(op, id string) error {
	name := op
	if op != "delete" && f.held[id] == 0 {
		name += " unheld"
	}
	f.calls = append(f.calls, name+" "+id)
	if f.fail == op {
		return errors.New(op + " failed")
	}
	return nil
}

func (f *snapFleet) Stop(_ context.Context, id string) error {
	f.devs[id].State, f.devs[id].Desired = devices.Stopped, "stopped"
	return f.call("stop", id)
}

func (f *snapFleet) Start(_ context.Context, id string) error {
	f.devs[id].State, f.devs[id].Desired, f.devs[id].Connected, f.devs[id].Ready = devices.Running, "running", f.fail != "connect", f.fail != "connect"
	return f.call("start", id)
}

func (f *snapFleet) CreateSnapshot(_ context.Context, id, name string) (devices.Snapshot, error) {
	if f.devs[id].State != devices.Stopped {
		return devices.Snapshot{}, devices.ErrState
	}
	return devices.Snapshot{ID: "s-" + id, Name: name}, f.call("snapshot", id)
}

func (f *snapFleet) RestoreSnapshot(_ context.Context, id, _ string) error {
	if f.devs[id].State != devices.Stopped {
		return devices.ErrState
	}
	return f.call("restore", id)
}

func (f *snapFleet) DeleteSnapshot(_ context.Context, id, _ string) error {
	return f.call("delete", id)
}

func newSnapFleet() *snapFleet {
	return &snapFleet{devs: map[string]*fleet.Device{
		"a": {ID: "a", Name: "Phone", State: devices.Running, Desired: "running"},
		"b": {ID: "b", Name: "Tablet", State: devices.Stopped, Desired: "stopped"},
	}}
}

func TestSnapshotsStopAndStartRunningDevices(t *testing.T) {
	ctx := t.Context()
	f := newSnapFleet()
	s := snapshots{m: f, ready: time.Second}
	full, err := s.Snapshot(ctx, "bk_1")
	if err != nil || len(full) != 1 || full[0].Device != "b" || full[0].Name != "Tablet" {
		t.Fatalf("scheduled backups leave running devices alone: %+v %v", full, err)
	}
	f.calls = nil
	one, err := s.SnapshotDevice(ctx, "a", "bk_2")
	if err != nil || one.Name != "Phone" || strings.Join(f.calls, ",") != "stop a,snapshot a,start a" {
		t.Fatalf("%+v %v %v", one, err, f.calls)
	}
	f.calls = nil
	if _, err := s.SnapshotDevice(ctx, "b", "bk_3"); err != nil || strings.Join(f.calls, ",") != "snapshot b" {
		t.Fatalf("a stopped device stays stopped: %v %v", err, f.calls)
	}
	f.calls = nil
	if err := s.Restore(ctx, []backup.BackupDeviceSnapshot{{Device: "a", Ref: "s-a"}, {Device: "b", Ref: "s-b"}}); err != nil || strings.Join(f.calls, ",") != "stop a,restore a,start a,restore b" {
		t.Fatalf("%v %v", err, f.calls)
	}
	f.fail, f.calls = "start", nil
	if _, err := s.SnapshotDevice(ctx, "a", "bk_4"); err == nil || !slices.Contains(f.calls, "delete a") {
		t.Fatalf("a snapshot whose device did not come back is dropped: %v %v", err, f.calls)
	}
	if _, err := s.SnapshotDevice(ctx, "nope", "bk_5"); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
	f.fail, f.calls = "connect", nil
	s.ready = 10 * time.Millisecond
	if _, err := s.SnapshotDevice(ctx, "a", "bk_6"); !errors.Is(err, fleet.ErrNotRunning) {
		t.Fatalf("a device that does not reconnect fails the backup: %v", err)
	}
}

func TestBackupBeforeUpdateFollowsTheSetting(t *testing.T) {
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.backupBeforeUpdate(ctx, "dnosuch", "image"); err != nil {
		t.Fatalf("off by default: %v", err)
	}
	if err := a.Settings.Set(ctx, "backups.beforeUpdates", "true"); err != nil {
		t.Fatal(err)
	}
	if err := a.backupBeforeUpdate(ctx, "dnosuch", "image"); err == nil {
		t.Fatal("a backup that cannot be taken must stop the update")
	}
	l, _ := a.Surfaces.Backups.List(ctx, "", 10)
	if len(l.Items) != 1 || l.Items[0].Status != "failed" || l.Items[0].Device != "dnosuch" || l.Items[0].Trigger != "before-update" {
		t.Fatalf("%+v", l.Items)
	}
}
