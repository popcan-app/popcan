package backup

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const oldToken = "pcs_before"

func wantPhone(t *testing.T, st *store.Store, state string) {
	t.Helper()
	q := "DELETE FROM devices"
	if state != "" {
		q = "INSERT INTO devices (id, name, kind, state, sidecar_token, created_at, updated_at) VALUES ('" + fleet.PhoneID + "', 'Phone', 'phone', '" + state + "', '" + oldToken + "', 1, 1) ON CONFLICT (id) DO UPDATE SET state = excluded.state"
	}
	if _, err := st.DB.ExecContext(t.Context(), q); err != nil {
		t.Fatal(err)
	}
}

func wantedPhone(t *testing.T, st *store.Store) string {
	t.Helper()
	rows, err := st.DB.QueryContext(t.Context(), "SELECT state FROM devices WHERE id = ? AND sidecar_token = ?", fleet.PhoneID, oldToken)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	state := ""
	for rows.Next() {
		if err := rows.Scan(&state); err != nil {
			t.Fatal(err)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return state
}

func reopen(t *testing.T, data string) *store.Store {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(data, nameDB))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := KeepPhone(t.Context(), st, data); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestARestoreLeavesThePhoneOnOrOffAsItWas(t *testing.T) {
	t.Parallel()
	_, made, fresh, _ := setup(t)
	if err := made.Close(); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ backup, before, want string }{
		"on, the backup says off":           {"stopped", "running", "running"},
		"off, the backup says on":           {"running", "stopped", "stopped"},
		"on in both":                        {"running", "running", "running"},
		"off in both":                       {"stopped", "stopped", "stopped"},
		"a server that never had a phone":   {"running", "", "stopped"},
		"a backup from before the phone":    {"", "running", "running"},
		"a backup without it, phone is off": {"", "stopped", "stopped"},
		"no phone at all":                   {"", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data := t.TempDir()
			if err := os.CopyFS(data, os.DirFS(fresh)); err != nil {
				t.Fatal(err)
			}
			st := reopen(t, data)
			svc := New(st.DB, st.Q, data, "test", time.Now)
			wantPhone(t, st, c.backup)
			it, err := svc.Create(t.Context(), "manual")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.Restore(t.Context(), it.ID, RestoreRequest{}); err != nil {
				t.Fatal(err)
			}
			// The server is killed: its last word is still in the write-ahead log.
			wantPhone(t, st, c.before)
			if info, err := os.Stat(filepath.Join(data, nameDB+"-wal")); err != nil || info.Size() == 0 {
				t.Fatal("nothing in the log:", err)
			}
			if _, err := ApplyPending(data); err != nil {
				t.Fatal(err)
			}
			for _, end := range []string{"-wal", "-shm"} {
				if _, err := os.Lstat(filepath.Join(data, nameDB+end)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("the restored database got a %s of another: %v", end, err)
				}
			}
			now := reopen(t, data)
			if got := wantedPhone(t, now); got != c.want {
				t.Fatalf("the phone is %q, want %q", got, c.want)
			}
		})
	}
}

