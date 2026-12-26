package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/store"
)

func TestAServerWithoutTheRoleDoesNotBegin(t *testing.T) {
	t.Parallel()
	cfg := config.Config{DataDir: t.TempDir()}
	if aside, err := Aside(t.Context(), cfg, store.NopLogger()); aside || err != nil {
		t.Fatal(aside, err)
	}
	if left, err := os.ReadDir(cfg.DataDir); err != nil || len(left) != 0 {
		t.Fatal(left, err)
	}
	dir := machineDir(cfg)
	if err := role.Change(dir, role.Role{State: role.Frozen}, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	if aside, err := Aside(t.Context(), cfg, store.NopLogger()); !aside || !errors.Is(err, machines.ErrNotBuilt) {
		t.Fatal(aside, err)
	}
	if err := os.WriteFile(filepath.Join(dir, role.File), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if aside, err := Aside(t.Context(), cfg, store.NopLogger()); !aside || !errors.Is(err, role.ErrBroken) {
		t.Fatal(aside, err)
	}
}
