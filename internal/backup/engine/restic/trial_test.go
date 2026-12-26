package restic

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
)

func fill(t *testing.T, folder string, seed uint64, files, size int) {
	t.Helper()
	r := rand.NewChaCha8([32]byte{byte(seed), byte(seed >> 8), 1})
	for i := range files {
		b := make([]byte, size)
		_, _ = r.Read(b)
		must(t, os.WriteFile(filepath.Join(folder, strconv.Itoa(i)), b, 0o600))
	}
}

func random(t *testing.T, files, size int) string {
	t.Helper()
	dir := t.TempDir()
	fill(t, dir, 0, files, size)
	return dir
}

func alike(t *testing.T, a, b string) {
	t.Helper()
	all, err := os.ReadDir(a)
	must(t, err)
	for _, x := range all {
		one, err := os.ReadFile(filepath.Join(a, x.Name()))
		must(t, err)
		two, err := os.ReadFile(filepath.Join(b, x.Name()))
		must(t, err)
		if !bytes.Equal(one, two) {
			t.Fatal(x.Name(), "differs")
		}
	}
}

func TestKilledAtAnyPoint(t *testing.T) {
	t.Parallel()
	for name, do := range map[string]func(e *Engine, a engine.Area, src, to, first string) error{
		"backup": func(e *Engine, a engine.Area, src, _, _ string) error {
			_, err := e.Backup(t.Context(), a, engine.Source{Folder: src}, nil, nil)
			return err
		},
		"prune": func(e *Engine, a engine.Area, _, _, _ string) error { return e.Prune(t.Context(), a) },
		"restore": func(e *Engine, a engine.Area, _, to, first string) error {
			return e.Restore(t.Context(), a, first, "", engine.Target{Folder: to}, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l, f := trial(t)
			e, ctx := New(l), t.Context()
			a, src, to := f.Area("one"), random(t, 40, 200<<10), t.TempDir()
			must(t, e.Init(ctx, a, nil))
			first, err := e.Backup(ctx, a, engine.Source{Folder: src}, nil, nil)
			must(t, err)
			was, now := src, t.TempDir()
			whole, killed := time.Duration(0), 0
			for i := range 4 {
				fill(t, now, uint64(i+1), 40, 200<<10)
				if name == "prune" {
					junk, err := e.Backup(ctx, a, engine.Source{Folder: now}, nil, nil)
					must(t, err)
					must(t, e.Forget(ctx, a, []string{junk.ID}))
				}
				k := l
				began := time.Now()
				if i > 0 {
					k.Kill = whole * time.Duration(i) / 4
				}
				err := do(New(k), a, now, to, first.ID)
				switch {
				case i == 0:
					must(t, err)
					whole = time.Since(began)
				case err != nil:
					want(t, err, engine.ErrInterrupted)
					killed++
				}
				must(t, e.Unlock(ctx, a))
			}
			t.Logf("killed %d of 3, one takes %v", killed, whole)
			must(t, do(e, a, now, to, first.ID))
			_, err = e.Check(ctx, a, 1, 1)
			must(t, err)
			if name != "restore" {
				to = t.TempDir()
				must(t, e.Restore(ctx, a, first.ID, "", engine.Target{Folder: to}, nil))
			}
			alike(t, was, to)
		})
	}
}

func TestHolesStayHoles(t *testing.T) {
	t.Parallel()
	const size = 256 << 20
	_, f := trial(t)
	e, ctx, src, to := f.Engine, t.Context(), t.TempDir(), t.TempDir()
	file, err := os.Create(filepath.Join(src, "image"))
	must(t, err)
	_, err = file.WriteAt([]byte("data"), size/2)
	must(t, errors.Join(err, file.Truncate(size), file.Close()))
	must(t, os.Link(filepath.Join(src, "image"), filepath.Join(src, "same")))
	a := f.Area("one")
	must(t, e.Init(ctx, a, nil))
	s, err := e.Backup(ctx, a, engine.Source{Folder: src}, nil, nil)
	must(t, err)
	must(t, e.Restore(ctx, a, s.ID, "", engine.Target{Folder: to}, nil))
	in, err := os.Stat(filepath.Join(to, "image"))
	must(t, err)
	st, ok := in.Sys().(*syscall.Stat_t)
	if !ok || in.Size() != size || st.Blocks*512 > size/4 {
		t.Fatalf("%d bytes long, %d on the disk", in.Size(), st.Blocks*512)
	}
	link, err := os.Stat(filepath.Join(to, "same"))
	must(t, err)
	if !os.SameFile(in, link) {
		t.Fatal("two names became two files")
	}
}

func TestAnAreaIsOneFileAndBack(t *testing.T) {
	t.Parallel()
	_, f := trial(t)
	e, ctx, src := f.Engine, t.Context(), random(t, 3, 100<<10)
	a, b := f.Area("one"), f.Area("two")
	must(t, e.Init(ctx, a, nil))
	s, err := e.Backup(ctx, a, engine.Source{Folder: src}, nil, nil)
	must(t, err)
	var file bytes.Buffer
	w := tar.NewWriter(&file)
	must(t, errors.Join(w.AddFS(os.DirFS(a.Reach.Folder)), w.Close()))
	r := tar.NewReader(&file)
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		must(t, err)
		at := filepath.Join(b.Reach.Folder, h.Name)
		if h.Typeflag == tar.TypeDir {
			must(t, os.MkdirAll(at, 0o700))
			continue
		}
		data, err := io.ReadAll(r)
		must(t, errors.Join(err, os.MkdirAll(filepath.Dir(at), 0o700), os.WriteFile(at, data, 0o600)))
	}
	_, err = e.Check(ctx, b, 1, 1)
	must(t, err)
	to := t.TempDir()
	must(t, e.Restore(ctx, b, s.ID, "", engine.Target{Folder: to}, nil))
	alike(t, src, to)
}

