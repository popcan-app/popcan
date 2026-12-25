package store

import (
	"testing"
)

func TestRowsOfOldDevicesMoveToThePhone(t *testing.T) {
	ctx := t.Context()
	path, raw, _ := migratedTo(t, 276)
	for _, q := range []string{
		`INSERT INTO devices (id, name, kind, state, sidecar_token, created_at, updated_at) VALUES ('dold', 'Pixel', 'tablet', 'running', 'pcs_a', 1, 1), ('dnew', 'Tablet', 'tablet', 'stopped', 'pcs_b', 2, 2)`,
		`INSERT INTO calendar_events (id, calendar, title, starts_at, ends_at, uid, source, device, created_at, updated_at) VALUES
		  ('e1', 'Work', 'Standup', 1, 2, 'u1', 'device', 'dold', 1, 1),
		  ('e2', 'Work', 'Standup', 1, 2, 'u1', 'device', 'dnew', 1, 1),
		  ('e3', 'Work', 'Review', 1, 2, 'u2', 'device', 'dnew', 1, 1),
		  ('e4', 'Popcan', 'Mine', 1, 2, 'u1', 'local', '', 1, 1)`,
		`INSERT INTO inbox_items (id, kind, source, sender, sender_key, title, device_id, ref, created_at) VALUES ('i1', 'notification', 'app', 'App', 'app', 'Hi', 'dold', 'k1', 1), ('i2', 'approval', 'agent', 'Agent', 'agent', 'Ok?', '', '', 1)`,
	} {
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	_ = raw.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for q, want := range map[string]int{
		`SELECT count(*) FROM devices WHERE id = 'phone' AND name = 'Pixel' AND sidecar_token = 'pcs_a'`: 1,
		`SELECT count(*) FROM devices`: 1,
		`SELECT count(*) FROM calendar_events WHERE source = 'device' AND device = 'phone'`:    2,
		`SELECT count(*) FROM calendar_events WHERE source = 'device' AND device != 'phone'`:   0,
		`SELECT count(*) FROM calendar_events WHERE source = 'local' AND device = ''`:          1,
		`SELECT count(*) FROM inbox_items WHERE kind = 'notification' AND device_id = 'phone'`: 1,
		`SELECT count(*) FROM inbox_items WHERE kind = 'approval' AND device_id = ''`:          1,
	} {
		var n int
		if err := s.DB.QueryRowContext(ctx, q).Scan(&n); err != nil || n != want {
			t.Errorf("%s: %d, want %d %v", q, n, want, err)
		}
	}
}
