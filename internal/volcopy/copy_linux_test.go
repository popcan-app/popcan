//go:build linux

package volcopy_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/popcan-app/popcan/internal/volcopy"
)

func TestCopyTree(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(src, "data/app"), 0o751))
	must(os.WriteFile(filepath.Join(src, "data/app/db"), []byte("rows"), 0o640))
	must(os.Link(filepath.Join(src, "data/app/db"), filepath.Join(src, "data/app/db-link")))
	must(os.Symlink("../../outside", filepath.Join(src, "data/escape")))
	must(unix.Mkfifo(filepath.Join(src, "fifo"), 0o600))
	old := time.Unix(1765263600, 0)
	must(os.Chtimes(filepath.Join(src, "data/app/db"), old, old))
	must(os.WriteFile(filepath.Join(dst, "stale"), []byte("x"), 0o600))
	st, err := volcopy.Copy(src, dst, true)
	if err != nil {
		t.Fatal(err)
	}
	if st.Files != 1 || st.Links != 1 || st.Symlinks != 1 || st.Special != 1 || st.Bytes != 4 {
		t.Fatalf("%+v", st)
	}
	if _, err := os.Lstat(filepath.Join(dst, "stale")); !os.IsNotExist(err) {
		t.Fatal("clean left a file")
	}
	b, _ := os.ReadFile(filepath.Join(dst, "data/app/db"))
	if string(b) != "rows" {
		t.Fatal("content")
	}
	fi, _ := os.Stat(filepath.Join(dst, "data/app/db"))
	if fi.Mode().Perm() != 0o640 || !fi.ModTime().Equal(old) {
		t.Fatal(fi.Mode(), fi.ModTime())
	}
	a, _ := os.Stat(filepath.Join(dst, "data/app/db"))
	l, _ := os.Stat(filepath.Join(dst, "data/app/db-link"))
	if a.Sys().(*syscall.Stat_t).Ino != l.Sys().(*syscall.Stat_t).Ino {
		t.Fatal("hard link not kept")
	}
	if target, _ := os.Readlink(filepath.Join(dst, "data/escape")); target != "../../outside" {
		t.Fatal(target)
	}
	if d, _ := os.Stat(filepath.Join(dst, "data/app")); d.Mode().Perm() != 0o751 {
		t.Fatal(d.Mode())
	}
}
