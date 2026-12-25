package export

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
)

// TestTarAndResticAloneOpenAFile is the way back in docs/INSTALL.md for who has no Popcan.
func TestTarAndResticAloneOpenAFile(t *testing.T) {
	t.Parallel()
	program := enginetest.Program(t, restic.Version)
	dir := t.TempDir()
	key := filepath.Join(dir, "key.txt")
	run := func(name string, args ...string) string {
		t.Helper()
		c := exec.CommandContext(t.Context(), name, args...)
		c.Dir = dir
		c.Env = append(os.Environ(), "RESTIC_CACHE_DIR="+filepath.Join(dir, "cache"))
		b, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, b)
		}
		return string(b)
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("key.txt", "PCBK2-TEST\n")
	if err := os.Mkdir(filepath.Join(dir, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	write("data/popcan.db", "all of it")
	run(program, "-r", "from/popcan", "--password-file", key, "init")
	run(program, "-r", "from/popcan", "--password-file", key, "backup", "data")

	f, err := Pack(filepath.Join(dir, "from"), "popcan")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(io.NewSectionReader(f, 0, f.Size()))
	if err != nil {
		t.Fatal(err)
	}
	write("server.popcan", string(b))

	run("tar", "-xf", "server.popcan")
	if out := run(program, "-r", "areas/popcan", "--password-file", key, "snapshots"); !strings.Contains(out, "1 snapshots") {
		t.Fatal(out)
	}
	run(program, "-r", "areas/popcan", "--password-file", key, "restore", "latest", "--target", "out")
	found := ""
	if err := filepath.WalkDir(filepath.Join(dir, "out"), func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Name() == "popcan.db" {
			text, rerr := os.ReadFile(p)
			found, err = string(text), rerr
		}
		return err
	}); err != nil || found != "all of it" {
		t.Fatal(found, err)
	}
}
