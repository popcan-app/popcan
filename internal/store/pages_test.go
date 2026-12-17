package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestViewsThatExistStayWhenPagesCome(t *testing.T) {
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
	if _, err := p.UpTo(ctx, 296); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO rendered_views (skill, name, size, kind, item, tree, tables, data_version, code_version, rendered_at, error, error_at, tried) VALUES ('shop', 'orders', 's', 'widget', 'shop-orders', '{"title":"O"}', 't', 'd', 'c', 5, 'e', 6, 'x'), ('shop', 'cards', '', 'wallet', '', '[]', '', 'd', 'c', 7, '', 0, '')`,
		`INSERT INTO agentdata_policies (owner, owner_writes, owner_schema, others_read, updated_at) VALUES ('skill:shop', 1, 0, 1, 9)`,
	} {
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	_ = raw.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rows, err := s.Q.ListRenderedViews(ctx)
	if err != nil || len(rows) != 2 || rows[0].Kind != "wallet" || rows[0].RenderedAt != 7 {
		t.Fatalf("%+v %v", rows, err)
	}
	if r := rows[1]; r.Item != "shop-orders" || r.Tree != `{"title":"O"}` || r.Tables != "t" || r.DataVersion != "d" || r.CodeVersion != "c" || r.Error != "e" || r.ErrorAt != 6 || r.Tried != "x" || r.Signals != "" {
		t.Fatalf("%+v", r)
	}
	if pol, err := s.Q.GetAgentDataPolicy(ctx, "skill:shop"); err != nil || pol.OwnerWrites != 1 || pol.UpdatedAt != 9 {
		t.Fatalf("%+v %v", pol, err)
	}
}
