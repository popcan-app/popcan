package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"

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
	// A new connection reads the whole schema, so more of them stay open than the two of database/sql.
	sqldb.SetMaxIdleConns(8)
	prepare := Migrate
	if path == ":memory:" {
		sqldb.SetMaxOpenConns(1)
		prepare = fill
	}
	if err := prepare(ctx, sqldb); err != nil {
		_ = sqldb.Close()
		return nil, err
	}
	return &Store{DB: sqldb, Q: db.New(sqldb)}, nil
}

type image interface {
	Serialize() ([]byte, error)
	Deserialize(buf []byte) error
}

func withImage(ctx context.Context, sqldb *sql.DB, f func(image) error) error {
	c, err := sqldb.Conn(ctx)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrOpen, err.Error())
	}
	defer func() { _ = c.Close() }()
	err = c.Raw(func(d any) error {
		i, ok := d.(image)
		if !ok {
			return errors.ErrUnsupported
		}
		return f(i)
	})
	if err != nil {
		return fmt.Errorf("%w: %s", ErrOpen, err.Error())
	}
	return nil
}

var migrated = sync.OnceValues(func() (b []byte, err error) {
	sqldb, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrOpen, err.Error())
	}
	defer func() { _ = sqldb.Close() }()
	sqldb.SetMaxOpenConns(1)
	ctx := context.Background()
	if err := Migrate(ctx, sqldb); err != nil {
		return nil, err
	}
	err = withImage(ctx, sqldb, func(i image) (err error) {
		b, err = i.Serialize()
		return err
	})
	return b, err
})

func Empty() ([]byte, error) {
	b, err := migrated()
	return slices.Clone(b), err
}

// fill copies a migrated empty database, which takes far less time than the migrations.
func fill(ctx context.Context, sqldb *sql.DB) error {
	b, err := migrated()
	if err != nil {
		return err
	}
	return withImage(ctx, sqldb, func(i image) error { return i.Deserialize(b) })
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
