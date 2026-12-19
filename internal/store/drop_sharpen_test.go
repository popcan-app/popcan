package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestSharpenTablesGoAndAssetsStay(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "p.db")
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, raw, migrationsFS(), goose.WithLogger(goose.NopLogger()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 308); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO assets (id, mime, size, width, height, owner, created_at, last_used, upgrade, upgraded_from_width, upgraded_from_height, upgrade_matcher) VALUES ('a1', 'image/png', 10, 8, 6, 'agent:a', 1, 1, 'upgraded', 4, 3, 2), ('a2', 'image/png', 10, 4, 3, 'agent:a', 1, 1, '', 0, 0, 0)`,
		`INSERT INTO app_image_index (package, user_id, path, size, mtime, format, width, height, start) VALUES ('com.example.notes', 0, 'cache/a.0', 10, 1, 'png', 8, 6, 0)`,
		`INSERT INTO app_image_scans (package, user_id, listed_at, full_at) VALUES ('com.example.notes', 0, 1, 1)`,
	} {
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	if _, err := p.UpTo(ctx, 309); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := raw.QueryRowContext(ctx, `SELECT count(*) FROM assets WHERE (id = 'a1' AND width = 8) OR (id = 'a2' AND width = 4)`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("assets after the drop: %d %v", n, err)
	}
	if err := raw.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name IN ('app_image_index', 'app_image_scans')`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d sharpen tables left %v", n, err)
	}
	if err := raw.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('assets') WHERE name LIKE 'upgrade%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d upgrade columns left %v", n, err)
	}
	if _, err := p.DownTo(ctx, 308); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
}
