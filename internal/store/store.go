package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	"github.com/popcan-app/popcan/internal/store/db"
)

//go:embed migrations/*.sql
var migrations embed.FS

var ErrOpen = errors.New("store: cannot open database")

type Store struct {
	DB *sql.DB
	Q  *db.Queries
}

func Open(ctx context.Context, path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	if path == ":memory:" {
		dsn = "file::memory:?_pragma=foreign_keys(1)"
	}
	sqldb, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrOpen, err.Error())
	}
	if path == ":memory:" {
		sqldb.SetMaxOpenConns(1)
	}
	if err := Migrate(ctx, sqldb); err != nil {
		_ = sqldb.Close()
		return nil, err
	}
	return &Store{DB: sqldb, Q: db.New(sqldb)}, nil
}

func Migrate(ctx context.Context, sqldb *sql.DB) error {
	p, err := goose.NewProvider(goose.DialectSQLite3, sqldb, migrationsFS(), goose.WithLogger(goose.NopLogger()), goose.WithAllowOutofOrder(true))
	if err != nil {
		return fmt.Errorf("%w: migrations: %s", ErrOpen, err.Error())
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("%w: migrate: %s", ErrOpen, err.Error())
	}
	return nil
}

func (s *Store) Close() error { return s.DB.Close() }

func (s *Store) Tx(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(s.Q.WithTx(tx)); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func NopLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
