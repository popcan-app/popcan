package handover

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/machines/role"
)

// Retire ends the time as a server of its own on a machine that joined the one that replaced it. Its data moves aside and
// is not deleted. On any other machine it does nothing. Cut off anywhere, it goes on the next time.
func Retire(data, dir, wishes string, now time.Time) error {
	r, err := role.Read(dir)
	if err != nil || r.State != role.Replaced {
		return err
	}
	aside := filepath.Join(data, Replaced, strconv.FormatInt(r.Since, 10))
	if err := os.MkdirAll(filepath.Join(aside, "machine"), 0o700); err != nil {
		return err
	}
	top, err := os.ReadDir(data)
	if err != nil {
		return err
	}
	// Without its key no command makes half of the data the main one again.
	names := []string{filepath.Join("machine", "main.key"), filepath.Join("machine", "term.json")}
	for _, e := range top {
		if goes(e.Name()) {
			names = append(names, e.Name())
		}
	}
	for i, name := range names {
		if err := os.Rename(filepath.Join(data, name), filepath.Join(aside, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if i == 0 {
			if err := errors.Join(settle(filepath.Join(aside, "machine")), settle(dir)); err != nil {
				return err
			}
		}
	}
	// An old wish for the container of a server would undo what popcan-join does next.
	if err := errors.Join(settle(filepath.Join(aside, "machine")), settle(aside), settle(filepath.Dir(aside)), settle(data), drop(wishes, "role")); err != nil {
		return err
	}
	return role.Change(dir, role.Role{State: role.Waits, Code: codeCleared}, true, now)
}
