package folders

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestAFolderIsFilledOnceWithWhatAnImageHas(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	image, app := filepath.Join(tr.images, "0"), filepath.Join(tr.apps, "one/.popcan/web")
	write := func(at, text string, mode os.FileMode) {
		t.Helper()
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, []byte(text), 0o600), os.Chmod(at, mode)); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Unix(1_700_000_000, 0)
	write(filepath.Join(image, "srv/conf/sub/run"), "first", 0o755|os.ModeSetuid)
	write(filepath.Join(image, "file"), "x", 0o644)
	if err := errors.Join(
		os.Symlink("/nowhere", filepath.Join(image, "srv/conf/link")), os.Symlink("/srv/conf", filepath.Join(image, "conf")), os.Symlink("../../..", filepath.Join(image, "up")),
		os.Link(filepath.Join(image, "srv/conf/sub/run"), filepath.Join(image, "srv/conf/twice")), unix.Mkfifo(filepath.Join(image, "srv/conf/pipe"), 0o600),
		os.Chtimes(filepath.Join(image, "srv/conf/sub/run"), at, at), os.Chmod(filepath.Join(image, "srv/conf"), 0o750),
		os.MkdirAll(filepath.Join(app, "conf"), 0o755), os.MkdirAll(filepath.Join(app, "none"), 0o755), os.MkdirAll(filepath.Join(app, "file"), 0o755),
	); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() == 0 {
		if err := errors.Join(os.Lchown(filepath.Join(image, "srv/conf"), 70, 71), os.Lchown(filepath.Join(image, "srv/conf/link"), 72, 73)); err != nil {
			t.Fatal(err)
		}
	}
	seed := func(from, to string) Seed { return Seed{From: Place{In: "0", Path: from}, To: "one/.popcan/web/" + to} }
	job := Job{Seed: []Seed{seed("/conf", "conf"), seed("/none", "none"), seed("/file", "file")}}
	r := tr.run(job)
	if r.Fault() != nil || !slices.Equal(r.Seeded, []string{"one/.popcan/web/conf"}) {
		t.Fatalf("%+v", r)
	}
	fi, err := os.Stat(filepath.Join(app, "conf/sub/run"))
	if err != nil || fi.Mode() != 0o755|os.ModeSetuid || !fi.ModTime().Equal(at) {
		t.Errorf("%v %v", fi, err)
	}
	other, err := os.Stat(filepath.Join(app, "conf/twice"))
	if err != nil || !os.SameFile(fi, other) {
		t.Error("two names of one file are two files", err)
	}
	if to, err := os.Readlink(filepath.Join(app, "conf/link")); err != nil || to != "/nowhere" {
		t.Error(to, err)
	}
	var top, link unix.Stat_t
	if err := errors.Join(unix.Stat(filepath.Join(app, "conf"), &top), unix.Lstat(filepath.Join(app, "conf/link"), &link)); err != nil || top.Mode&0o777 != 0o750 {
		t.Errorf("%o %v", top.Mode, err)
	}
	if os.Getuid() == 0 && (top.Uid != 70 || top.Gid != 71 || link.Uid != 72 || link.Gid != 73) {
		t.Errorf("%+v %+v", top, link)
	}
	write(filepath.Join(app, "conf/sub/run"), "mine", 0o600)
	if r := tr.run(job); r.Fault() != nil || len(r.Seeded) != 0 {
		t.Errorf("%+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(app, "conf/sub/run")); string(b) != "mine" {
		t.Errorf("what the app wrote was written over: %q", b)
	}
	if left, _ := filepath.Glob(filepath.Join(tr.apps, "one.*")); len(left) != 0 {
		t.Error(left)
	}
	r = tr.run(Job{Look: &Look{Places: []Place{{"0", "/conf"}, {"0", "/file"}, {"0", "/none"}, {"0", "/up/etc"}}, Dir: "one/.popcan"}})
	slices.Sort(r.Names)
	if r.Fault() != nil || !slices.Equal(r.Other, []Place{{"0", "/file"}}) || !slices.Equal(r.Names, []string{"web/conf", "web/file", "web/none"}) {
		t.Errorf("%+v", r)
	}
	if err := errors.Join(os.RemoveAll(filepath.Join(app, "none")), os.Symlink(filepath.Join(app, "conf"), filepath.Join(app, "none"))); err != nil {
		t.Fatal(err)
	}
	if r := tr.run(Job{Seed: []Seed{seed("/conf", "none")}}); !errors.Is(r.Fault(), ErrLink) {
		t.Errorf("%+v", r)
	}
}

func TestARenameElsewhereStopsNoLookIntoAnImage(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	image := filepath.Join(tr.images, "0")
	if err := errors.Join(os.MkdirAll(filepath.Join(image, "a/b"), 0o755), os.WriteFile(filepath.Join(image, "a/users"), []byte("x"), 0o600),
		os.Symlink("../a/b/../users", filepath.Join(image, "etc/passwd"))); err != nil {
		t.Fatal(err)
	}
	one, two := filepath.Join(tr.shared, "one"), filepath.Join(tr.shared, "two")
	if err := os.Mkdir(one, 0o755); err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				_ = errors.Join(os.Rename(one, two), os.Rename(two, one))
			}
		}
	}()
	defer func() { close(stop); <-done }()
	for range 20_000 {
		if b, err := tr.fromImage(0, "etc/passwd"); err != nil || string(b) != "x" {
			t.Fatalf("%q %v", b, err)
		}
		r := tr.run(Job{Look: &Look{Places: []Place{{"0", "/a/b/../users"}}}})
		if r.Fault() != nil || len(r.Other) != 1 {
			t.Fatalf("%+v", r)
		}
	}
}
