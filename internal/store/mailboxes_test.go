package store

import (
	"context"
	"testing"
)

func TestOldAnswersAboutMailboxesAndNotesAreKept(t *testing.T) {
	for setting, want := range map[string]string{"": "yes,yes", "a": "yes,no", "b, gone": "no,yes", "gone": "no,no"} {
		path, raw, _ := migratedTo(t, 365)
		ctx := context.Background()
		for _, q := range []string{
			`INSERT INTO mail_accounts (id, name, address, accent, created_at, updated_at) VALUES ('a', 'a', 'a@example.com', 'primary', 1, 1), ('b', 'b', 'b@example.com', 'primary', 2, 2)`,
			`INSERT INTO settings (key, value, updated_at) VALUES ('mail.agentMailboxes', '` + setting + `', 1)`,
			`INSERT INTO stash_entries (id, kind, name, slug, sealed, meta, by_kind, created_at, updated_at) VALUES ('n', 'variable', 'n', 'n', x'00', '{}', 'you', 1, 1),
			  ('c', 'card', 'c', 'c', x'00', '{"card":{"last":"0002","limit":"5","askFirst":true,"boundOnly":true}}', 'you', 1, 1)`,
		} {
			if _, err := raw.ExecContext(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		_ = raw.Close()
		s, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		var agents, kind, card string
		if err := s.DB.QueryRowContext(ctx, `SELECT (SELECT group_concat(agents) FROM (SELECT agents FROM mail_accounts ORDER BY id)), (SELECT kind FROM stash_entries WHERE id = 'n'),
			(SELECT meta FROM stash_entries WHERE id = 'c')`).Scan(&agents, &kind, &card); err != nil || agents != want || kind != "note" || card != `{"card":{"last":"0002"}}` {
			t.Errorf("%q: %q %q %q %v", setting, agents, kind, card, err)
		}
		_ = s.Close()
	}
}
