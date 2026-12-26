package fleet

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/store/db"
)

// ErrKept is an older phone that a move left behind. The owner goes back to it or deletes it before anything starts.
var ErrKept = fmt.Errorf("%w: a move left an older phone, and nobody said what becomes of it", devices.ErrState)

// kept refuses to start what a move left where a new phone would be made, and to take the place of a phone whose machine
// was removed while its old side is there.
func (m *Manager) kept(ctx context.Context, r db.Device) error {
	if r.DataID != "" && r.Machine == "" {
		return nil
	}
	ways, err := m.q.WaysBackOf(ctx, MoveThing)
	if err != nil || len(ways) == 0 {
		return err
	}
	if r.DataID == "" {
		if slices.ContainsFunc(ways, func(w db.WaysBack) bool { return w.Machine == r.Machine }) {
			return ErrKept
		}
		return nil
	}
	if _, err = m.q.MachineGet(ctx, r.Machine); errors.Is(err, sql.ErrNoRows) {
		return ErrKept
	}
	return err
}
