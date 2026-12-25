package store

import (
	"testing"
)

func TestTokensThatExistKeepTheDeveloperMode(t *testing.T) {
	ctx := t.Context()
	path, raw, _ := migratedTo(t, 283)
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
