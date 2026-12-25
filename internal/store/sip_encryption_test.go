package store

import "testing"

func TestEncryptionMovesToTheConnections(t *testing.T) {
	ctx := t.Context()
	for on, want := range map[string]string{"true": "tls/0/1 tls/5071/1", "false": "udp/5062/0 tls/5071/0"} {
		_, raw, p := migratedTo(t, 348)
		for _, q := range []string{
			`INSERT INTO tel_accounts (id, provider, name, hook_id, created_at) VALUES ('a', 'sip', 'A', 'ha', 1), ('b', 'sip', 'B', 'hb', 1)`,
			`INSERT INTO call_trunks (account_id, host, port, transport, username, created_at) VALUES ('a', 'a.example.com', 5062, 'udp', 'x', 1), ('b', 'b.example.com', 5071, 'tls', 'x', 1)`,
			`INSERT INTO settings (key, value, updated_at) VALUES ('calls.encryption', '` + on + `', 1), ('calls.agentsCall', 'ask', 1), ('calls.voicemail', 'false', 1)`,
		} {
			if _, err := raw.ExecContext(ctx, q); err != nil {
				t.Fatal(q, err)
			}
		}
		if _, err := p.UpTo(ctx, 350); err != nil {
			t.Fatal(err)
		}
		var got string
		if err := raw.QueryRowContext(ctx, `SELECT group_concat(transport || '/' || port || '/' || srtp, ' ') FROM (SELECT * FROM call_trunks ORDER BY account_id)`).Scan(&got); err != nil || got != want {
			t.Errorf("with %s: %q %v, want %q", on, got, err, want)
		}
		if err := raw.QueryRowContext(ctx, `SELECT group_concat(key) FROM settings`).Scan(&got); err != nil || got != "calls.voicemail" {
			t.Errorf("settings left: %q %v", got, err)
		}
		if _, err := p.DownTo(ctx, 348); err != nil {
			t.Fatal(err)
		}
		_ = raw.Close()
	}
}
