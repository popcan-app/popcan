package store

import "testing"

func TestConversationsCarryOver(t *testing.T) {
	ctx := t.Context()
	for global, want := range map[string]string{"false": "l1:0 l2:0", "true": "l1:0"} {
		_, raw, p := migratedTo(t, 365)
		for _, q := range []string{
			`INSERT INTO tel_accounts (id, provider, name, hook_id, created_at) VALUES ('a', 'twilio', 'A', 'ha', 1), ('b', 'twilio', 'B', 'hb', 1)`,
			`INSERT INTO tel_lines (id, account_id, number, label, created_at) VALUES ('l1', 'a', '1', 'l', 1), ('l2', 'b', '2', 'l', 1)`,
			`INSERT INTO call_routes (line_id, voicemail, updated_at) VALUES ('l1', 0, 1)`,
			`INSERT INTO settings (key, value, updated_at) VALUES ('calls.voicemail', '` + global + `', 1)`,
			`INSERT INTO tel_threads (id, line_id, peer, last_at) VALUES ('t', 'l1', '3', 1)`,
			`INSERT INTO tel_messages (id, thread_id, direction, text, source, at, created_at, blocked) VALUES ('m1', 't', 'in', 'Hi', 'hook', 1, 7, 1), ('m2', 't', 'in', 'Yo', 'poll', 1, 9, 0)`,
			`INSERT INTO tel_calls (id, line_id, peer, direction, status, at, media, heard) VALUES ('c1', 'l1', '3', 'in', 'missed', 1, '', 0), ('c2', 'l1', '3', 'in', 'voicemail', 1, 'voicemail', 0), ('c3', 'l1', '3', 'in', 'voicemail', 1, 'voicemail', 1)`,
		} {
			if _, err := raw.ExecContext(ctx, q); err != nil {
				t.Fatal(q, err)
			}
		}
		if _, err := p.UpTo(ctx, 368); err != nil {
			t.Fatal(err)
		}
		for q, want := range map[string]string{
			`SELECT group_concat(line_id || ':' || voicemail, ' ') FROM (SELECT * FROM call_routes ORDER BY line_id)`:              want,
			`SELECT group_concat(id || ':' || blocked_reason || ':' || folded, ' ') FROM (SELECT * FROM tel_messages ORDER BY id)`: "m1:spam:hi m2::yo",
			`SELECT group_concat(id, ' ') FROM tel_calls WHERE seen = 0`:                                                           "c2",
			`SELECT group_concat(id || ':' || hook_at, ' ') FROM (SELECT * FROM tel_accounts ORDER BY id)`:                         "a:7 b:0",
			`SELECT CAST(COUNT(*) AS TEXT) FROM settings WHERE key = 'calls.voicemail'`:                                            "0",
		} {
			var got string
			if err := raw.QueryRowContext(ctx, q).Scan(&got); err != nil || got != want {
				t.Errorf("%s with %s: %q %v, want %q", q, global, got, err, want)
			}
		}
		if _, err := p.DownTo(ctx, 365); err != nil {
			t.Fatal(err)
		}
		_ = raw.Close()
	}
}
