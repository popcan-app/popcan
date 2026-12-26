package backup

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/fleet"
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
			svc := New(st.DB, st.Q, data, time.Now)
			own := popcanOf(t, svc)
			wantPhone(t, st, c.backup)
			it, err := own.CreateNow(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := own.back(t.Context(), it.ID); err != nil {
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
	own := popcanOf(t, svc)
	if err := errors.Join(os.WriteFile(filepath.Join(staged, nameKey), []byte("k"), 0o600), os.MkdirAll(filepath.Join(staged, dirSkills), 0o700), os.WriteFile(filepath.Join(staged, dirSkills, "a.md"), []byte("a"), 0o600)); err != nil {
		t.Fatal(err)
	}
	wantPhone(t, st, "running")
	it, err := own.CreateNow(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	wantPhone(t, st, "stopped")
	if _, err := own.back(t.Context(), it.ID); err != nil {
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
	own := popcanOf(t, svc)
	it, err := own.CreateNow(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	wantPhone(t, st, "running")
	if _, err := st.DB.ExecContext(t.Context(), `UPDATE devices SET name = 'Mine', cpu_millis = 2000, memory_mib = 4096, identity = '{"model":"Test"}', updated_at = 9, peer_uid = 10026, data_id = 'dmine'`); err != nil {
		t.Fatal(err)
	}
	before, err := st.Q.GetDevice(t.Context(), fleet.PhoneID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := own.back(t.Context(), it.ID); err != nil {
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
	t.Parallel()
	svc, st, data, _ := setup(t)
	own := popcanOf(t, svc)
	wantPhone(t, st, "stopped")
	it, _ := own.CreateNow(t.Context())
	wantPhone(t, st, "running")
	if _, err := own.back(t.Context(), it.ID); err != nil {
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
	if err := New(again.DB, again.Q, data, time.Now).Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantPhone(t, again, "stopped")
	_ = again.Close()
	if got := wantedPhone(t, reopen(t, data)); got != "stopped" {
		t.Fatalf("the restore speaks over the owner at the next start: %q", got)
	}
}

func TestADatabaseThatCannotBeReadLeavesTheBackupsWord(t *testing.T) {
	t.Parallel()
	svc, st, data, _ := setup(t)
	own := popcanOf(t, svc)
	wantPhone(t, st, "running")
	if err := st.Q.SetDeviceMaintenance(t.Context(), db.SetDeviceMaintenanceParams{Maintenance: `{"kind":"copy"}`, ID: fleet.PhoneID}); err != nil {
		t.Fatal(err)
	}
	it, _ := own.CreateNow(t.Context())
	if _, err := own.back(t.Context(), it.ID); err != nil {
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

func TestARestoreLeavesTheServersAndThePlaceOfThePhone(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, st, data, _ := setup(t)
	own := popcanOf(t, svc)
	wantPhone(t, st, "running")
	exec := func(st *store.Store, queries ...string) {
		t.Helper()
		for _, q := range queries {
			if _, err := st.DB.ExecContext(ctx, q); err != nil {
				t.Fatal(q, err)
			}
		}
	}
	exec(st,
		"INSERT INTO machines (id, name, public_key, address, joined_at) VALUES ('m_gone', 'Gone', 'k3', '10.77.0.9', 1)",
		"INSERT INTO phone_fills (machine, entry, target, asked_at) VALUES ('m_gone', 'e', 'x', 1)",
		"INSERT INTO machine_main (id, way, was, name, since) VALUES (1, 'move', 'm_gone', 'Gone', 1)")
	it, err := own.CreateNow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := own.back(ctx, it.ID); err != nil {
		t.Fatal(err)
	}
	exec(st, "DELETE FROM machines",
		"INSERT INTO machines (id, name, public_key, address, joined_at) VALUES ('m_main', 'Home', 'k1', '10.77.0.1', 1), ('m_far', 'Attic', 'k2', '10.77.0.2', 2)",
		"INSERT INTO machine_self (id, machine, key_secret) VALUES (1, 'm_main', 's1')",
		"INSERT INTO settings (key, value, updated_at) VALUES ('machines.enabled', 'true', 1)",
		"UPDATE machine_main SET way = 'loss', was = 'm_main', name = 'Home', since = 5, backup_at = 4, addresses = '[\"a\"]', told_at = 9",
		"UPDATE devices SET machine = 'm_far', placement = 7, data_id = 'data7'")
	if _, err := ApplyPending(data); err != nil {
		t.Fatal(err)
	}
	now := reopen(t, data)
	rows, err := now.Q.MachineList(ctx)
	if err != nil || len(rows) != 2 || rows[1].ID != "m_far" || rows[1].PublicKey != "k2" {
		t.Fatalf("%+v %v", rows, err)
	}
	if self, err := now.Q.MachineSelf(ctx); err != nil || self.Machine != "m_main" {
		t.Fatalf("%+v %v", self, err)
	}
	if m, err := now.Q.MachineMain(ctx); err != nil || m != (db.MachineMain{ID: 1, Way: "loss", Was: "m_main", Name: "Home", Since: 5, BackupAt: 4, Addresses: `["a"]`, ToldAt: 9}) {
		t.Fatalf("%+v %v", m, err)
	}
	if on, err := now.Q.GetSetting(ctx, "machines.enabled"); err != nil || on != "true" {
		t.Fatal(on, err)
	}
	if d, err := now.Q.GetDevice(ctx, fleet.PhoneID); err != nil || d.Machine != "m_far" || d.Placement != 7 || d.DataID != "data7" {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestARestoreTakesTheServersOfTheBackupWhereNoneJoined(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, st, data, _ := setup(t)
	own := popcanOf(t, svc)
	exec := func(queries ...string) {
		t.Helper()
		for _, q := range queries {
			if _, err := st.DB.ExecContext(ctx, q); err != nil {
				t.Fatal(q, err)
			}
		}
	}
	exec("INSERT INTO machines (id, name, public_key, address, joined_at) VALUES ('m_old', 'Home', 'k1', '10.77.0.1', 1), ('m_far', 'Attic', 'k2', '10.77.0.2', 2)",
		"INSERT INTO machine_self (id, machine, key_secret) VALUES (1, 'm_old', 's1')")
	it, err := own.CreateNow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := own.back(ctx, it.ID); err != nil {
		t.Fatal(err)
	}
	exec("DELETE FROM machine_self", "DELETE FROM machines",
		"INSERT INTO machines (id, name, public_key, address, joined_at) VALUES ('m_new', 'New', 'k3', '10.77.0.1', 3)",
		"INSERT INTO machine_self (id, machine, key_secret) VALUES (1, 'm_new', 's3')")
	if _, err := ApplyPending(data); err != nil {
		t.Fatal(err)
	}
	now := reopen(t, data)
	rows, err := now.Q.MachineList(ctx)
	if err != nil || len(rows) != 2 || rows[1].ID != "m_far" {
		t.Fatalf("%+v %v", rows, err)
	}
	if self, err := now.Q.MachineSelf(ctx); err != nil || self.Machine != "m_old" {
		t.Fatalf("%+v %v", self, err)
	}
}

func TestARestoreBringsBackNoPhoneThatWasDeleted(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, st, data, _ := setup(t)
	own := popcanOf(t, svc)
	exec := func(queries ...string) {
		t.Helper()
		for _, q := range queries {
			if _, err := st.DB.ExecContext(ctx, q); err != nil {
				t.Fatal(q, err)
			}
		}
	}
	wantPhone(t, st, "running")
	exec("INSERT INTO machines (id, name, public_key, address, joined_at) VALUES ('m_main', 'Home', 'k1', '10.77.0.1', 1), ('m_far', 'Attic', 'k2', '10.77.0.2', 2)",
		"INSERT INTO machine_self (id, machine, key_secret) VALUES (1, 'm_main', 's1')",
		"UPDATE devices SET data_id = 'gone', peer_uid = 10100")
	it, err := own.CreateNow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := own.back(ctx, it.ID); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE devices SET state = 'stopped', data_id = '', peer_uid = NULL")
	if _, err := ApplyPending(data); err != nil {
		t.Fatal(err)
	}
	if d, err := reopen(t, data).Q.GetDevice(ctx, fleet.PhoneID); err != nil || d.DataID != "" || d.PeerUid.Valid || d.State != "stopped" {
		t.Fatalf("%+v %v", d, err)
	}
}
