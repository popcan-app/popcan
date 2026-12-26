package backup

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/store/db"
)

// machineRows are the servers of this Popcan before a restore. The main key itself is not here: internal/machines/service
// finds it beside the database.
type machineRows struct {
	Self db.MachineSelfRow `json:"self"`
	Rows []db.Machine      `json:"rows"`
	// On is the switch, empty when it was never touched.
	On string `json:"on"`
	// Main is the server that was the main one before, nil when there was none.
	Main *db.MachineMain `json:"main,omitempty"`
}

// machineRowsOf is nil where there never was another server, also when the switch already made a key: nobody knows that one.
func machineRowsOf(ctx context.Context, q *db.Queries) *machineRows {
	self, err := q.MachineSelf(ctx)
	if err != nil {
		return nil
	}
	rows, err := q.MachineRows(ctx)
	if err != nil || len(rows) < 2 {
		return nil
	}
	on, err := q.GetSetting(ctx, machines.Setting)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	out := &machineRows{Self: self, Rows: rows, On: on}
	switch m, err := q.MachineMain(ctx); {
	case err == nil:
		out.Main = &m
	case !errors.Is(err, sql.ErrNoRows):
		return nil
	}
	return out
}

// put replaces the servers of the backup. Their logins are asked for anew.
func (m *machineRows) put(ctx context.Context, q *db.Queries, now time.Time) error {
	if err := errors.Join(q.MachineSelfClear(ctx), q.MachineCodesClear(ctx), q.MachineRowsClear(ctx)); err != nil {
		return err
	}
	for _, r := range m.Rows {
		if err := q.MachineRowPut(ctx, db.MachineRowPutParams(r)); err != nil {
			return err
		}
	}
	if err := q.MachineSelfPut(ctx, db.MachineSelfPutParams(m.Self)); err != nil {
		return err
	}
	if err := m.putMain(ctx, q); err != nil {
		return err
	}
	if m.On == "" {
		return q.DeleteSetting(ctx, machines.Setting)
	}
	return q.PutSetting(ctx, db.PutSettingParams{Key: machines.Setting, Value: m.On, UpdatedAt: now.Unix()})
}

func (m *machineRows) putMain(ctx context.Context, q *db.Queries) error {
	if err := q.MachineMainForget(ctx); err != nil || m.Main == nil {
		return err
	}
	x := *m.Main
	if err := q.MachineMainPut(ctx, db.MachineMainPutParams{
		Way: x.Way, Was: x.Was, Name: x.Name, Since: x.Since, BackupAt: x.BackupAt, Addresses: x.Addresses, TellUntil: x.TellUntil, ClearAt: x.ClearAt,
	}); err != nil || x.ToldAt == 0 {
		return err
	}
	_, err := q.MachineMainTold(ctx, x.ToldAt)
	return err
}
