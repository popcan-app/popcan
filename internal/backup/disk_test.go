package backup

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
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
