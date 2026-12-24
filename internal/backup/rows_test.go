package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store"
)

func restart(t *testing.T, old *store.Store, data string, now func() time.Time) (*Service, *store.Store) {
	t.Helper()
	_ = old.Close()
	if _, err := ApplyPending(data); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), filepath.Join(data, nameDB))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(st.DB, st.Q, data, "test", now)
	if err := svc.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	return svc, st
}

func listed(t *testing.T, svc *Service) map[string]BackupItem {
	t.Helper()
	l, err := svc.List(t.Context(), "", 50)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]BackupItem{}
	for _, it := range l.Items {
		out[it.ID] = it
	}
	return out
}

func TestTheSameBackupRestoresTwiceAndNewerOnesStay(t *testing.T) {
	t.Parallel()
	svc, st, data, c := setup(t)
	ctx := t.Context()
	devs := &FakeDevices{Snaps: []BackupDeviceSnapshot{{Device: fleet.PhoneID, Size: 7}}}
	svc.SetDevices(devs)
	gone, _ := svc.Create(ctx, "manual")
	c.t = c.t.Add(time.Minute)
	first, err := svc.Create(ctx, "schedule")
	if err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Minute)
	newer, _ := svc.Create(ctx, "manual")
	c.t = c.t.Add(time.Minute)
	phone, _ := svc.CreatePhone(ctx, "image")
	first, _ = svc.Pin(ctx, first.ID, true)
	if err := svc.Delete(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	want := map[string]BackupItem{first.ID: first, newer.ID: newer, phone.ID: phone}
	for round := range 2 {
		if _, err := svc.Restore(ctx, first.ID, RestoreRequest{}); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		c.t = c.t.Add(time.Minute)
		svc, st = restart(t, st, data, c.now)
		svc.SetDevices(devs)
		if err := svc.Adopt(ctx); err != nil {
			t.Fatal(err)
		}
		got := listed(t, svc)
		a, _ := json.Marshal(want)
		b, _ := json.Marshal(got)
		if !bytes.Equal(a, b) {
			t.Fatalf("round %d:\n%s\n%s", round, a, b)
		}
		if _, err := os.Stat(filepath.Join(data, keptRows)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("the list would be put back at the next start as well:", err)
		}
	}
	if _, err := svc.Restore(ctx, newer.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
}

func TestARestoreThatWasCutOffKeepsTheList(t *testing.T) {
	t.Parallel()
	svc, st, data, _ := setup(t)
	it, _ := svc.Create(t.Context(), "manual")
	if _, err := svc.Restore(t.Context(), it.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	_, err := applyPending(data, func(from, to string) error {
		if filepath.Base(to) == nameDB && filepath.Dir(to) == data {
			return errors.New("power cut")
		}
		return os.Rename(from, to)
	})
	if err == nil {
		t.Fatal("not cut off")
	}
	svc, _ = restart(t, st, data, time.Now)
	if got := listed(t, svc)[it.ID]; got.Status != "done" || got.Size != it.Size {
		t.Fatalf("%+v", got)
	}
}

func TestArchivesAreListedWithoutTheOldDatabase(t *testing.T) {
	t.Parallel()
	svc, st, data, c := setup(t)
	ctx := t.Context()
	first, _ := svc.Create(ctx, "schedule")
	c.t = c.t.Add(time.Minute)
	newer, _ := svc.Create(ctx, "schedule")
	key, _ := svc.CreateKey()
	if err := svc.HideKey(key.KeyID, key.RecoveryKey); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Minute)
	sealed, _ := svc.Create(ctx, "manual")
	if _, err := svc.Restore(ctx, first.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if err := os.WriteFile(filepath.Join(data, nameDB), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.t = time.Now().Add(time.Hour)
	svc, _ = restart(t, st, data, c.now)
	if err := svc.Adopt(ctx); err != nil {
		t.Fatal(err)
	}
	got := listed(t, svc)
	for _, w := range []BackupItem{first, newer} {
		g := got[w.ID]
		if g.Status != "done" || g.Size != w.Size || g.Created != w.Created || g.Trigger != "schedule" || g.Error != "" || strings.Join(g.Parts, ",") != strings.Join(w.Parts, ",") || len(g.Devices) != 0 {
			t.Fatalf("%+v\n%+v", g, w)
		}
	}
	if g := got[sealed.ID]; g.Status != "done" || g.KeyHere || g.KeyID != key.KeyID || len(g.Parts) != 0 {
		t.Fatalf("%+v", g)
	}
	if _, err := svc.Restore(ctx, sealed.ID, RestoreRequest{RecoveryKey: key.RecoveryKey}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Restore(ctx, first.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
}

func TestAnArchiveIsNotBelieved(t *testing.T) {
	t.Parallel()
	svc, _, data, c := setup(t)
	ctx := t.Context()
	c.t = time.Now().Add(time.Hour)
	devs := &FakeDevices{Snaps: []BackupDeviceSnapshot{{Device: fleet.PhoneID}}}
	svc.SetDevices(devs)
	if err := os.MkdirAll(svc.dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	drop := func(name string, m Manifest) { dropArchive(t, svc, name, m) }
	liar, other, broken := ids.New(idPrefix), ids.New(idPrefix), ids.New(idPrefix)
	drop(liar, Manifest{
		Format: 2, ID: liar, Created: c.t.Add(9000 * time.Hour).UnixMilli(), Trigger: "before-update",
		Parts:    []string{"<b>", "database", "database"},
		Devices:  []BackupDeviceSnapshot{{Device: fleet.PhoneID, Ref: other + "/phone"}, {Device: "x", Ref: liar + "/phone"}, {Device: fleet.PhoneID, Name: "a\u202eb", Ref: liar + "/phone", Size: -4}},
		Contents: []BackupContent{{Kind: "database", Owner: "skill:\x1bx", Path: strings.Repeat("p", 5000), Files: -1, Bytes: -1}, {Kind: "evil"}, {Kind: "app", App: "../x"}, {Kind: "app", Missing: "evil"}},
	})
	drop(other, Manifest{Format: 2, ID: liar})
	drop("bk_UPPER", Manifest{Format: 2, ID: "bk_UPPER"})
	_ = os.WriteFile(svc.file(broken), []byte("junk"), 0o600)
	link := ids.New(idPrefix)
	_ = os.Symlink(filepath.Join(data, nameDB), svc.file(link))
	if err := svc.Adopt(ctx); err != nil {
		t.Fatal(err)
	}
	got := listed(t, svc)
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	g := got[liar]
	if g.Status != "done" || g.Trigger != "manual" || g.Created > c.t.Unix() || strings.Join(g.Parts, ",") != "database" {
		t.Fatalf("%+v", g)
	}
	if len(g.Devices) != 1 || g.Devices[0].Ref != liar+"/phone" || g.Devices[0].Name != "ab" || g.Devices[0].Size != 0 {
		t.Fatalf("%+v", g.Devices)
	}
	if len(g.Contents) != 1 || g.Contents[0].Owner != "skill:x" || len(g.Contents[0].Path) > 1100 || g.Contents[0].Files != 0 || g.Contents[0].Bytes != 0 {
		t.Fatalf("%+v", g.Contents)
	}
	for _, id := range []string{other, broken} {
		if got[id].Status != "failed" || got[id].Error != codeDamaged {
			t.Fatalf("%+v", got[id])
		}
		if _, err := svc.Restore(ctx, id, RestoreRequest{}); !errors.Is(err, ErrNotDone) {
			t.Fatal(err)
		}
	}
	if err := svc.Delete(ctx, broken); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(svc.file(broken)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	late := ids.New(idPrefix)
	drop(late, Manifest{Format: 2, ID: late})
	if err := svc.Adopt(stopped); err == nil {
		t.Fatal("went on")
	}
	if _, ok := listed(t, svc)[late]; ok {
		t.Fatal("a stopped server calls the archive damaged")
	}
}

func dropArchive(t *testing.T, svc *Service, name string, m Manifest) {
	t.Helper()
	b, _ := json.Marshal(m)
	raw := archive(t, map[string][]byte{nameDB: []byte("SQLite format 3\x00rest"), nameManifest: b}, []string{nameDB, nameManifest})
	if err := os.MkdirAll(svc.dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	pub, err := svc.keys.sealing()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc.dir(), name+".tar.gz"), seal(t, pub, raw), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyTheOwnSnapshotOfAnArchiveIsRestored(t *testing.T) {
	t.Parallel()
	id := ids.New(idPrefix)
	own, foreign := BackupDeviceSnapshot{Device: fleet.PhoneID, Ref: id + "/phone"}, BackupDeviceSnapshot{Device: fleet.PhoneID, Ref: "owners-own-snapshot"}
	broken := errors.New("the engine does not answer")
	for _, tc := range []struct {
		name     string
		named    []BackupDeviceSnapshot
		devs     *FakeDevices
		restored string
		skipped  bool
		err      error
	}{
		{"own", []BackupDeviceSnapshot{foreign, own}, &FakeDevices{}, own.Ref, false, nil},
		{"foreign", []BackupDeviceSnapshot{foreign}, &FakeDevices{}, "", true, nil},
		{"gone", []BackupDeviceSnapshot{own}, &FakeDevices{Gone: true}, "", true, nil},
		{"none", nil, &FakeDevices{TakenErr: broken}, "", false, nil},
		{"not asked", []BackupDeviceSnapshot{own}, &FakeDevices{TakenErr: broken}, "", false, broken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, data, c := setup(t)
			c.t = time.Now().Add(time.Hour)
			dropArchive(t, svc, id, Manifest{Format: 2, ID: id, Devices: tc.named})
			tc.devs.Snaps = []BackupDeviceSnapshot{{Device: fleet.PhoneID}}
			svc.SetDevices(&FakeDevices{Snaps: tc.devs.Snaps})
			if err := svc.Adopt(t.Context()); err != nil {
				t.Fatal(err)
			}
			svc.SetDevices(tc.devs)
			r, err := svc.Restore(t.Context(), id, RestoreRequest{})
			if !errors.Is(err, tc.err) || r.DevicesSkipped != tc.skipped || r.NeedsRestart != (tc.err == nil) {
				t.Fatalf("%+v %v", r, err)
			}
			var got, want []BackupDeviceSnapshot
			for _, s := range tc.devs.Restored {
				got = append(got, s...)
			}
			if tc.restored != "" {
				want = []BackupDeviceSnapshot{{Device: fleet.PhoneID, Ref: tc.restored}}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("restored %+v", got)
			}
			if _, err := os.Stat(filepath.Join(data, "restore")); tc.err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal("staging left:", err)
			}
		})
	}
}

func TestADamagedArchiveStaysListedAndIsReadOnce(t *testing.T) {
	t.Parallel()
	svc, st, _, c := setup(t)
	ctx := t.Context()
	id, gone := ids.New(idPrefix), ids.New(idPrefix)
	c.t = time.Now()
	old := c.t.Add(-40 * 24 * time.Hour)
	if err := os.MkdirAll(svc.dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{id, gone} {
		if err := errors.Join(os.WriteFile(svc.file(id), []byte("junk"), 0o600), os.Chtimes(svc.file(id), old, old)); err != nil {
			t.Fatal(err)
		}
	}
	round := func() {
		t.Helper()
		if err := svc.Adopt(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Prune(ctx, 3); err != nil {
			t.Fatal(err)
		}
	}
	round()
	if err := os.Remove(svc.file(gone)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.ExecContext(ctx, "UPDATE backups SET label = 'seen'"); err != nil {
		t.Fatal(err)
	}
	round()
	got := listed(t, svc)
	if len(got) != 1 || got[id].Error != codeDamaged || got[id].Label != "seen" {
		t.Fatalf("%+v", got)
	}
	dropArchive(t, svc, id, Manifest{Format: 2, ID: id})
	round()
	if got := listed(t, svc)[id]; got.Status != "done" || got.Error != "" {
		t.Fatalf("a good copy in its place: %+v", got)
	}
}

func TestAnArchiveThatCouldNotBeReadIsNotCalledDamaged(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	ctx := t.Context()
	c.t = time.Now().Add(time.Hour)
	id, newer := ids.New(idPrefix), ids.New(idPrefix)
	dropArchive(t, svc, id, Manifest{Format: 2, ID: id})
	dropArchive(t, svc, newer, Manifest{Format: Format + 1, ID: newer})
	broken := errors.New("input/output error")
	raw, err := os.ReadFile(svc.file(id))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, 20, len(raw) - 1} {
		r := io.MultiReader(bytes.NewReader(raw[:n]), iotest.ErrReader(broken))
		if _, err := svc.row(ctx, id, r, int64(len(raw)), c.t); !errors.Is(err, broken) {
			t.Fatalf("after %d bytes: %v", n, err)
		}
	}
	if err := svc.Adopt(ctx); err != nil {
		t.Fatal(err)
	}
	got := listed(t, svc)
	if got[id].Status != "done" || got[newer].Status != "failed" || got[newer].Error != codeNewer {
		t.Fatalf("%+v", got)
	}
	dropArchive(t, svc, newer, Manifest{Format: Format, ID: newer})
	if err := svc.Adopt(ctx); err != nil || listed(t, svc)[newer].Status != "done" {
		t.Fatal(err, listed(t, svc)[newer])
	}
}

func TestAPhoneThatCouldNotBeAskedIsAskedAgain(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	ctx := t.Context()
	c.t = time.Now().Add(time.Hour)
	id := ids.New(idPrefix)
	dropArchive(t, svc, id, Manifest{Format: 2, ID: id, Devices: []BackupDeviceSnapshot{{Device: fleet.PhoneID, Ref: id + "/phone"}}})
	devs := &FakeDevices{Snaps: []BackupDeviceSnapshot{{Device: fleet.PhoneID}}, TakenErr: errors.New("the engine does not answer")}
	svc.SetDevices(devs)
	if err := svc.Adopt(ctx); !errors.Is(err, devs.TakenErr) || len(listed(t, svc)) != 0 {
		t.Fatal(err, listed(t, svc))
	}
	devs.TakenErr = nil
	if err := svc.Adopt(ctx); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, svc)[id]; got.Status != "done" || len(got.Devices) != 1 {
		t.Fatalf("%+v", got)
	}
}

func FuzzReadManifest(f *testing.F) {
	b, _ := json.Marshal(Manifest{Format: 2, ID: "bk_x", Parts: []string{"database"}})
	f.Add(archive(f, map[string][]byte{nameDB: []byte("SQLite format 3\x00rest"), nameManifest: b}, []string{nameDB, nameManifest}))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := ReadManifest(bytes.NewReader(b), Limits{Entries: 20, Bytes: 1 << 20})
		if err != nil {
			return
		}
		c := m.clean([]string{"s"})
		if len(c.Parts) > len(manifestParts) || len(c.Contents) > maxContents || len(c.Devices) > 1 {
			t.Fatal("over its limits")
		}
	})
}
