package backup

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestTheDataBeforeARestoreIsKeptAWeek(t *testing.T) {
	t.Parallel()
	svc, _, data, c := setup(t)
	key := filepath.Join(data, dirPrevious, nameKey)
	put(t, key, "old")
	if err := os.Chtimes(filepath.Dir(key), c.t, c.t); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(previousKeep - time.Minute)
	if err := svc.dropPrevious(previousKeep); err != nil || !there(key) {
		t.Fatalf("gone too early: %v", err)
	}
	c.t = c.t.Add(time.Minute)
	if err := svc.dropPrevious(previousKeep); err != nil || there(filepath.Dir(key)) {
		t.Fatalf("the old Stash key is still there: %v", err)
	}
	if err := svc.dropPrevious(previousKeep); err != nil {
		t.Fatal(err)
	}
	put(t, key, "old")
	if err := svc.Forget(); err != nil || there(filepath.Dir(key)) {
		t.Fatalf("after a reset: %v", err)
	}
}

func TestDoneMeansOnTheDisk(t *testing.T) {
	t.Parallel()
	svc, _, _, _ := setup(t)
	var steps []string
	svc.sync = func(p string) error {
		steps = append(steps, "sync "+filepath.Base(p))
		return syncPath(p)
	}
	svc.rename = func(from, to string) error {
		steps = append(steps, "rename "+filepath.Base(to))
		return os.Rename(from, to)
	}
	it, err := svc.Create(t.Context(), "manual")
	if err != nil || it.Status != "done" {
		t.Fatalf("%+v %v", it, err)
	}
	want := []string{"sync " + it.ID + ".tar.gz.part", "rename " + it.ID + ".tar.gz", "sync backups"}
	if !slices.Equal(steps, want) {
		t.Fatalf("%q, want %q", steps, want)
	}
	steps = nil
	if _, err := svc.Restore(t.Context(), it.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	at := slices.Index(steps, "rename "+pendingFile)
	if db := slices.Index(steps, "sync "+nameDB); db < 0 || at < db || at == len(steps)-1 {
		t.Fatalf("a restore is announced before its files are on the disk: %q", steps)
	}
	svc.sync = func(string) error { return errors.New("no space") }
	if it, err := svc.Create(t.Context(), "manual"); err != nil || it.Status != "failed" || there(svc.file(it.ID)) {
		t.Fatalf("%+v %v", it, err)
	}
}

func TestLeftoversOfACrashAreCleaned(t *testing.T) {
	t.Parallel()
	svc, _, data, _ := setup(t)
	it, err := svc.Create(t.Context(), "manual")
	if err != nil {
		t.Fatal(err)
	}
	cut := "bk_" + strings.Repeat("a", len(it.ID)-3)
	gone := []string{
		filepath.Join(svc.dir(), cut+".db.part"), filepath.Join(svc.dir(), cut+".tar.gz.part"), filepath.Join(svc.dir(), cut+".work", "app", "file"),
		filepath.Join(svc.staging(), nameKey), filepath.Join(svc.staging(), nameDB),
	}
	kept := []string{svc.file(it.ID), filepath.Join(svc.dir(), "notes.part"), filepath.Join(data, nameDB)}
	put(t, kept[1], "old")
	for _, p := range gone {
		put(t, p, "old")
	}
	if err := svc.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, p := range gone {
		if there(p) {
			t.Errorf("%s is still there", p)
		}
	}
	for _, p := range kept {
		if !there(p) {
			t.Errorf("%s is gone", p)
		}
	}
	if _, err := svc.Restore(t.Context(), it.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Recover(t.Context()); err != nil || svc.Pending() != it.ID {
		t.Fatalf("a restore that waits was dropped: %v", err)
	}
}

func TestARestoreMovesNothingBeforeItsMarkIsOnTheDisk(t *testing.T) {
	t.Parallel()
	staging := t.TempDir()
	put(t, filepath.Join(staging, nameDB), "new")
	mark := filepath.Join(staging, startedFile)
	var steps []string
	held, err := start(staging, func(p string) error {
		if p == mark+".new" && there(mark) || p == staging && !there(mark) {
			t.Errorf("%s is synced at the wrong time", filepath.Base(p))
		}
		steps = append(steps, p)
		return nil
	})
	if err != nil || !slices.Equal(held, []string{nameDB}) || !slices.Equal(steps, []string{mark + ".new", staging}) {
		t.Fatalf("%q %q %v", held, steps, err)
	}
	if _, err := start(t.TempDir(), func(string) error { return errors.New("no space") }); err == nil {
		t.Fatal("a restore goes on without its mark")
	}
}
