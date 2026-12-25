package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/pressly/goose/v3"
)

// Versions that a test starts from, in order: one run of the migrations leaves a copy at each.
var startingPoints = []int64{265, 275, 276, 280, 283, 291, 292, 296, 299, 304, 308, 336, 348, 351, 355, 365}

var images = sync.OnceValues(func() (map[int64][]byte, error) {
	raw, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		return nil, err
	}
	defer func() { _ = raw.Close() }()
	raw.SetMaxOpenConns(1)
	ctx := context.Background()
	p, err := goose.NewProvider(goose.DialectSQLite3, raw, migrationsFS(), goose.WithLogger(goose.NopLogger()))
	if err != nil {
		return nil, err
	}
	out := map[int64][]byte{}
	for _, v := range startingPoints {
		if _, err := p.UpTo(ctx, v); err != nil {
			return nil, err
		}
		if err := withImage(ctx, raw, func(i image) (err error) {
			out[v], err = i.Serialize()
			return err
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
})

// migratedTo is a database file as a server of that version left it. SQLite's allocator has one lock, so these tests do not run side by side.
func migratedTo(t *testing.T, version int64, opts ...goose.ProviderOption) (path string, raw *sql.DB, p *goose.Provider) {
	t.Helper()
	all, err := images()
	if err != nil {
		t.Fatal(err)
	}
	b, ok := all[version]
	if !ok {
		t.Fatalf("version %d is not in startingPoints", version)
	}
	path = filepath.Join(t.TempDir(), "p.db")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if raw, err = sql.Open("sqlite", "file:"+path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	if p, err = goose.NewProvider(goose.DialectSQLite3, raw, migrationsFS(), append(opts, goose.WithLogger(goose.NopLogger()))...); err != nil {
		t.Fatal(err)
	}
	return path, raw, p
}
