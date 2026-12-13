package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestSkillsTakeTheirAppsName(t *testing.T) {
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
	if _, err := p.UpTo(ctx, 275); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO skills (slug, tree_hash, commit_hash, meta, updated_at) VALUES
		  ('iki', 't1', 'c1', '{"name":"IKI","app":"lt.iki.app"}', 10),
		  ('iki-old', 't2', 'c2', '{"name":"IKI old","app":"lt.iki.app"}', 5),
		  ('greenleaf', 't3', 'c3', '{"name":"Greenleaf","needs":["apps:com.greenleaf.example"]}', 10),
		  ('weather', 't4', 'c4', '{"name":"Weather"}', 10),
		  ('two', 't5', 'c5', '{"name":"Two","needs":["apps:a.one","apps:b.two"]}', 10)`,
		`INSERT INTO skill_functions (slug, name, spec) VALUES ('iki', 'refresh', '{"needs":["net"]}'), ('greenleaf', 'promos', '{"needs":["apps:com.greenleaf.example"]}')`,
		`INSERT INTO skill_approvals (slug, name, tree_hash, needs, hosts, approved_at) VALUES ('iki', 'refresh', 't1', '[]', '[]', 1)`,
		`INSERT INTO runs (id, ref, skill, function, caller, caller_kind, status, queued_at) VALUES ('r1', 'iki#refresh', 'iki', 'refresh', 'owner', 'owner', 'ok', 1)`,
		`INSERT INTO tasks (id, name, kind, ref, created_at, updated_at) VALUES ('t1', 'Refresh', 'script', 'iki#refresh', 1, 1)`,
		`INSERT INTO wallet_items (id, kind, title, by_kind, ext_owner, actions, created_at, updated_at) VALUES ('w1', 'card', 'IKI', 'agent', 'skill:iki', '{"refresh":"iki#refresh","x":"iki-old#x"}', 1, 1)`,
		`INSERT INTO widgets (id, owner, title, blocks, created_at, updated_at) VALUES ('g1', 'skill:iki', 'IKI', '[{"type":"button","run":"iki#refresh"}]', 1, 1)`,
	} {
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	_ = raw.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var slugs []string
	rows, _ := s.DB.QueryContext(ctx, `SELECT slug FROM skills ORDER BY slug`)
	for rows.Next() {
		var x string
		_ = rows.Scan(&x)
		slugs = append(slugs, x)
	}
	_ = rows.Close()
	if strings.Join(slugs, " ") != "com-greenleaf-example iki-old lt-iki-app two weather" {
		t.Fatalf("%v", slugs)
	}
	renames, err := s.Q.ListSkillRenames(ctx)
	if err != nil || len(renames) != 3 {
		t.Fatal(renames, err)
	}
	for _, r := range renames {
		want := map[string]string{"greenleaf": "planned", "iki": "planned", "iki-old": "duplicate"}[r.Old]
		if r.State != want {
			t.Errorf("%s: %s", r.Old, r.State)
		}
	}
	apps, _ := s.Q.ListSkillApps(ctx)
	if len(apps) != 2 || apps[0].Slug != "com-greenleaf-example" || apps[1].Package != "lt.iki.app" {
		t.Fatalf("%+v", apps)
	}
	for _, q := range []string{
		`SELECT count(*) FROM skill_functions WHERE slug = 'lt-iki-app'`,
		`SELECT count(*) FROM skill_approvals WHERE slug = 'lt-iki-app'`,
		`SELECT count(*) FROM runs WHERE skill = 'lt-iki-app' AND ref = 'lt-iki-app#refresh'`,
		`SELECT count(*) FROM tasks WHERE ref = 'lt-iki-app#refresh'`,
		`SELECT count(*) FROM wallet_items WHERE ext_owner = 'skill:lt-iki-app' AND actions = '{"refresh":"lt-iki-app#refresh","x":"iki-old#x"}'`,
		`SELECT count(*) FROM widgets WHERE owner = 'skill:lt-iki-app' AND blocks LIKE '%"lt-iki-app#refresh"%'`,
	} {
		var n int
		if err := s.DB.QueryRowContext(ctx, q).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: %d %v", q, n, err)
		}
	}
}
