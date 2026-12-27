package enginetest

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

// Local runs the program as a process of this user, for tests. It has the whole network and enforces no read-only mount.
type Local struct {
	Program string
	// Cache is the folder of the caches; every area gets its own below it.
	Cache string
	// Volumes says which folder stands for a volume. Its files lie below it in engine.VolumeFolder.
	Volumes map[string]string
	// Kill ends each run without a warning after this time, if set.
	Kill time.Duration
	// Started is told of each run, for a test that ends one at a point of its own.
	Started func(*os.Process)
}

var _ engine.Runner = Local{}

func (l Local) Run(ctx context.Context, c engine.Command) (code int, err error) {
	if err := c.Check(); err != nil {
		return 0, err
	}
	tmp, err := os.MkdirTemp("", "engine-")
	if err != nil {
		return 0, engine.ErrCannotRun
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	secrets, work := filepath.Join(tmp, "secrets"), filepath.Join(tmp, "work")
	if errors.Join(os.Mkdir(secrets, 0o700), os.Mkdir(work, 0o700)) != nil {
		return 0, engine.ErrCannotRun
	}
	paths := map[string]string{}
	for _, m := range c.Mounts {
		paths[m.Name] = m.Folder
		if m.Volume != "" {
			paths[m.Name] = l.Volumes[m.Volume]
		}
		if in, err := os.Stat(paths[m.Name]); err != nil || !in.IsDir() {
			return 0, engine.ErrCannotRun
		}
	}
	for _, f := range c.Files {
		paths[f.Name] = filepath.Join(secrets, f.Name)
		if os.WriteFile(paths[f.Name], []byte(f.Data.Open()), 0o600) != nil {
			return 0, engine.ErrCannotRun
		}
	}
	word := func(w engine.Word) string { return w.Text + paths[w.Path] }
	args := make([]string, 0, len(c.Args))
	for _, w := range c.Args {
		args = append(args, word(w))
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	cmd := exec.CommandContext(ctx, l.Program, args...) //nolint:gosec // the program of the tests with the arguments of the engine
	cmd.Dir = work
	if c.Dir != "" {
		cmd.Dir = paths[c.Dir]
	}
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + work, "TMPDIR=" + work, "RESTIC_CACHE_DIR=" + filepath.Join(l.Cache, c.Area)}
	for _, v := range c.Env {
		cmd.Env = append(cmd.Env, v.Name+"="+word(v.Value))
	}
	var mu sync.Mutex
	cmd.Stdout, cmd.Stderr = guarded{&mu, c.Out, cancel}, guarded{&mu, c.Err, cancel}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 10 * time.Second
	if cmd.Start() != nil {
		if ctx.Err() != nil {
			return 0, context.Cause(ctx)
		}
		return 0, engine.ErrCannotRun
	}
	if l.Started != nil {
		l.Started(cmd.Process)
	}
	all := -cmd.Process.Pid
	if l.Kill > 0 {
		defer time.AfterFunc(l.Kill, func() { _ = syscall.Kill(all, syscall.SIGKILL) }).Stop()
	}
	_ = cmd.Wait()
	_ = syscall.Kill(all, syscall.SIGKILL)
	if ctx.Err() != nil {
		return 0, context.Cause(ctx)
	}
	if s, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && s.Signaled() {
		return 128 + int(s.Signal()), nil
	}
	return cmd.ProcessState.ExitCode(), nil
}

type guarded struct {
	mu  *sync.Mutex
	to  io.Writer
	end context.CancelCauseFunc
}

func (g guarded) Write(b []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.to == nil {
		return len(b), nil
	}
	n, err := g.to.Write(b)
	if err != nil {
		g.end(err)
	}
	return n, err
}

// Program finds restic of this version. Without it the test is skipped, and fails where CI is set.
func Program(t testing.TB, version string) string {
	t.Helper()
	at, err := exec.LookPath("restic")
	if err == nil {
		// A shim of mise works only in some folders.
		if real, err := filepath.EvalSymlinks(at); err == nil && filepath.Base(real) == "mise" {
			if out, err := exec.CommandContext(t.Context(), real, "which", "restic").Output(); err == nil {
				at = strings.TrimSpace(string(out))
			}
		}
		out, err := exec.CommandContext(t.Context(), at, "version").Output()
		if err == nil && strings.HasPrefix(string(out), "restic "+version+" ") {
			return at
		}
	}
	const say = "needs restic of mise.toml in PATH; run mise install and the tests with mise exec --"
	if os.Getenv("CI") != "" {
		t.Fatal(say)
	}
	t.Skip(say)
	return ""
}

// Folders is a fixture of an engine on areas in folders, as the program keeps them.
func Folders(t testing.TB, e engine.Engine) Fixture {
	t.Helper()
	root := t.TempDir()
	return Fixture{
		Engine: e,
		Area: func(name string) engine.Area {
			return engine.Area{Name: name, Key: engine.NewSecret("key of all"), Reach: engine.Reach{Folder: filepath.Join(root, name)}}
		},
		Damage: func(a engine.Area) {
			if err := os.Remove(Largest(t, a)); err != nil {
				t.Fatal(err)
			}
		},
		Rot: func(a engine.Area) {
			at := Largest(t, a)
			b, err := os.ReadFile(at)
			if err != nil {
				t.Fatal(err)
			}
			b[len(b)/3] ^= 1
			if err := errors.Join(os.Chmod(at, 0o600), os.WriteFile(at, b, 0o600)); err != nil {
				t.Fatal(err)
			}
		},
		Spoil: func(a engine.Area, snapshot string) {
			at := filepath.Join(a.Reach.Folder, "snapshots", snapshot)
			if err := errors.Join(os.Chmod(at, 0o600), os.WriteFile(at, make([]byte, 300), 0o600)); err != nil {
				t.Fatal(err)
			}
		},
		LoseKey: func(a engine.Area, id string) func() {
			at, aside := filepath.Join(a.Reach.Folder, "keys", id), filepath.Join(t.TempDir(), id)
			if err := os.Rename(at, aside); err != nil {
				t.Fatal(err)
			}
			return func() {
				if err := os.Rename(aside, at); err != nil {
					t.Fatal(err)
				}
			}
		},
	}
}

// Largest is the path of the largest file of data in an area that is a folder.
func Largest(t testing.TB, a engine.Area) string {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(a.Reach.Folder, "data", "*", "*"))
	if err != nil || len(all) == 0 {
		t.Fatal("no data in the area", err)
	}
	out, size := "", int64(-1)
	for _, at := range all {
		in, err := os.Stat(at)
		if err != nil {
			t.Fatal(err)
		}
		if in.Size() > size {
			out, size = at, in.Size()
		}
	}
	return out
}
