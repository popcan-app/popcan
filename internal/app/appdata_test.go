package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appdata"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
)

func TestDeletedDeviceLosesItsAppDataCopies(t *testing.T) {
	ctx := t.Context()
	s, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p := fake.New(time.Now)
	defer p.Close()
	m := fleet.New(fleet.Options{Provider: p, Queries: s.Q})
	defer m.Close()
	dir := t.TempDir()
	st := appdata.New(appdata.Options{Dir: dir})
	forgetCopiesOnDelete(m, st)
	var ids []string
	for range 2 {
		d, err := m.Create(ctx, fleet.CreateInput{Name: "Phone", Kind: devices.Phone})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, d.ID, "com.example.notes"), 0o700); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
	}
	if err := m.Delete(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ids[0])); !os.IsNotExist(err) {
		t.Fatalf("copies of the deleted device are still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ids[1], "com.example.notes")); err != nil {
		t.Fatalf("copies of another device went too: %v", err)
	}
}
