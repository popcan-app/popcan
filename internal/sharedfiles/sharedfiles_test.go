package sharedfiles

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "shared")
	s := New(Options{Dir: dir})
	t.Cleanup(func() { _ = s.Close() })
	return s, dir
}

func write(t *testing.T, s *Store, p, body string) deviceapi.FileWriteResult {
	t.Helper()
	res, err := s.Write(t.Context(), p, int64(len(body)), strings.NewReader(body))
	if err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
	return res
}

func read(t *testing.T, s *Store, p string, offset, size int64) string {
	t.Helper()
	_, rc, err := s.Read(t.Context(), p, offset, size)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRoundTrip(t *testing.T) {
	s, _ := newStore(t)
	ctx := t.Context()
	res := write(t, s, "/Documents/notes.txt", "hello world")
	sum := sha256.Sum256([]byte("hello world"))
	if res.Path != "/Documents/notes.txt" || res.Size != 11 || res.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("write result %+v", res)
	}
	if got := read(t, s, "/Documents/notes.txt", 6, 0); got != "world" {
		t.Fatalf("offset read %q", got)
	}
	if got := read(t, s, "/Documents/notes.txt", 0, 5); got != "hello" {
		t.Fatalf("sized read %q", got)
	}
	write(t, s, "/b.txt", "b")
	write(t, s, "/a.txt", "a")
	l, err := s.List(ctx, "/", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range l.Entries {
		names = append(names, e.Name+":"+e.Type)
	}
	if strings.Join(names, ",") != "Documents:dir,a.txt:file,b.txt:file" || l.Total != 3 {
		t.Fatalf("list %v total %d", names, l.Total)
	}
	page, _ := s.List(ctx, "/", 1, 1)
	if len(page.Entries) != 1 || page.Entries[0].Name != "a.txt" || page.Total != 3 {
		t.Fatalf("page %+v", page)
	}
	if created, err := s.Mkdir(ctx, "/Photos/2026"); err != nil || !created {
		t.Fatalf("mkdir %v %v", created, err)
	}
	if created, err := s.Mkdir(ctx, "/Photos/2026"); err != nil || created {
		t.Fatalf("mkdir again %v %v", created, err)
	}
	if err := s.Move(ctx, "/a.txt", "/b.txt", false); deviceapi.Code(err) != "conflict" {
		t.Fatalf("move onto a file: %v", err)
	}
	if err := s.Move(ctx, "/a.txt", "/b.txt", true); err != nil {
		t.Fatal(err)
	}
	if got := read(t, s, "/b.txt", 0, 0); got != "a" {
		t.Fatalf("after overwrite %q", got)
	}
	if err := s.Move(ctx, "/Photos", "/Photos/2026/x", false); deviceapi.Code(err) != "conflict" {
		t.Fatalf("move into itself: %v", err)
	}
	if _, err := s.Delete(ctx, "/Photos", false); deviceapi.Code(err) != "conflict" {
		t.Fatalf("delete a full folder: %v", err)
	}
	if n, err := s.Delete(ctx, "/Photos", true); err != nil || n != 1 {
		t.Fatalf("recursive delete %d %v", n, err)
	}
	if _, err := s.Stat(ctx, "/Photos"); deviceapi.Code(err) != "not_found" {
		t.Fatalf("stat deleted: %v", err)
	}
	fi, err := s.Stat(ctx, "/Documents")
	if err != nil || fi.Type != deviceapi.FileTypeDir || fi.Size != 0 {
		t.Fatalf("stat dir %+v %v", fi, err)
	}
	used, total, err := s.Usage(ctx)
	if err != nil || used != 12 || total < used {
		t.Fatalf("usage %d of %d %v", used, total, err)
	}
}

func TestHostilePaths(t *testing.T) {
	s, dir := newStore(t)
	ctx := t.Context()
	outside := filepath.Join(filepath.Dir(dir), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	write(t, s, "/ok.txt", "ok")
	if err := os.Symlink(outside, filepath.Join(dir, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(dir), filepath.Join(dir, "up")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad\u202ename.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/../secret.txt", "../secret.txt", "/a/../../secret.txt", "/Android/data/x", "/a\\b", "/a\x00b", "", "/" + strings.Repeat("a", 300)} {
		if _, _, err := s.Read(ctx, p, 0, 0); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("read %q: %v", p, err)
		}
		if _, err := s.Write(ctx, p, 1, strings.NewReader("x")); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("write %q: %v", p, err)
		}
	}
	if _, rc, err := s.Read(ctx, "/escape", 0, 0); err == nil {
		_ = rc.Close()
		t.Fatal("a link out of the folder was followed")
	}
	if _, err := s.Write(ctx, "/up/secret.txt", 3, strings.NewReader("own")); err == nil {
		t.Fatal("a write through a link left the folder")
	}
	if b, _ := os.ReadFile(outside); string(b) != "secret" {
		t.Fatal("file outside the folder changed")
	}
	if _, err := s.Delete(ctx, "/up/secret.txt", false); err == nil {
		t.Fatal("a delete through a link left the folder")
	}
	if err := s.Move(ctx, "/ok.txt", "/up/moved.txt", false); err == nil {
		t.Fatal("a move through a link left the folder")
	}
	if _, err := s.Delete(ctx, "/", true); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatalf("root delete: %v", err)
	}
	l, err := s.List(ctx, "/", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if l.Skipped != 1 {
		t.Fatalf("unsafe name not skipped: %+v", l)
	}
	for _, e := range l.Entries {
		if e.Name == "escape" && e.Type != deviceapi.FileTypeLink {
			t.Fatalf("link reported as %s", e.Type)
		}
	}
}

func TestWriteLimits(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shared")
	s := New(Options{Dir: dir, MaxSize: 4})
	defer s.Close()
	ctx := t.Context()
	if _, err := s.Write(ctx, "/big.bin", 5, strings.NewReader("12345")); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatalf("oversized: %v", err)
	}
	if _, err := s.Write(ctx, "/short.bin", 4, strings.NewReader("12")); deviceapi.Code(err) != "failed" {
		t.Fatalf("truncated body: %v", err)
	}
	if _, err := s.Stat(ctx, "/short.bin"); deviceapi.Code(err) != "not_found" {
		t.Fatal("a truncated upload was kept")
	}
	write(t, s, "/keep.txt", "old")
	if _, err := s.Write(ctx, "/keep.txt", 4, strings.NewReader("n")); err == nil {
		t.Fatal("a truncated overwrite succeeded")
	}
	if got := read(t, s, "/keep.txt", 0, 0); got != "old" {
		t.Fatalf("a failed overwrite destroyed the file: %q", got)
	}
	if l, err := s.List(ctx, "/", 0, 0); err != nil || len(l.Entries) != 1 {
		t.Fatalf("partial uploads are visible: %+v %v", l, err)
	}
	if _, err := s.Delete(ctx, "/"+partsDir, true); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatalf("the parts folder can be reached: %v", err)
	}
	if _, err := s.Mkdir(ctx, "/folder"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(ctx, "/folder", 1, strings.NewReader("x")); deviceapi.Code(err) != "conflict" {
		t.Fatalf("write over a folder: %v", err)
	}
	if _, err := s.List(ctx, "/missing", 0, 0); deviceapi.Code(err) != "not_found" {
		t.Fatalf("list missing: %v", err)
	}
}

func FuzzPaths(f *testing.F) {
	for _, seed := range []string{"/a.txt", "/../x", "/a/../../b", "/Android/data", "/\u202e", "//", "/a/./b"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, p string) {
		dir := filepath.Join(t.TempDir(), "shared")
		s := New(Options{Dir: dir})
		defer s.Close()
		if _, err := s.Write(t.Context(), p, 1, strings.NewReader("x")); err != nil {
			return
		}
		clean, err := deviceapi.CleanPath(p)
		if err != nil {
			t.Fatalf("wrote an invalid path %q", p)
		}
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(clean[1:]))); err != nil {
			t.Fatalf("%q landed outside the folder: %v", p, err)
		}
	})
}
