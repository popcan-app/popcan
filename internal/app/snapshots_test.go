package app

import (
	"context"
	"errors"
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
}

func (f *snapFleet) Get(context.Context) (fleet.Device, error) {
	if f.dev == nil {
		return fleet.Device{}, devices.ErrNotFound
	}
	return *f.dev, nil
}

func (f *snapFleet) call(op string) error {
	f.calls = append(f.calls, op)
	if f.fail == op {
		return errors.New(op + " failed")
	}
	return nil
}

func (f *snapFleet) DataUsage(context.Context) (int64, error) { return 0, nil }

func (f *snapFleet) paused(do func() error) error {
	if f.dev == nil {
		return devices.ErrNotFound
	}
	wanted := f.dev.Desired == "running"
	if wanted {
		f.dev.State = devices.Stopped
		if err := f.call("stop"); err != nil {
			return err
		}
	}
	err := do()
	if wanted {
		f.dev.State, f.dev.Connected, f.dev.Ready = devices.Running, f.fail != "connect", f.fail != "connect"
		err = errors.Join(err, f.call("start"))
	}
	return err
}

func (f *snapFleet) ReadData(_ context.Context, do func(fleet.PhoneData) error) error {
	return f.paused(func() error { return do(fleet.PhoneData{Volume: "data"}) })
}

func (f *snapFleet) Make(context.Context) error { return f.call("make") }
func (*snapFleet) Want(context.Context) error   { return nil }

func (f *snapFleet) EmptySnapshot(_ context.Context, name string, _ *uint32) (devices.Snapshot, string, error) {
	return devices.Snapshot{ID: "s-phone", Name: name}, "volume", f.call("empty")
}

func (f *snapFleet) RoomThere(context.Context, int64) (bool, error) { return false, nil }

func (f *snapFleet) FreeThere(context.Context) (int64, bool, error) { return 0, false, nil }

func (f *snapFleet) Replace(_ context.Context, _ string, first func(fleet.PhoneData) error) error {
	return f.paused(func() error {
		if first != nil {
			if err := first(fleet.PhoneData{Volume: "data"}); err != nil {
				return err
			}
		}
		return f.call("restore")
	})
}

func (f *snapFleet) OrderRestore(context.Context, string) error { return f.call("order") }

func (f *snapFleet) DeleteSnapshot(context.Context, string) error {
	return f.call("delete")
}

func (f *snapFleet) Snapshots(context.Context) ([]devices.Snapshot, error) {
	return f.list, f.call("list")
}

func TestThePhoneIsReadWhileItIsOff(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	f := &snapFleet{dev: &fleet.Device{ID: fleet.PhoneID, State: devices.Running, Desired: "running"}}
	s := phoneCopies{m: f, ready: 10 * time.Millisecond}
	read := func(d backup.PhoneData) error {
		if d.Volume != "data" || f.dev.State != devices.Stopped {
			t.Errorf("%+v %s", d, f.dev.State)
		}
		return f.call("read")
	}
	for _, c := range []struct{ fail, desired, calls string }{
		{"", "running", "stop,read,start"},
		{"", "stopped", "read"},
		{"read", "running", "stop,read,start"},
		{"connect", "running", "stop,read,start"},
	} {
		f.fail, f.calls, f.dev.Desired = c.fail, nil, c.desired
		if c.desired == "stopped" {
			f.dev.State = devices.Stopped
		}
		err := s.Read(ctx, read)
		if strings.Join(f.calls, ",") != c.calls || (err == nil) != (c.fail == "") || (c.fail == "connect") != errors.Is(err, fleet.ErrNotRunning) {
			t.Errorf("%+v: %v %v", c, err, f.calls)
		}
	}
	f.fail, f.calls, f.dev.Desired = "", nil, "running"
	if err := s.Restore(ctx, "s-phone", nil); err != nil || strings.Join(f.calls, ",") != "stop,restore,start" {
		t.Fatal(err, f.calls)
	}
	f.calls = nil
	if err := s.Restore(ctx, "s-phone", read); err != nil || strings.Join(f.calls, ",") != "stop,read,restore,start" {
		t.Fatal(err, f.calls)
	}
	f.list = []devices.Snapshot{{ID: "s-1", Name: "Before image update"}, {ID: "s-2", Name: "backup-bk_1"}}
	if l, err := s.Volumes(ctx); err != nil || len(l) != 2 || !l[0].Update || l[1].Update {
		t.Fatalf("%+v %v", l, err)
	}
	f.dev = nil
	if err := s.Read(ctx, read); !errors.Is(err, devices.ErrNotFound) {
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
	l, _ := a.Surfaces.Own.ListPhone(ctx, "", 10)
	if len(l.Items) != 1 || l.Items[0].Status != "failed" || l.Items[0].Trigger != "before-update" {
		t.Fatalf("%+v", l.Items)
	}
}
