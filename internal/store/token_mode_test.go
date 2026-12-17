package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestTokensThatExistKeepTheDeveloperMode(t *testing.T) {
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
	if _, err := p.UpTo(ctx, 283); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO api_tokens (id, name, token_hash, scopes, created_at) VALUES ('tok_a', 'Claude', 'h', '["*"]', 1)`); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	tok, err := s.Q.GetAPIToken(ctx, "tok_a")
	if err != nil || tok.Mode != "dev" || tok.ChatRights != "token" {
		t.Fatalf("%+v %v", tok, err)
	}
}
