package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"sync"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	"github.com/popcan-app/popcan/internal/store/db"
)

//go:embed migrations/*.sql
var migrations embed.FS

const firstMigration = 372

var (
	ErrOpen  = errors.New("store: cannot open database")
	ErrOlder = errors.New("it was made by an older Popcan, which this one cannot read; start with an empty data folder")
)

type Store struct {
	DB *sql.DB
	Q  *db.Queries

	path string

	flushing sync.Mutex
	// lost says that a flush failed: the disk may miss what the next one no longer tries to bring there.
	lost bool
	sync func(*os.File) error
}

// Flush brings everything committed so far to the disk. Without it the last seconds before a power cut may be missing.
func (s *Store) Flush() error {
	s.flushing.Lock()
	defer s.flushing.Unlock()
	if s.lost {
		if err := s.settle(); err != nil {
			return err
		}
	}
	f, err := os.Open(s.path + "-wal")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	sync := (*os.File).Sync
	if s.sync != nil {
		sync = s.sync
	}
	err = sync(f)
	s.lost = err != nil
	return errors.Join(err, f.Close())
}

// settle writes all of the log into the database itself, which is a new write of every page.
func (s *Store) settle() error {
	var busy, all, done int
	if err := s.DB.QueryRowContext(context.Background(), "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &all, &done); err != nil {
		return err
	}
	if busy != 0 {
		return errors.New("store: the database is in use and not on the disk")
	}
	s.lost = false
	return nil
}

func Open(ctx context.Context, path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=secure_delete(1)&_txlock=immediate"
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
	return &Store{DB: sqldb, Q: db.New(sqldb), path: path}, nil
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
	if err := Readable(ctx, sqldb); err != nil {
		return fmt.Errorf("%w: %w", ErrOpen, err)
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("%w: migrate: %s", ErrOpen, err.Error())
	}
	return nil
}

// Readable answers ErrOlder for a database from before the first migration of this server.
func Readable(ctx context.Context, sqldb *sql.DB) error {
	var known int
	if err := sqldb.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE name = 'goose_db_version'").Scan(&known); err != nil || known == 0 {
		return err
	}
	var used, first bool
	if err := sqldb.QueryRowContext(ctx, "SELECT coalesce(max(version_id > 0), 0), coalesce(max(version_id = ? AND is_applied), 0) FROM goose_db_version", firstMigration).Scan(&used, &first); err != nil {
		return err
	}
	if used && !first {
		return ErrOlder
	}
	return nil
}

// Newer says that a database knows migrations this server does not have.
func Newer(ctx context.Context, sqldb *sql.DB) bool {
	var last int64
	if err := sqldb.QueryRowContext(ctx, "SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied").Scan(&last); err != nil {
		return false
	}
	files, err := fs.ReadDir(migrationsFS(), ".")
	return err == nil && !slices.ContainsFunc(files, func(f fs.DirEntry) bool {
		v, err := goose.NumericComponent(f.Name())
		return err == nil && v >= last
	})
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
