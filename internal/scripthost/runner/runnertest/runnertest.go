package runnertest

import (
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner"
)

var command = sync.OnceValues(func() ([]string, error) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		return nil, errors.New("these tests run skills and need bun in PATH; run them with mise exec -- (mise.toml pins the version)")
	}
	out, err := exec.Command(bun, "-e", "console.log(process.execPath)").Output()
	if err != nil {
		return nil, errors.New("bun in PATH does not run; run mise install")
	}
	_, self, _, ok := runtime.Caller(0)
	if !ok {
		return nil, errors.New("the vendored bundle cannot be found")
	}
	dir := filepath.Join(filepath.Dir(self), "..", "bundle")
	return []string{strings.TrimSpace(string(out)), filepath.Join(dir, "supervisor.js"), filepath.Join(dir, "runner.js")}, nil
})

var shared = sync.OnceValues(func() (*runner.Host, error) {
	cmd, err := command()
	if err != nil {
		return nil, err
	}
	return runner.New(runner.NewPool(runner.Local{Command: cmd}, runner.Options{})), nil
})

// Command starts the vendored supervisor with bun from PATH.
func Command(t testing.TB) []string {
	t.Helper()
	cmd, err := command()
	if err != nil {
		t.Fatal(err)
	}
	return cmd
}

// New gives the engine every test of the process shares. Its supervisor ends with the process.
func New(t testing.TB) scripthost.Engine {
	t.Helper()
	h, err := shared()
	if err != nil {
		t.Fatal(err)
	}
	return h
}
