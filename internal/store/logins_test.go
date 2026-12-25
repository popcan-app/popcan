package store

import "testing"

func TestReadersBecomeOneChoice(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	_, raw, p := migratedTo(t, 351)
	for id, meta := range map[string]string{
		"new":     `{}`,
		"default": `{"readers":{"skills":"bound","agents":"ask","mcp":"never"}}`,
		"closed":  `{"readers":{"skills":"never","agents":"never","mcp":"never"}}`,
		"open":    `{"readers":{"skills":"always","agents":"always","mcp":"always"}}`,
		"half":    `{"readers":{"skills":"always","agents":"always","mcp":"never"}}`,
		"mail":    `{"readers":{"skills":"bound","agents":"ask","mcp":"never"}}`,
		"vpn":     `{}`,
	} {
		if _, err := raw.ExecContext(ctx, `INSERT INTO stash_entries (id, kind, name, slug, sealed, meta, by_kind, created_at, updated_at) VALUES (?, 'password', ?, ?, x'', ?, 'you', 1, 1)`, id, id, id, meta); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`INSERT INTO webhooks (id, name, host, events, enabled, secret_id, created_at) VALUES ('w', 'w', 'h', '[]', 1, 'mail', 1)`,
		`INSERT INTO vpn_exits (id, name, kind, config, created_at) VALUES ('v', 'v', 'openvpn', '{"secret":"vpn"}', 1), ('x', 'x', 'wireguard', 'not json', 1)`,
	} {
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.UpTo(ctx, 354); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"new": "ask 0", "default": "ask 0", "closed": "me 0", "open": "all 0", "half": "ask 0", "mail": "me 1", "vpn": "me 1"} {
		var got string
		if err := raw.QueryRowContext(ctx, `SELECT access || ' ' || own FROM stash_entries WHERE id = ? AND json_extract(meta, '$.readers') IS NULL`, id).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %q, want %q (%v)", id, got, want, err)
		}
	}
}