func TestVolumes(t *testing.T) {
	t.Parallel()
	l, f := trial(t)
	phone, fresh, empty := t.TempDir(), t.TempDir(), t.TempDir()
	src, to := filepath.Join(phone, engine.VolumeFolder), filepath.Join(fresh, engine.VolumeFolder)
	must(t, errors.Join(os.Rename(random(t, 3, 100), src), os.Mkdir(to, 0o700), os.Mkdir(filepath.Join(empty, engine.VolumeFolder), 0o700)))
	l.Volumes = map[string]string{"phone": phone, "new": fresh, "empty": empty}
	e, ctx, a := New(l), t.Context(), f.Area("one")
	must(t, e.Init(ctx, a, nil))
	_, err := e.Backup(ctx, a, engine.Source{Volume: "empty"}, nil, nil)
	want(t, err, engine.ErrSource)
	s, err := e.Backup(ctx, a, engine.Source{Volume: "phone"}, nil, nil)
	must(t, err)
	must(t, e.Restore(ctx, a, s.ID, "", engine.Target{Volume: "new"}, nil))
	alike(t, src, to)
}

func TestAKeyFileThatIsCut(t *testing.T) {
	t.Parallel()
	_, f := trial(t)
	a := f.Area("one")
	must(t, f.Engine.Init(t.Context(), a, nil))
	all, err := filepath.Glob(filepath.Join(a.Reach.Folder, "keys", "*"))
	must(t, err)
	must(t, errors.Join(os.Chmod(all[0], 0o600), os.Truncate(all[0], 0)))
	_, err = f.Engine.List(t.Context(), a)
	want(t, err, engine.ErrKey)
}

func TestDataThatIsRefusedIsNotBroken(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	_, f := trial(t)
	e, ctx, a := f.Engine, t.Context(), f.Area("one")
	must(t, e.Init(ctx, a, nil))
	_, err := e.Backup(ctx, a, engine.Source{Folder: random(t, 3, 100)}, nil, nil)
	must(t, err)
	must(t, os.Chmod(enginetest.Largest(t, a), 0))
	r, err := e.Check(ctx, a, 1, 1)
	if want(t, err, engine.ErrRefused); !r.Clean() {
		t.Fatalf("%+v", r)
	}
}

func TestADamagedIndexAndSnapshot(t *testing.T) {
	t.Parallel()
	_, f := trial(t)
	e, ctx, src, a := f.Engine, t.Context(), random(t, 3, 100), f.Area("one")
	must(t, e.Init(ctx, a, nil))
	s, err := e.Backup(ctx, a, engine.Source{Folder: src}, nil, nil)
	must(t, err)
	spoil := func(kind string) {
		all, err := filepath.Glob(filepath.Join(a.Reach.Folder, kind, "*"))
		must(t, err)
		b, err := os.ReadFile(all[0])
		must(t, err)
		b[len(b)/2] ^= 1
		must(t, errors.Join(os.Chmod(all[0], 0o600), os.WriteFile(all[0], b, 0o600)))
	}
	spoil("index")
	r, err := e.Check(ctx, a, 0, 0)
	if want(t, err, engine.ErrDamaged); !r.Index {
		t.Fatalf("%+v", r)
	}
	must(t, e.Repair(ctx, a, r))
	_, err = e.Check(ctx, a, 1, 1)
	must(t, err)
	spoil("snapshots")
	r, err = e.Check(ctx, a, 0, 0)
	if want(t, err, engine.ErrDamaged); len(r.Snapshots) != 1 || r.Snapshots[0] != s.ID {
		t.Fatalf("%+v", r)
	}
}

func TestOneBrokenSnapshotHidesNoOther(t *testing.T) {
	t.Parallel()
	_, f := trial(t)
	ctx, src, a := t.Context(), random(t, 3, 100), f.Area("one")
	must(t, f.Engine.Init(ctx, a, nil))
	var ids []string
	for range 5 {
		s, err := f.Engine.Backup(ctx, a, engine.Source{Folder: src}, nil, nil)
		must(t, err)
		ids = append(ids, s.ID)
	}
	f.Spoil(a, ids[1])
	f.Spoil(a, ids[4])
	fresh, _ := trial(t)
	e := New(fresh)
	got, err := e.List(ctx, a)
	if want(t, err, engine.ErrDamaged); len(got) != 3 || got[0].ID != ids[0] || got[1].ID != ids[2] || got[2].ID != ids[3] {
		t.Fatalf("%+v", got)
	}
	to := t.TempDir()
	must(t, e.Restore(ctx, a, ids[3], "", engine.Target{Folder: to}, nil))
	alike(t, src, to)
	b := f.Area("two")
	must(t, e.Init(ctx, b, &a))
	must(t, e.Copy(ctx, a, b, ids[3:4]))
	// The first engine still has the files as they were.
	r, err := f.Engine.Check(ctx, a, 1, 1)
	want(t, err, engine.ErrDamaged)
	must(t, f.Engine.Repair(ctx, a, r))
	last, _ := trial(t)
	if got, err := New(last).List(ctx, a); err != nil || len(got) != 3 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAnAreaThatWasOnlyBegun(t *testing.T) {
	t.Parallel()
	_, f := trial(t)
	a := f.Area("one")
	must(t, f.Engine.Init(t.Context(), a, nil))
	must(t, os.Remove(filepath.Join(a.Reach.Folder, "config")))
	want(t, f.Engine.Init(t.Context(), a, nil), engine.ErrBegun)
}
