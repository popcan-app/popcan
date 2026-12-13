package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/popcan-app/popcan/internal/store/db"
)

func TestOpenMigratesAndReopens(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "p.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Q.PutSetting(ctx, db.PutSettingParams{Key: "k", Value: "v", UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	v, err := s.Q.GetSetting(ctx, "k")
	if err != nil || v != "v" {
		t.Fatalf("v=%q err=%v", v, err)
	}
}

func TestMemory(t *testing.T) {
	s, err := Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Q.ListSettings(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestBlockingRiskyStepsSurvivesTheNewNever(t *testing.T) {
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
	if _, err := p.UpTo(ctx, 265); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES ('agent.askRisky', 'never', 1)`); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, err := s.Q.GetSetting(ctx, "agent.askRisky"); err != nil || v != "block" {
		t.Fatalf("v=%q err=%v", v, err)
	}
}

func TestConcurrentReadThenWriteTransactions(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const n = 16
	errs := make(chan error, n)
	for i := range n {
		go func() {
			errs <- s.Tx(ctx, func(q *db.Queries) error {
				if _, err := q.GetSetting(ctx, "k"); err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				return q.PutSetting(ctx, db.PutSettingParams{Key: "k", Value: strconv.Itoa(i), UpdatedAt: int64(i)})
			})
		}()
	}
	for range n {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}
