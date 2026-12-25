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
	if _, err := st.DB.ExecContext(t.Context(), `UPDATE devices SET name = 'Mine', cpu_millis = 2000, memory_mib = 4096, identity = '{"model":"Test"}', updated_at = 9, peer_uid = 10026, data_id = 'dmine'`); err != nil {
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
	t.Parallel()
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
	t.Parallel()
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

func TestTheCopyOfASystemUpdateIsListedKeptAndReplaced(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	ctx := t.Context()
	made := c.t.Add(-time.Hour)
	devs := &FakeDevices{Loose: []PhoneCopy{{Ref: "s-1", Name: "Before image update", Created: made, Size: 42, Update: true}}}
	svc.SetDevices(devs)
	list := func() []BackupItem {
		t.Helper()
		l, err := svc.List(ctx, OfPhone, "", 10)
		if err != nil {
			t.Fatal(err)
		}
		return l.Items
	}
	l := list()
	if len(l) != 1 || l[0].Trigger != triggerUpdate || l[0].Label != "image" || l[0].Size != 42 || l[0].Created != made.Unix() || !l[0].PhoneOnly {
		t.Fatalf("%+v", l)
	}
	if st := svc.Status(ctx, "off", Keep{Server: 1, Phone: 1}); st.PhoneCount != 1 || st.PhoneBytes != 42 {
		t.Fatalf("%+v", st)
	}
	if _, err := svc.Restore(ctx, l[0].ID, RestoreRequest{PhoneOnly: true}); err != nil || len(devs.Restored) != 1 || devs.Restored[0][0].Ref != "s-1" {
		t.Fatalf("%+v %v", devs.Restored, err)
	}
	if svc.KeepsCopy(ctx, "s-1") {
		t.Fatal("kept before the owner said so")
	}
	if _, err := svc.Pin(ctx, l[0].ID, true); err != nil || !svc.KeepsCopy(ctx, "s-1") || svc.KeepsCopy(ctx, "s-2") {
		t.Fatal(err)
	}
	devs.Loose = append(devs.Loose, PhoneCopy{Ref: "s-2", Name: "Before image update", Created: c.t, Update: true})
	c.t = c.t.Add(time.Hour)
	if l = list(); len(l) != 2 || l[0].Devices[0].Ref != "s-2" || !l[1].Pinned {
		t.Fatalf("%+v", l)
	}
	if _, err := svc.Pin(ctx, l[1].ID, false); err != nil {
		t.Fatal(err)
	}
	whole := devs.Loose
	devs.Loose = nil
	if l = list(); len(l) != 2 {
		t.Fatalf("copies are forgotten while the phone does not tell them: %+v", l)
	}
	devs.Loose = whole[1:]
	if l = list(); len(l) != 1 || l[0].Devices[0].Ref != "s-2" {
		t.Fatalf("a replaced copy is still offered: %+v", l)
	}
	if err := svc.Delete(ctx, l[0].ID); err != nil || devs.Dropped[len(devs.Dropped)-1][0].Ref != "s-2" {
		t.Fatalf("%+v %v", devs.Dropped, err)
	}
}

func TestACopyInUseDoesNotStopTheThinning(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	ctx := t.Context()
	devs := &FakeDevices{Busy: "s-2"}
	for i, ref := range []string{"s-1", "s-2", "s-3"} {
		devs.Loose = append(devs.Loose, PhoneCopy{Ref: ref, Created: c.t.Add(time.Duration(i-5) * time.Hour), Update: true})
	}
	svc.SetDevices(devs)
	l, err := svc.List(ctx, OfPhone, "", 10)
	if err != nil || len(l.Items) != 3 {
		t.Fatalf("%+v %v", l, err)
	}
	if err := svc.Delete(ctx, l.Items[1].ID); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if n, err := svc.Prune(ctx, Keep{Server: 1, Phone: 1}); err != nil || n != 1 || len(devs.Dropped) != 1 || devs.Dropped[0][0].Ref != "s-1" {
		t.Fatalf("%d %v %+v", n, err, devs.Dropped)
	}
}
