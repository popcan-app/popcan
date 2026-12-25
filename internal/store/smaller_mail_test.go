package store

import (
	"testing"
)

func TestOnlyMailOfRealMailboxesStays(t *testing.T) {
	ctx := t.Context()
	_, raw, p := migratedTo(t, 355)
	if _, err := p.UpTo(ctx, 357); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO settings (key, value, updated_at) VALUES ('mail.keep', '30', 1), ('mail.remoteImages', 'all', 1), ('mail.checkEvery', 'push', 1), ('mail.aliasDomains', 'alias.example', 1)`,
		`INSERT INTO mail_accounts (id, name, address, kind, hook_id, created_at, updated_at) VALUES ('real', 'R', 'r@example.com', 'imap', '', 1, 1), ('hook', 'H', 'h@example.com', 'webhook', 'x', 1, 1)`,
		`INSERT INTO mail_folders (account_id, folder, target) VALUES ('real', 'INBOX', 'inbox'), ('real', 'Spam', 'trash')`,
		`INSERT INTO mail_messages (id, account_id, folder, message_id, at, created_at) VALUES ('in', 'real', 'inbox', '1', 1, 1), ('kept', 'real', 'archive', '2', 1, 1), ('bin', 'real', 'trash', '3', 1, 1), ('sent', 'real', 'sent', '4', 1, 1), ('hooked', 'hook', 'inbox', '5', 1, 1)`,
	} {
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	if _, err := p.UpTo(ctx, 360); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]string{
		`SELECT group_concat(id) FROM (SELECT id FROM mail_messages ORDER BY id)`:                       "in,kept",
		`SELECT group_concat(id) FROM mail_accounts`:                                                    "real",
		`SELECT group_concat(folder || junk) FROM (SELECT * FROM mail_folders ORDER BY folder)`:         "INBOX0,Spam1",
		`SELECT group_concat(key) FROM (SELECT key FROM settings WHERE key LIKE 'mail.%' ORDER BY key)`: "mail.aliasDomains",
	} {
		var got string
		if err := raw.QueryRowContext(ctx, q).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %q, want %q, %v", q, got, want, err)
		}
	}
	if _, err := p.DownTo(ctx, 357); err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 360); err != nil {
		t.Fatal(err)
	}
}
