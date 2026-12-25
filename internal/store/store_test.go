package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/popcan-app/popcan/internal/store/db"
)

func TestOpenMigratesAndReopens(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "p.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Q.PutSetting(ctx, db.PutSettingParams{Key: "k", Value: "v", UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	v, err := s.Q.GetSetting(ctx, "k")
	if err != nil || v != "v" {
		t.Fatalf("v=%q err=%v", v, err)
	}
}

func TestMemory(t *testing.T) {
	s, err := Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Q.GetSetting(context.Background(), "a"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

func versions(t *testing.T, path string, rows ...int) {
	t.Helper()
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.ExecContext(t.Context(), "DELETE FROM goose_db_version"); err != nil {
		t.Fatal(err)
	}
	for _, v := range rows {
		if _, err := raw.ExecContext(t.Context(), "INSERT INTO goose_db_version (version_id, is_applied) VALUES (?, 1)", v); err != nil {
			t.Fatal(err)
		}
	}
}

func TestADatabaseOfAnOlderPopcanIsRefusedAsItIs(t *testing.T) {
	for _, last := range []int{1, firstMigration - 1, firstMigration + 1} {
		path := emptyFile(t)
		versions(t, path, 0, 1, last)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if s, err := Open(t.Context(), path); !errors.Is(err, ErrOpen) || !errors.Is(err, ErrOlder) || s != nil {
			t.Fatalf("version %d: %v", last, err)
		}
		raw, err := sql.Open("sqlite", "file:"+path)
		if err != nil {
			t.Fatal(err)
		}
		var n int
		if err := raw.QueryRowContext(t.Context(), "SELECT count(*) FROM goose_db_version").Scan(&n); err != nil || n != 3 {
			t.Fatalf("version %d: %d versions, %v", last, n, err)
		}
		_ = raw.Close()
		if after, err := os.ReadFile(path); err != nil || len(after) != len(before) {
			t.Fatalf("version %d: the file changed, %v", last, err)
		}
	}
}

func TestADatabaseWithAllEarlierMigrationsOpens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.db")
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, raw, migrationsFS(), goose.WithLogger(goose.NopLogger()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(t.Context(), firstMigration); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	versions(t, path, 0, 1, firstMigration-2, firstMigration)
	for range 2 {
		s, err := Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		_ = s.Close()
	}
}

func TestTheFirstMigrationIsTheOneThatIsAskedFor(t *testing.T) {
	names, err := fs.Glob(migrationsFS(), "*.sql")
	if err != nil || len(names) == 0 || !strings.HasPrefix(names[0], fmt.Sprintf("%05d_", firstMigration)) {
		t.Fatal(names, err)
	}
}

func emptyFile(t testing.TB) string {
	t.Helper()
	b, err := Empty()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "p.db")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestConcurrentReadThenWriteTransactions(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, emptyFile(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const n = 16
	errs := make(chan error, n)
	for i := range n {
		go func() {
			errs <- s.Tx(ctx, func(q *db.Queries) error {
				if _, err := q.GetSetting(ctx, "k"); err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				return q.PutSetting(ctx, db.PutSettingParams{Key: "k", Value: strconv.Itoa(i), UpdatedAt: int64(i)})
			})
		}()
	}
	for range n {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}

func schema(t *testing.T, d *sql.DB) []string {
	t.Helper()
	rows, err := d.QueryContext(context.Background(), "SELECT type || ' ' || name || ' ' || coalesce(sql, '') FROM sqlite_master ORDER BY type, name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMemoryIsACopyOfAMigratedDatabase(t *testing.T) {
	ctx := context.Background()
	file, err := Open(ctx, filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	a, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	want := schema(t, file.DB)
	if got := schema(t, a.DB); len(want) == 0 || !slices.Equal(got, want) {
		t.Fatalf("the copy has %d objects, the file %d", len(got), len(want))
	}
	if err := a.Q.PutSetting(ctx, db.PutSettingParams{Key: "only-a", Value: "v", UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Q.GetSetting(ctx, "only-a"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("a row of one copy is in the other: %v", err)
	}
	var keys int
	if err := a.DB.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&keys); err != nil || keys != 1 {
		t.Fatalf("foreign_keys=%d err=%v", keys, err)
	}
	if err := Migrate(ctx, a.DB); err != nil {
		t.Fatal(err)
	}
}

func TestConnectionsStayOpen(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, emptyFile(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var held []*sql.Conn
	for range 6 {
		c, err := s.DB.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	for _, c := range held {
		_ = c.Close()
	}
	if n := s.DB.Stats().Idle; n != len(held) {
		t.Fatalf("%d of %d connections stayed open", n, len(held))
	}
}
