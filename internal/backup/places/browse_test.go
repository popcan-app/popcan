package places

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
)

// leave is a server that backs up to a place, and what a new one sees there.
func leave(t *testing.T, e engine.Engine, old, now *Book, p Place) {
	t.Helper()
	p = save(t, old, p)
	for _, thing := range []string{"popcan", "popcan-ab2c"} {
		a, err := old.Area(t.Context(), p, thing, key, "")
		must(t, err)
		must(t, e.Init(t.Context(), a, nil))
	}
	got, err := now.Browse(t.Context(), p)
	must(t, err)
	if len(got) != 1 || got[0].Place.Server != p.Server || !slices.Equal(got[0].Things, []string{"popcan", "popcan-ab2c"}) {
		t.Fatalf("%+v", got)
	}
	a, err := now.AreaLeft(t.Context(), got[0].Place, "popcan", key)
	must(t, err)
	if keys, err := e.Keys(t.Context(), a); err != nil || len(keys) != 1 {
		t.Fatalf("%+v %v", keys, err)
	}
	if len(now.List()) != 1 {
		t.Fatal("a look put the place into the list")
	}
	const note = "popcan-main-0123456789abcdef0123456789abcdef"
	if raw, err := now.ReadNote(t.Context(), p, note); err != nil || raw != nil {
		t.Fatalf("a note nobody left: %q %v", raw, err)
	}
	for _, text := range []string{"a longer note", "short"} {
		must(t, old.WriteNote(t.Context(), p, note, []byte(text)))
		if raw, err := now.ReadNote(t.Context(), p, note); err != nil || string(raw) != text {
			t.Fatalf("%q %v", raw, err)
		}
	}
	if left, err := now.Browse(t.Context(), p); err != nil || len(left) != 1 || !slices.Equal(left[0].Things, got[0].Things) {
		t.Fatalf("a note is taken for a server: %+v %v", left, err)
	}
	if _, err := now.ReadNote(t.Context(), p, "../"+note); !errors.Is(err, engine.ErrInvalid) {
		t.Fatal(err)
	}
	if err := old.WriteNote(t.Context(), p, note, make([]byte, MaxNote+1)); !errors.Is(err, engine.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestADiskShowsWhatAnotherServerLeft(t *testing.T) {
	t.Parallel()
	e, o := newReal(t), options(t)
	old := open(t, o)
	o.Keys = t.TempDir()
	must(t, os.Mkdir(filepath.Join(plug(t, o, "usb"), "holiday"), 0o700))
	leave(t, e, old, open(t, o), Place{Name: "USB", Kind: KindDisk, Disk: enginetest.DiskID("usb")})
	must(t, os.Mkdir(filepath.Join(plug(t, o, "empty"), "popcan-aaaaaaaa"), 0o700))
	if got, err := open(t, o).Browse(t.Context(), Place{Name: "E", Kind: KindDisk, Disk: enginetest.DiskID("empty")}); err != nil || len(got) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	var tr *Trouble
	if _, err := open(t, o).Browse(t.Context(), Place{Name: "E", Kind: KindDisk, Disk: enginetest.DiskID("gone")}); !errors.As(err, &tr) || !errors.Is(err, engine.ErrPlaceGone) {
		t.Fatal(err)
	}
}

func TestS3ShowsWhatAnotherServerLeft(t *testing.T) {
	t.Parallel()
	e, bin, port, root := newReal(t), program(t, "versitygw"), freePort(t), t.TempDir()
	start(t, []string{"ROOT_ACCESS_KEY=testkey", "ROOT_SECRET_KEY=se+cret/"}, port, bin, "--quiet", "--region", "home", "--port", "127.0.0.1:"+strconv.Itoa(port), "posix", root)
	old, now := open(t, options(t)), open(t, options(t))
	old.limit, now.limit = 5*time.Minute, 5*time.Minute
	p := bucket()
	p.Address, p.Region, p.Folder, p.AccessKey, p.Secret = "http://127.0.0.1:"+strconv.Itoa(port), "home", "a folder/Ä", "testkey", engine.NewSecret("se+cret/")
	leave(t, e, old, now, p)
	p.Secret = engine.NewSecret("wrong")
	if _, err := now.Browse(t.Context(), p); !errors.Is(err, engine.ErrRefused) {
		t.Fatal(err)
	}
	p.Secret, p.Bucket = engine.NewSecret("se+cret/"), "nothing-here"
	if got, err := now.Browse(t.Context(), p); err != nil || len(got) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestSFTPShowsWhatAnotherServerLeft(t *testing.T) {
	t.Parallel()
	e, server := newReal(t), ""
	for _, at := range []string{"/usr/libexec/sftp-server", "/usr/lib/openssh/sftp-server", "/usr/lib/ssh/sftp-server"} {
		if _, err := os.Stat(at); err == nil {
			server = at
		}
	}
	if server == "" {
		t.Skip("no sftp-server on this machine")
	}
	old, now := open(t, options(t)), open(t, options(t))
	s := serve(t, byPassword("pass word"), server, t.TempDir())
	p := nas(t, old, s)
	p.Password, p.Folder = engine.NewSecret("pass word"), "my copies"
	leave(t, e, old, now, p)
	p.Folder = "nothing here"
	if got, err := now.Browse(t.Context(), p); err != nil || len(got) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	p.Password = engine.NewSecret("wrong")
	if _, err := now.Browse(t.Context(), p); !errors.Is(err, ErrSignIn) {
		t.Fatal(err)
	}
}

func FuzzNamesOfAnSFTPServer(f *testing.F) {
	one := binary.BigEndian.AppendUint32(nil, 1)
	for _, x := range []string{"popcan-aaaaaaaa", "drwx"} {
		one = append(binary.BigEndian.AppendUint32(one, uint32(len(x))), x...)
	}
	f.Add(binary.BigEndian.AppendUint32(one, 0))
	f.Add(binary.BigEndian.AppendUint32(nil, 1<<31))
	f.Fuzz(func(t *testing.T, b []byte) {
		names, ok := namesOf(b)
		if ok && len(names)*12 > len(b) {
			t.Fatal("more names than bytes")
		}
		_, _ = left(context.Background(), Place{Folder: "x"}, func(context.Context, string) ([]string, error) { return names, nil })
	})
}

func TestADiskThatHangsHoldsNobodyUp(t *testing.T) {
	t.Parallel()
	o := options(t)
	plug(t, o, "nas")
	b, stuck := open(t, o), make(chan struct{})
	nas, usb := Place{Kind: KindDisk, Disk: enginetest.DiskID("nas")}, disk()
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer stop()
	if _, err := b.onDisk(ctx, nas, func(string) ([]byte, error) { <-stuck; return nil, nil }); !errors.Is(err, engine.ErrPlaceGone) {
		t.Fatal(err)
	}
	asked := func(string) ([]byte, error) { return []byte("x"), nil }
	if _, err := b.onDisk(t.Context(), nas, asked); !errors.Is(err, engine.ErrPlaceGone) {
		t.Error("a second call hangs beside the first:", err)
	}
	if raw, err := b.onDisk(t.Context(), usb, asked); err != nil || string(raw) != "x" {
		t.Error("another disk waits too:", err)
	}
	close(stuck)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := b.onDisk(t.Context(), nas, asked); err == nil {
			return
		} else if time.Now().After(end) {
			t.Fatal("it is never asked again:", err)
		}
	}
}
