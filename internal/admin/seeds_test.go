package admin

import (
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/changes"
)

// rowsOf is every row of every table by table, without the random seed and the times of the migrations.
func rowsOf(t *testing.T, d *sql.DB) map[string][]string {
	t.Helper()
	tables, err := (&Service{}).userTables(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, name := range append(tables, "sqlite_sequence") {
		rows, err := d.QueryContext(t.Context(), "SELECT * FROM "+quote(name))
		if err != nil {
			t.Fatal(err)
		}
		cols, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			vals := make([]any, len(cols))
			at := make([]any, len(cols))
			for i := range vals {
				at[i] = &vals[i]
			}
			if err := rows.Scan(at...); err != nil {
				t.Fatal(err)
			}
			if i := slices.Index(cols, "seed"); name == "schedule_seed" && i >= 0 {
				vals[i] = len(fmt.Sprint(vals[i]))
			}
			out[name] = append(out[name], fmt.Sprintf("%q", vals))
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		_ = rows.Close()
		slices.Sort(out[name])
	}
	return out
}

func TestAResetDatabaseEqualsANewOne(t *testing.T) {
	want := rowsOf(t, apitest.New(t).Store.DB)
	if len(want) < 2 {
		t.Fatalf("a new database starts with %v", slices.Sorted(maps.Keys(want)))
	}
	e, svc, _, _ := env(t)
	e.Owner()
	for _, st := range []string{
		"UPDATE play_checks SET checked_at = 5, fails = 2",
		"INSERT INTO audit (at, actor, action, target) VALUES (1, 'you', 'x', 'y')",
	} {
		if _, err := e.Store.DB.ExecContext(t.Context(), st); err != nil {
			t.Fatal(err)
		}
	}
	var before, after string
	seed := func(to *string) {
		if err := e.Store.DB.QueryRowContext(t.Context(), "SELECT seed FROM schedule_seed").Scan(to); err != nil {
			t.Fatal(err)
		}
	}
	seed(&before)
	if err := svc.Reset(t.Context(), ResetPhrase); err != nil {
		t.Fatal(err)
	}
	if got := rowsOf(t, e.Store.DB); !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("after a reset %v, new %v", got, want)
	}
	if _, err := e.Store.DB.ExecContext(t.Context(), "INSERT INTO collection_notes (collection, object, gone) VALUES ('contacts', 'a', 0)"); err != nil {
		t.Fatal(err)
	}
	if n, err := changes.State(t.Context(), e.Store.Q, changes.Contacts); err != nil || n != 1 {
		t.Errorf("changes are not counted after a reset: %d %v", n, err)
	}
	if seed(&after); after == before {
		t.Error("the seed of schedules is the old one")
	}
}
