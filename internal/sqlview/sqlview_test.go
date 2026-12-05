package sqlview_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/sqlview"

	_ "modernc.org/sqlite"
)

func conn(t *testing.T, mode sqlview.Mode) *sql.Conn {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	c, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	for _, q := range []string{
		"CREATE TABLE items (id INTEGER PRIMARY KEY, title TEXT NOT NULL, pic BLOB)",
		"CREATE INDEX idx_title ON items(title)",
		"INSERT INTO items (title, pic) VALUES ('Milk', x'89504E470D0A1A0A0000000D49484452'), ('Bread', NULL)",
		"WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 1500) INSERT INTO items (title) SELECT 'row' || x FROM c",
	} {
		if _, err := c.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	if err := sqlview.Configure(c, func() sqlview.Mode { return mode }); err != nil {
		t.Fatal(err)
	}
	return c
}

func querier(c *sql.Conn, o sqlview.Options) sqlview.Querier {
	return func(ctx context.Context, q string, args []any) (sqlview.Result, error) {
		return sqlview.Query(ctx, c, q, args, o)
	}
}

func TestReadOnly(t *testing.T) {
	c := conn(t, sqlview.ModeRead)
	for _, q := range []string{
		"DELETE FROM items",
		"INSERT INTO items (title) VALUES ('x')",
		"DROP TABLE items",
		"ATTACH DATABASE 'other.db' AS o",
		"PRAGMA writable_schema = 1",
		"PRAGMA journal_mode = DELETE",
		"SELECT load_extension('x')",
		"BEGIN",
	} {
		if _, err := sqlview.Query(t.Context(), c, q, nil, sqlview.Options{}); !errors.Is(err, sqlview.ErrDenied) {
			t.Errorf("%s: %v", q, err)
		}
	}
	if err := sqlview.CheckSQL("VACUUM INTO 'x'", nil); !errors.Is(err, sqlview.ErrDenied) {
		t.Fatal(err)
	}
	for _, bad := range []string{"", strings.Repeat(" ", sqlview.MaxSQLBytes+1), "SELECT '\xff'"} {
		if err := sqlview.CheckSQL(bad, nil); !errors.Is(err, sqlview.ErrInvalid) {
			t.Fatal(err)
		}
	}
	if err := sqlview.CheckSQL("SELECT ?", []any{map[string]any{}}); !errors.Is(err, sqlview.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := sqlview.Query(t.Context(), c, "WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c) SELECT count(*) FROM c", nil, sqlview.Options{}); !errors.Is(err, sqlview.ErrTooLarge) {
		t.Fatal(err)
	}
}

func TestResultsAndSchema(t *testing.T) {
	c := conn(t, sqlview.ModeRead)
	ctx := t.Context()
	r, err := sqlview.Query(ctx, c, "SELECT * FROM items", nil, sqlview.Options{})
	if err != nil || !r.Truncated || len(r.Rows) != sqlview.MaxRows {
		t.Fatal(err, r.Truncated, len(r.Rows))
	}
	b, _ := json.Marshal(r.Rows[0])
	if string(b) != `[1,"Milk",{"$blob":16}]` {
		t.Fatal(string(b))
	}
	r, err = sqlview.Query(ctx, c, "SELECT pic FROM items WHERE id = 1", nil, sqlview.Options{BlobHead: 4})
	if err != nil {
		t.Fatal(err)
	}
	b, _ = json.Marshal(r.Rows[0])
	if string(b) != `[{"$blob":16,"$mime":"image/png","$head":"iVBORw=="}]` {
		t.Fatal(string(b))
	}
	tables, err := sqlview.Tables(ctx, querier(c, sqlview.Options{}))
	if err != nil || len(tables) != 1 || tables[0].Rows != 1502 || len(tables[0].Columns) != 3 || !tables[0].Columns[0].PK || !tables[0].Columns[1].NotNull || len(tables[0].Indexes) != 1 {
		t.Fatalf("%v %+v", err, tables)
	}
	rows, err := sqlview.Rows(ctx, querier(c, sqlview.Options{}), "items", 2, 1)
	if err != nil || len(rows.Rows) != 2 || rows.Rows[0][1] != "Bread" {
		t.Fatal(err, rows)
	}
	if _, err := sqlview.Rows(ctx, querier(c, sqlview.Options{}), `items"; DROP TABLE items; --`, 1, 0); !errors.Is(err, sqlview.ErrNotFound) {
		t.Fatal(err)
	}
	if sqlview.Quote(`a"b`) != `"a""b"` {
		t.Fatal("quote")
	}
}
