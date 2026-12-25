//go:build linux

package volcopy_test

import (
	"errors"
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

func TestASparseFileTakesItsRealSize(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "disk.img")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	const size, at = 2 << 30, 1 << 30
	_, werr := f.WriteAt([]byte("rows"), at)
	if err := errors.Join(werr, f.Truncate(size), f.Close(), os.Chmod(path, 0o640)); err != nil {
		t.Fatal(err)
	}
	named := unix.Lsetxattr(path, "user.kept", []byte("yes"), 0) == nil
	old := time.Unix(1765263600, 0)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	st, err := volcopy.Copy(src, dst, false)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dst, "disk.img")
	fi, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if taken := fi.Sys().(*syscall.Stat_t).Blocks * 512; taken > 16<<20 || st.Bytes > 16<<20 {
		t.Fatalf("the copy takes %d bytes and says %d", taken, st.Bytes)
	}
	if fi.Size() != size || fi.Mode().Perm() != 0o640 || !fi.ModTime().Equal(old) {
		t.Fatal(fi.Size(), fi.Mode(), fi.ModTime())
	}
	got := make([]byte, 8)
	c, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.ReadAt(got, at); err != nil || string(got) != "rows\x00\x00\x00\x00" {
		t.Fatalf("%q %v", got, err)
	}
	if v := make([]byte, 8); named {
		if n, err := unix.Lgetxattr(out, "user.kept", v); err != nil || string(v[:n]) != "yes" {
			t.Fatal(string(v), err)
		}
	}
}
