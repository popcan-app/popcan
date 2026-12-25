package store

import (
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/pressly/goose/v3"
)

func schemaOf(t *testing.T, raw *sql.DB) map[string]string {
	t.Helper()
	rows, err := raw.QueryContext(t.Context(), "SELECT type || ' ' || name, coalesce(sql, '') FROM sqlite_master WHERE name != 'goose_db_version'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, src string
		if err := rows.Scan(&name, &src); err != nil {
			t.Fatal(err)
		}
		out[name] = src
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMigrationsOfTwoBranchesComeInAnyOrder(t *testing.T) {
	ctx := t.Context()
	fresh, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	want := schemaOf(t, fresh.DB)
	_ = fresh.Close()
	_, ordered, _ := migratedTo(t, 299)
	branches := schemaOf(t, ordered)
	whole := func(t *testing.T, d *sql.DB) {
		t.Helper()
		var n int
		if err := d.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM rendered_views WHERE tree = '{"title":"O"}' AND signals = '') + (SELECT count(*) FROM skill_approvals WHERE declared = '') + (SELECT count(*) FROM backups WHERE contents = '[]') + (SELECT count(*) FROM tasks WHERE hook = '')`).Scan(&n); err != nil || n != 4 {
			t.Errorf("%d of 4 rows are whole: %v", n, err)
		}
	}
	for _, first := range [][]int64{nil, {293, 294, 295}, {297, 298, 299}, {298}, {295, 299}, {294, 297}} {
		t.Run(fmt.Sprint(first), func(t *testing.T) {
			path, raw, p := migratedTo(t, 292, goose.WithAllowOutofOrder(true))
			for _, q := range []string{
				`INSERT INTO rendered_views (skill, name, size, kind, item, tree, rendered_at) VALUES ('shop', 'orders', 's', 'widget', 'shop-orders', '{"title":"O"}', 5)`,
				`INSERT INTO skill_approvals (slug, name, tree_hash, approved_at) VALUES ('shop', 'sync', 'abc', 7)`,
				`INSERT INTO backups (id, trigger, status, created_at, device) VALUES ('bak_1', 'before-update', 'done', 3, 'phone')`,
				`INSERT INTO tasks (id, name, kind, created_at, updated_at) VALUES ('task_1', 'Digest', 'agent', 3, 3)`,
			} {
				if _, err := raw.ExecContext(ctx, q); err != nil {
					t.Fatal(q, err)
				}
			}
			for _, v := range first {
				if _, err := p.ApplyVersion(ctx, v, true); err != nil {
					t.Fatalf("%v: %v", first, err)
				}
			}
			// One order leaves its gap to Open. The others are compared where the branches meet: from the same schema and rows
			// the later migrations do the same.
			if !slices.Equal(first, []int64{297, 298, 299}) {
				if _, err := p.UpTo(ctx, 299); err != nil {
					t.Fatalf("%v: %v", first, err)
				}
				if got := schemaOf(t, raw); len(got) < 50 || !maps.Equal(got, branches) {
					t.Errorf("%v gives another schema", first)
				}
				whole(t, raw)
				return
			}
			_ = raw.Close()
			for range 2 {
				s, err := Open(ctx, path)
				if err != nil {
					t.Fatalf("%v: %v", first, err)
				}
				got := schemaOf(t, s.DB)
				if len(got) < 50 || !maps.Equal(got, want) {
					t.Errorf("%v gives another schema", first)
				}
				whole(t, s.DB)
				_ = s.Close()
			}
		})
	}
}
