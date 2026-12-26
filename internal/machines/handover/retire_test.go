package handover

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/role"
)

func TestAReplacedServerThatJoinedKeepsItsDataAside(t *testing.T) {
	t.Parallel()
	since := time.Unix(1_800_000_000, 0)
	key := machinetest.NewKey(t)
	for name, cut := range map[string]bool{"at once": false, "after it was cut off": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data := t.TempDir()
			dir, wishes, aside := filepath.Join(data, "machine"), filepath.Join(data, "host"), filepath.Join(data, Replaced, "1800000000")
			for name, text := range map[string]string{
				database: "rows", "vault.key": "key", "skills/a": "skill", "machine/main.key": key.Open(), "machine/term.json": "{}", "machine/main.json": "bond", "host/role": "server\n", "backups/area": "mine",
			} {
				must(t, os.MkdirAll(filepath.Dir(filepath.Join(data, name)), 0o700))
				must(t, os.WriteFile(filepath.Join(data, name), []byte(text), 0o600))
			}
			must(t, Retire(data, dir, wishes, since))
			if !exists(data, database) {
				t.Fatal("the data of a main server was moved")
			}
			must(t, role.Change(dir, role.Role{State: role.Replaced, Term: key.Prove(7, attic)}, false, since))
			if cut {
				must(t, os.MkdirAll(filepath.Join(aside, "machine"), 0o700))
				must(t, os.Rename(filepath.Join(data, "machine/main.key"), filepath.Join(aside, "machine/main.key")))
				must(t, os.Rename(filepath.Join(data, "skills"), filepath.Join(aside, "skills")))
				if err := TakeBack(dir, data, since); err == nil {
					t.Fatal("half of the data became the main one")
				}
			}
			must(t, Retire(data, dir, wishes, since.Add(time.Hour)))
			for _, name := range []string{database, "vault.key", "skills/a", "machine/main.key", "machine/term.json"} {
				if exists(data, name) || !exists(aside, name) {
					t.Error("not aside:", name)
				}
			}
			if !exists(data, "machine/main.json") || !exists(data, "backups/area") || exists(data, "host/role") {
				t.Error("the bond, the backups or an old wish")
			}
			if r, err := role.Read(dir); err != nil || r.State != role.Waits || r.Code != codeCleared {
				t.Error(r, err)
			}
			if err := TakeBack(dir, data, since); !errors.Is(err, ErrNothing) {
				t.Error(err)
			}
			must(t, Retire(data, dir, wishes, since))
		})
	}
}

func exists(dir, name string) bool {
	_, err := os.Lstat(filepath.Join(dir, name))
	return err == nil
}
