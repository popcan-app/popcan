package skillfiles

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFiles(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, Limits{Bytes: 100, Files: 3, Total: 150})
	if list, err := s.Files("shop"); err != nil || len(list) != 0 {
		t.Fatalf("%v %v", list, err)
	}
	if _, err := s.Write("shop", "invoices/2026/a.txt", []byte("hello"), false); err != nil {
		t.Fatal(err)
	}
	if f, err := s.Write("shop", "invoices/2026/a.txt", []byte(" world"), true); err != nil || f.Bytes != 11 {
		t.Fatalf("%+v %v", f, err)
	}
	if b, n, err := s.Read("shop", "invoices/2026/a.txt", 6, 3); err != nil || string(b) != "wor" || n != 11 {
		t.Fatalf("%q %d %v", b, n, err)
	}
	if got, err := s.Matching("shop", []string{"invoices/**/*.txt"}); err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := s.Write("shop", "b", make([]byte, 90), false); !errors.Is(err, ErrQuota) {
		t.Fatalf("over the skill's bytes: %v", err)
	}
	if _, err := s.Write("shop", "b", make([]byte, 80), false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write("shop", "c", nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write("shop", "d", nil, false); !errors.Is(err, ErrQuota) {
		t.Fatalf("over the skill's files: %v", err)
	}
	if _, err := s.Write("other", "a", make([]byte, 90), false); !errors.Is(err, ErrFull) {
		t.Fatalf("over the server's bytes: %v", err)
	}
	if ok, err := s.Remove("shop", "invoices/2026/a.txt"); !ok || err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "shop", "invoices")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an empty folder stays")
	}
	if n, err := s.Size("shop"); err != nil || n != 80 {
		t.Fatalf("%d %v", n, err)
	}
	if err := s.Delete("shop"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Stat("shop", "b"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestNothingLeavesTheFolder(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	secret := filepath.Join(out, "secret")
	if err := os.WriteFile(secret, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(dir, DefaultLimits)
	if _, err := s.Write("shop", "a", []byte("x"), false); err != nil {
		t.Fatal(err)
	}
	for _, l := range [][2]string{{secret, "link"}, {out, "folder"}} {
		if err := os.Symlink(l[0], filepath.Join(dir, "shop", l[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(out, filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"link", "folder/secret"} {
		if b, _, err := s.Read("shop", p, 0, 100); err == nil {
			t.Fatalf("%s read %q", p, b)
		}
		if ok, _ := s.Remove("shop", p); ok {
			t.Fatalf("%s removed", p)
		}
	}
	if _, err := s.Write("shop", "folder/new", []byte("x"), false); err == nil {
		t.Fatal("wrote through a link")
	}
	if _, err := s.Write("shop", "link", []byte("x"), true); err == nil {
		if b, _ := os.ReadFile(secret); string(b) != "outside" {
			t.Fatal("wrote outside")
		}
	}
	if _, _, err := s.Read("linked", "secret", 0, 100); err == nil {
		t.Fatal("a linked skill folder was read")
	}
	if b, _ := os.ReadFile(secret); string(b) != "outside" {
		t.Fatal("the file outside changed")
	}
	for _, slug := range []string{"", "..", "a/b", "A", "../shop"} {
		if _, err := s.Write(slug, "a", nil, false); !errors.Is(err, ErrPath) {
			t.Errorf("%q: %v", slug, err)
		}
	}
}

func TestSweep(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, DefaultLimits)
	if _, err := s.Write("shop", "a", []byte("x"), false); err != nil {
		t.Fatal(err)
	}
	left := filepath.Join(dir, "shop", tmpPrefix+"1")
	if err := os.WriteFile(left, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.Sweep(time.Now().Add(time.Hour))
	if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("left behind")
	}
	if _, err := s.Stat("shop", "a"); err != nil {
		t.Fatal(err)
	}
}

func FuzzPath(f *testing.F) {
	for _, p := range []string{"a", "../a", "/a", "a/../../b", "a//b", ".git/x", "a\\b", "a/\x00"} {
		f.Add(p)
	}
	f.Fuzz(func(t *testing.T, p string) {
		dir := t.TempDir()
		s := New(filepath.Join(dir, "storage"), DefaultLimits)
		file, err := s.Write("shop", p, []byte("x"), false)
		if err != nil {
			return
		}
		if strings.Contains("/"+p+"/", "/../") || strings.HasPrefix(p, "/") {
			t.Fatalf("%q was taken", p)
		}
		if b, _, err := s.Read("shop", file.Path, 0, 10); err != nil || !bytes.Equal(b, []byte("x")) {
			t.Fatalf("%q does not read back: %v", p, err)
		}
		if list, _ := os.ReadDir(dir); len(list) != 1 {
			t.Fatalf("%q left the storage", p)
		}
	})
}

func TestLimitsHoldUnderParallelWrites(t *testing.T) {
	s := New(t.TempDir(), Limits{Bytes: 1000, Files: 8, Total: 1500})
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Go(func() {
			slug := []string{"shop", "bank"}[i%2]
			_, _ = s.Write(slug, "f"+strconv.Itoa(i%24), make([]byte, 90), i%3 == 0)
		})
	}
	wg.Wait()
	var all int64
	for _, slug := range []string{"shop", "bank"} {
		list, err := s.Files(slug)
		if err != nil || len(list) > 8 || sum(list) > 1000 {
			t.Fatalf("%s: %d files, %d bytes, %v", slug, len(list), sum(list), err)
		}
		all += sum(list)
	}
	if all == 0 || all > 1500 {
		t.Fatal(all)
	}
}

func TestSwapWaitsForWrites(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, DefaultLimits)
	if _, err := s.Write("shop", "a", []byte("new"), false); err != nil {
		t.Fatal(err)
	}
	wrote := make(chan error, 1)
	if err := s.Swap(func() error {
		go func() {
			_, err := s.Write("shop", "b", []byte("later"), false)
			wrote <- err
		}()
		if err := os.Rename(filepath.Join(dir, "shop"), filepath.Join(dir, "was")); err != nil {
			return err
		}
		return os.Mkdir(filepath.Join(dir, "shop"), 0o700)
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "shop", "b")); err != nil {
		t.Fatal("a file written meanwhile went into the folder that left:", err)
	}
}

func TestRenameGivesTheFilesToAFreeName(t *testing.T) {
	s := New(t.TempDir(), DefaultLimits)
	if err := s.Rename("bills", "bills-before"); err != nil {
		t.Fatal("nothing to rename is no failure:", err)
	}
	for _, slug := range []string{"bills", "other"} {
		if _, err := s.Write(slug, "a.txt", []byte(slug), false); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Rename("bills", "bills-before"); err != nil {
		t.Fatal(err)
	}
	if b, _, err := s.Read("bills-before", "a.txt", 0, 10); err != nil || string(b) != "bills" {
		t.Fatal(err, string(b))
	}
	if err := s.Rename("other", "bills-before"); err == nil {
		t.Fatal("it wrote over the files of another skill")
	}
	if err := s.Rename("other", "../x"); !errors.Is(err, ErrPath) {
		t.Fatal(err)
	}
}
