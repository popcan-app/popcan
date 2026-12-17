package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestAnEarlierConsentIsNotCarriedOver(t *testing.T) {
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
	if _, err := p.UpTo(ctx, 304); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO audit (at, actor, action, target, detail) VALUES (1, 'owner', 'extras-consent.microg.v1', 'phone', '200')`); err != nil {
		t.Fatal(err)
	}
	for extra, want := range map[string]string{"microg": "", "half": "install", "leaving": "remove"} {
		if _, err := raw.ExecContext(ctx, `INSERT INTO device_extras (device, extra, want, consent, error, updated_at) VALUES ('phone', ?, ?, 1, 'restart', 1)`, extra, want); err != nil {
			t.Fatal(err)
		}
	}
	_ = raw.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := s.Q.AgreementAcceptances(ctx)
	if err != nil || len(a) != 0 {
		t.Fatal(a, err)
	}
	c, err := s.Q.AgreementChoices(ctx)
	if err != nil || len(c) != 0 {
		t.Fatal(c, err)
	}
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM audit WHERE action = 'extras-consent.microg.v1'`).Scan(&n); err != nil || n != 1 {
		t.Fatal("the earlier consent stays on record:", n, err)
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name = 'device_extras'`).Scan(&n); err != nil || n != 0 {
		t.Fatal("device_extras", n, err)
	}
}
