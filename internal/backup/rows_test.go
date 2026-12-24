package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	svc, st, data, c := setup(t)
	ctx := t.Context()
	devs := &FakeDevices{Snaps: []BackupDeviceSnapshot{{Device: fleet.PhoneID, Name: "Phone"}}}
	svc.SetDevices(devs)
	first, _ := svc.Create(ctx, "schedule")
	c.t = c.t.Add(time.Minute)
	newer, _ := svc.Create(ctx, "schedule")
	key, _ := svc.CreateKey(ctx)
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
	svc.SetDevices(devs)
	if err := svc.Adopt(ctx); err != nil {
		t.Fatal(err)
	}
	got := listed(t, svc)
	for _, w := range []BackupItem{first, newer} {
		g := got[w.ID]
		if g.Status != "done" || g.Size != w.Size || g.Created != w.Created || g.Trigger != "schedule" || g.Error != "" || strings.Join(g.Parts, ",") != strings.Join(w.Parts, ",") || len(g.Devices) != 1 || g.Devices[0] != w.Devices[0] {
			t.Fatalf("%+v\n%+v", g, w)
		}
	}
	if g := got[sealed.ID]; g.Status != "done" || !g.Encrypted || g.KeyID != key.KeyID {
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
	svc, _, data, c := setup(t)
	ctx := t.Context()
	c.t = time.Now().Add(time.Hour)
	devs := &FakeDevices{Snaps: []BackupDeviceSnapshot{{Device: fleet.PhoneID}}}
	svc.SetDevices(devs)
	if err := os.MkdirAll(svc.dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	drop := func(name string, m Manifest) {
		b, _ := json.Marshal(m)
		raw := archive(t, map[string][]byte{nameDB: []byte("SQLite format 3\x00rest"), nameManifest: b}, []string{nameDB, nameManifest})
		if err := os.WriteFile(filepath.Join(svc.dir(), name+".tar.gz"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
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
