package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/store"
)

type sizedFleet struct {
	*snapFleet
	size int64
	err  error
}

func (f sizedFleet) CreateSnapshot(ctx context.Context, name string) (devices.Snapshot, error) {
	if f.err != nil {
		return devices.Snapshot{}, f.err
	}
	s, err := f.snapFleet.CreateSnapshot(ctx, name)
	s.Size = f.size
	return s, err
}

func TestABackupTellsWhyThePhoneIsNotInIt(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		state   devices.State
		fail    string
		err     error
		skipped string
		calls   string
	}{
		"off":                   {state: devices.Stopped, calls: "snapshot"},
		"on":                    {state: devices.Running, skipped: backup.SkippedRunning},
		"coming up":             {state: devices.Starting, skipped: backup.SkippedRunning},
		"without a container":   {state: devices.Missing, skipped: backup.SkippedFailed},
		"the copy fails":        {state: devices.Stopped, fail: "snapshot", skipped: backup.SkippedFailed, calls: "snapshot"},
		"turned on just before": {state: devices.Stopped, err: devices.ErrState, skipped: backup.SkippedRunning},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := &snapFleet{dev: &fleet.Device{ID: fleet.PhoneID, Name: "Phone", State: c.state}, fail: c.fail}
			release := f.Hold()
			defer release()
			got, skipped, err := snapshots{m: sizedFleet{f, 42, c.err}, log: store.NopLogger()}.Snapshot(t.Context(), "bk_1")
			if err != nil || skipped != c.skipped || strings.Join(f.calls, ",") != c.calls {
				t.Fatalf("%q %v %v", skipped, err, f.calls)
			}
			if in := len(got) == 1 && got[0].Size == 42; in != (c.skipped == "") {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestAPhoneBackupKnowsItsSize(t *testing.T) {
	t.Parallel()
	f := &snapFleet{dev: &fleet.Device{ID: fleet.PhoneID, Name: "Phone", State: devices.Stopped, Desired: "stopped"}}
	if one, err := (snapshots{m: sizedFleet{f, 42, nil}, ready: time.Second, log: store.NopLogger()}).SnapshotPhone(t.Context(), "bk_1"); err != nil || one.Size != 42 {
		t.Fatalf("%+v %v", one, err)
	}
}

func TestTheServerStartsAfterARestoreWithThePhoneAsItWas(t *testing.T) {
	t.Parallel()
	for _, c := range [][2]string{{"stopped", "running"}, {"running", "stopped"}} {
		data := t.TempDir()
		cfg := config.Config{DataDir: data, Listen: ":0"}
		build := func() *App {
			t.Helper()
			a, err := Build(t.Context(), cfg, filepath.Join(data, "popcan.db"), store.NopLogger())
			if err != nil {
				t.Fatal(err)
			}
			return a
		}
		st, err := store.Open(t.Context(), filepath.Join(data, "popcan.db"))
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(settings.New(st.Q, time.Now, settings.Builtin).Set(t.Context(), "devices.provider", "fake"), st.Close()); err != nil {
			t.Fatal(err)
		}
		a := build()
		set := func(state string) {
			t.Helper()
			if _, err := a.Fleet.EnsurePhone(t.Context()); err != nil {
				t.Fatal(err)
			}
			if _, err := a.Store.DB.ExecContext(t.Context(), "UPDATE devices SET state = ?", state); err != nil {
				t.Fatal(err)
			}
		}
		set(c[0])
		a.Surfaces.Backups.SetDevices(nil)
		it, err := a.Surfaces.Backups.Create(t.Context(), "manual")
		if err != nil {
			t.Fatal(err)
		}
		set(c[1])
		if _, err := a.Surfaces.Backups.Restore(t.Context(), it.ID, backup.RestoreRequest{}); err != nil {
			t.Fatal(err)
		}
		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := backup.ApplyPending(data); err != nil {
			t.Fatal(err)
		}
		a = build()
		r, err := a.Fleet.EnsurePhone(t.Context())
		if cerr := a.Close(); err != nil || cerr != nil || r.State != c[1] {
			t.Fatalf("the phone is wanted %q, want %q: %v %v", r.State, c[1], err, cerr)
		}
	}
}
