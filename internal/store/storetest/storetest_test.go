package storetest

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/store"
)

func dump(t *testing.T, path string) (schema []string, versions int) {
	t.Helper()
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	rows, err := st.DB.QueryContext(t.Context(), "select type || ' ' || name || ' ' || coalesce(sql, '') from sqlite_schema order by 1")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		schema = append(schema, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if err := st.DB.QueryRowContext(t.Context(), "select count(*) from goose_db_version").Scan(&versions); err != nil {
		t.Fatal(err)
	}
	var mode string
	if err := st.DB.QueryRowContext(t.Context(), "pragma journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal mode %q %v", mode, err)
	}
	return schema, versions
}

func TestTheFileEqualsAMigratedOne(t *testing.T) {
	want, n := dump(t, filepath.Join(t.TempDir(), "popcan.db"))
	for range 2 {
		got, m := dump(t, File(t))
		if len(got) == 0 || !slices.Equal(got, want) || m != n {
			t.Fatalf("%d objects and %d versions, want %d and %d", len(got), m, len(want), n)
		}
	}
}
