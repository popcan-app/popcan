package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestOnlyEncryptedBackupsAndThoseOfThePhoneStayListed(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	p, err := goose.NewProvider(goose.DialectSQLite3, raw, migrationsFS(), goose.WithLogger(goose.NopLogger()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 336); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO backups (id, trigger, status, created_at, device, key_id) VALUES
		('plain', 'manual', 'done', 1, '', ''), ('sealed', 'manual', 'done', 2, '', 'k'), ('phone', 'before-update', 'done', 3, 'phone', ''), ('failed', 'manual', 'failed', 4, '', '')`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 337); err != nil {
		t.Fatal(err)
	}
	var left string
	if err := raw.QueryRowContext(ctx, "SELECT group_concat(id) FROM (SELECT id FROM backups ORDER BY created_at)").Scan(&left); err != nil || left != "sealed,phone,failed" {
		t.Fatalf("%q %v", left, err)
	}
	var tables int
	if err := raw.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE name = 'backup_key'").Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("%d %v", tables, err)
	}
	if _, err := p.DownTo(ctx, 336); err != nil {
		t.Fatal(err)
	}
}
