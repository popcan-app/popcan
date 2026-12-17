package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/popcan-app/popcan/internal/store/db"
)

func TestBlockedAppsBecomeNever(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "p.db")
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, raw, migrationsFS(), goose.WithLogger(goose.NopLogger()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 291); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO app_policies (device, package, agents_blocked, updated_at) VALUES ('phone', 'com.example.bank', 1, 1), ('phone', 'com.example.bank@10', 0, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 300); err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]string{"com.example.bank": "never", "com.example.bank@10": "allow"} {
		r, err := db.New(raw).AppPolicyGet(ctx, db.AppPolicyGetParams{Device: "phone", Package: target})
		if err != nil || r.OpenRule != want || r.SendRule != "" || r.PayRule != "" || r.DeleteRule != "" {
			t.Fatalf("%s: %+v %v", target, r, err)
		}
	}
	if _, err := p.DownTo(ctx, 291); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := raw.QueryRowContext(ctx, `SELECT agents_blocked FROM app_policies WHERE package = 'com.example.bank'`).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	_ = raw.Close()
}
