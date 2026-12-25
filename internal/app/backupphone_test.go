package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

type sizedFleet struct {
	*snapFleet
	size int64
}

func (f sizedFleet) CreateSnapshot(ctx context.Context, name string) (devices.Snapshot, error) {
	s, err := f.snapFleet.CreateSnapshot(ctx, name)
	s.Size = f.size
	return s, err
}

func backedUp(t *testing.T, a *App) backup.OwnBackup {
	t.Helper()
	it, err := a.Surfaces.Own.CreateNow(t.Context())
	if err != nil || it.Status != "done" {
		t.Fatalf("%+v %v", it, err)
	}
	return it
}

// putBack prepares a restore that the next start applies.
func putBack(t *testing.T, a *App, id string) {
	t.Helper()
	if _, err := a.Surfaces.Own.Restore(t.Context(), id, ""); err != nil {
		t.Fatal(err)
	}
	a.Surfaces.Backups.Wait()
	st, err := a.Surfaces.Own.Status(t.Context())
	if err != nil || st.LastRestore == nil || st.LastRestore.Error != "" || !st.LastRestore.NeedsRestart {
		t.Fatalf("%+v %v", st.LastRestore, err)
	}
}

func TestAPhoneBackupKnowsItsSize(t *testing.T) {
	t.Parallel()
	f := &snapFleet{dev: &fleet.Device{ID: fleet.PhoneID, Name: "Phone", State: devices.Stopped, Desired: "stopped"}}
	if one, err := (snapshots{m: sizedFleet{f, 42}, ready: time.Second, log: store.NopLogger()}).SnapshotPhone(t.Context(), "bk_1"); err != nil || one.Size != 42 {
		t.Fatalf("%+v %v", one, err)
	}
}

func TestTheServerStartsAfterARestoreWithThePhoneAsItWas(t *testing.T) {
	t.Parallel()
	for _, c := range [][2]string{{"stopped", "running"}, {"running", "stopped"}} {
		data := t.TempDir()
		cfg := config.Config{DataDir: data, Listen: ":0"}
		engine := enginetest.NewFake()
		build := func() *App {
			t.Helper()
			a, err := Build(t.Context(), cfg, filepath.Join(data, "popcan.db"), store.NopLogger(), WithBackupEngine(engine))
			if err != nil {
				t.Fatal(err)
			}
			if err := a.Surfaces.Own.EnsureKey(t.Context()); err != nil {
				t.Fatal(err)
			}
			return a
		}
		st, err := store.Open(t.Context(), storetest.In(t, data))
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
		id := backedUp(t, a).ID
		set(c[1])
		putBack(t, a, id)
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