func TestAnInterruptedRestoreKeepsWhetherThePhoneIsOn(t *testing.T) {
	t.Parallel()
	svc, st, staged, _ := setup(t)
	if err := errors.Join(os.WriteFile(filepath.Join(staged, nameKey), []byte("k"), 0o600), os.MkdirAll(filepath.Join(staged, dirSkills), 0o700), os.WriteFile(filepath.Join(staged, dirSkills, "a.md"), []byte("a"), 0o600)); err != nil {
		t.Fatal(err)
	}
	wantPhone(t, st, "running")
	it, err := svc.Create(t.Context(), "manual")
	if err != nil {
		t.Fatal(err)
	}
	wantPhone(t, st, "stopped")
	if _, err := svc.Restore(t.Context(), it.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	apply := func(t *testing.T, cut int) (data string, moves int, err error) {
		t.Helper()
		data = t.TempDir()
		if err := os.CopyFS(data, os.DirFS(staged)); err != nil {
			t.Fatal(err)
		}
		_, err = applyPending(data, func(from, to string) error {
			if moves++; moves > cut {
				return errors.New("power cut")
			}
			return os.Rename(from, to)
		})
		return data, moves, err
	}
	_, all, err := apply(t, 1000)
	if err != nil || all < 6 {
		t.Fatal(all, err)
	}
	for cut := range all {
		t.Run(strconv.Itoa(cut), func(t *testing.T) {
			t.Parallel()
			data, _, err := apply(t, cut)
			if err == nil {
				t.Fatal("not cut off")
			}
			if _, err := ApplyPending(data); err != nil {
				t.Fatal(err)
			}
			if got := wantedPhone(t, reopen(t, data)); got != "stopped" {
				t.Fatalf("the phone is %q", got)
			}
		})
	}
}

func TestAPhoneTheBackupDoesNotKnowComesBackWhole(t *testing.T) {
	t.Parallel()
	svc, st, data, _ := setup(t)
	it, err := svc.Create(t.Context(), "manual")
	if err != nil {
		t.Fatal(err)
	}
	wantPhone(t, st, "running")
	if _, err := st.DB.ExecContext(t.Context(), `UPDATE devices SET name = 'Mine', cpu_millis = 2000, memory_mib = 4096, identity = '{"model":"Test"}', updated_at = 9, peer_uid = 10026`); err != nil {
		t.Fatal(err)
	}
	before, err := st.Q.GetDevice(t.Context(), fleet.PhoneID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Restore(t.Context(), it.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if _, err := ApplyPending(data); err != nil {
		t.Fatal(err)
	}
	if after, err := reopen(t, data).Q.GetDevice(t.Context(), fleet.PhoneID); err != nil || after != before {
		t.Fatalf("%+v, want %+v: %v", after, before, err)
	}
}

func TestTheOwnersNextWordAboutThePhoneCounts(t *testing.T) {
	svc, st, data, _ := setup(t)
	wantPhone(t, st, "stopped")
	it, _ := svc.Create(t.Context(), "manual")
	wantPhone(t, st, "running")
	if _, err := svc.Restore(t.Context(), it.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if _, err := ApplyPending(data); err != nil {
		t.Fatal(err)
	}
	cut := reopen(t, data)
	_ = cut.Close()
	again := reopen(t, data)
	if got := wantedPhone(t, again); got != "running" {
		t.Fatalf("a start that was cut off: %q", got)
	}
	if err := New(again.DB, again.Q, data, "test", time.Now).Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantPhone(t, again, "stopped")
	_ = again.Close()
	if got := wantedPhone(t, reopen(t, data)); got != "stopped" {
		t.Fatalf("the restore speaks over the owner at the next start: %q", got)
	}
}

func TestADatabaseThatCannotBeReadLeavesTheBackupsWord(t *testing.T) {
	svc, st, data, _ := setup(t)
	wantPhone(t, st, "running")
	if err := st.Q.SetDeviceMaintenance(t.Context(), db.SetDeviceMaintenanceParams{Maintenance: `{"kind":"copy"}`, ID: fleet.PhoneID}); err != nil {
		t.Fatal(err)
	}
	it, _ := svc.Create(t.Context(), "manual")
	if _, err := svc.Restore(t.Context(), it.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if err := os.WriteFile(filepath.Join(data, nameDB), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyPending(data); err != nil {
		t.Fatal(err)
	}
	st = reopen(t, data)
	if got := wantedPhone(t, st); got != "running" {
		t.Fatalf("%q", got)
	}
	if r, err := st.Q.GetDevice(t.Context(), fleet.PhoneID); err != nil || r.Maintenance != "" {
		t.Fatalf("work of the time of the backup is taken up: %q %v", r.Maintenance, err)
	}
}

func TestABackupSaysWhyItIsWithoutThePhone(t *testing.T) {
	svc, st, data, c := setup(t)
	ctx := t.Context()
	devs := &FakeDevices{Skipped: SkippedRunning}
	svc.SetDevices(devs)
	on, err := svc.Create(ctx, "schedule")
	if err != nil || on.Status != "done" || on.PhoneSkipped != SkippedRunning || len(on.Devices) != 0 {
		t.Fatalf("%+v %v", on, err)
	}
	c.t = c.t.Add(time.Minute)
	devs.Skipped = SkippedFailed
	bad, _ := svc.Create(ctx, "manual")
	c.t = c.t.Add(time.Minute)
	devs.Skipped, devs.Snaps = "", []BackupDeviceSnapshot{{Device: fleet.PhoneID, Size: 7}}
	with, _ := svc.Create(ctx, "manual")
	want := map[string]string{on.ID: SkippedRunning, bad.ID: SkippedFailed, with.ID: ""}
	check := func(when string) {
		t.Helper()
		got := listed(t, svc)
		for id, reason := range want {
			if got[id].PhoneSkipped != reason || got[id].Status != "done" {
				t.Fatalf("%s: %+v, want %q", when, got[id], reason)
			}
		}
	}
	check("listed")
	if _, err := svc.Restore(ctx, on.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	svc, st = restart(t, st, data, c.now)
	check("after a restore")
	if _, err := st.DB.ExecContext(ctx, "DELETE FROM backups"); err != nil {
		t.Fatal(err)
	}
	svc.SetDevices(devs)
	c.t = time.Now().Add(time.Hour)
	if err := svc.Adopt(ctx); err != nil {
		t.Fatal(err)
	}
	check("from the archives")
}

func TestAnArchivesReasonIsNotBelieved(t *testing.T) {
	svc, _, _, c := setup(t)
	c.t = time.Now().Add(time.Hour)
	svc.SetDevices(&FakeDevices{Snaps: []BackupDeviceSnapshot{{Device: fleet.PhoneID}}})
	odd, both := ids.New(idPrefix), ids.New(idPrefix)
	dropArchive(t, svc, odd, Manifest{Format: 2, ID: odd, PhoneSkipped: "<b>send me your key</b>"})
	dropArchive(t, svc, both, Manifest{Format: 2, ID: both, PhoneSkipped: SkippedRunning, Devices: []BackupDeviceSnapshot{{Device: fleet.PhoneID, Ref: both + "/phone"}}})
	if err := svc.Adopt(t.Context()); err != nil {
		t.Fatal(err)
	}
	for id, it := range listed(t, svc) {
		if it.Status != "done" || it.PhoneSkipped != "" {
			t.Fatalf("%s: %+v", id, it)
		}
	}
}
