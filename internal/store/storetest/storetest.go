package storetest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/store"
)

func File(t testing.TB) string {
	t.Helper()
	return In(t, t.TempDir())
}

func In(t testing.TB, dir string) string {
	t.Helper()
	b, err := store.Empty()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "popcan.db")
	if _, err := os.Lstat(path); err == nil {
		t.Fatal("storetest: the database exists already")
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
