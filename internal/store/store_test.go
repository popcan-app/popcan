package store

import (
	"context"
	"database/sql"
	"errors"
	"maps"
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
	for k, want := range map[string]string{"agent.blockRisky": "true", "approvals.auto": "false"} {
		if v, err := s.Q.GetSetting(ctx, k); err != nil || v != want {
			t.Fatalf("%s=%q err=%v", k, v, err)
		}
	}
}

func TestChoicesAboutAskingSurviveAutoApprove(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct{ before, after map[string]string }{
		"untouched":             {nil, map[string]string{}},
		"never":                 {map[string]string{"agent.askRisky": "never"}, map[string]string{}},
		"review off":            {map[string]string{"agent.reviewDrafts": "false"}, map[string]string{}},
		"inbox":                 {map[string]string{"agent.askRisky": "inbox"}, map[string]string{"approvals.auto": "false"}},
		"push":                  {map[string]string{"agent.askRisky": "push"}, map[string]string{"approvals.auto": "false"}},
		"block":                 {map[string]string{"agent.askRisky": "block"}, map[string]string{"approvals.auto": "false", "agent.blockRisky": "true"}},
		"review":                {map[string]string{"agent.reviewDrafts": "true", "agent.askRisky": "never"}, map[string]string{"approvals.auto": "false"}},
		"both":                  {map[string]string{"agent.reviewDrafts": "true", "agent.askRisky": "inbox"}, map[string]string{"approvals.auto": "false"}},
		"mail asks":             {map[string]string{"mail.agentSend": "ask"}, map[string]string{"mail.agentSend": "ask"}},
		"another setting stays": {map[string]string{"agent.rules": "x"}, map[string]string{"agent.rules": "x"}},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "p.db")
			raw, err := sql.Open("sqlite", "file:"+path)
			if err != nil {
				t.Fatal(err)
			}
			p, err := goose.NewProvider(goose.DialectSQLite3, raw, migrationsFS(), goose.WithLogger(goose.NopLogger()))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.UpTo(ctx, 280); err != nil {
				t.Fatal(err)
			}
			for k, v := range tc.before {
				if _, err := raw.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES (?, ?, 1)`, k, v); err != nil {
					t.Fatal(err)
				}
			}
			_ = raw.Close()
			s, err := Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			rows, err := s.Q.ListSettings(ctx)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]string{}
			for _, r := range rows {
				got[r.Key] = r.Value
			}
			if !maps.Equal(got, tc.after) {
				t.Fatal(got)
			}
		})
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
