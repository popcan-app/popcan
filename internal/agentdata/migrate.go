package agentdata

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modernc.org/sqlite"

	"github.com/popcan-app/popcan/internal/sqlview"
)

const (
	MaxMigrations  = 200
	MigrateTimeout = 60 * time.Second

	copySuffix    = ".copy"
	restoreSuffix = ".restore"
)

// Sides are the files that stand next to a database and belong to it: another database in its place must not meet them.
var Sides = []string{"-wal", "-shm", "-journal", copySuffix, restoreSuffix}

// CheckMigrations says what is wrong with a list of migrations before any of them runs.
func CheckMigrations(migrations []string) error {
	if len(migrations) == 0 || len(migrations) > MaxMigrations {
		return fmt.Errorf("%w: a database has 1 to %d migrations, got %d", ErrInvalid, MaxMigrations, len(migrations))
	}
	for i, m := range migrations {
		if strings.TrimSpace(m) == "" {
			return fmt.Errorf("%w: migration %d is empty", ErrInvalid, i+1)
		}
		if err := sqlview.CheckSQL(m, nil); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}
	return nil
}

type Migrated struct {
	From int `json:"from"`
	To   int `json:"to"`
}

// Migrate brings a file to the version the list of migrations has: the missing ones run in one transaction that also
// sets user_version. A copy made before is put back when the file is not what it was after a failure. A file that is
// newer than the list is left alone.
func (s *Store) Migrate(ctx context.Context, o Owner, file string, migrations []string) (Migrated, error) {
	if err := CheckMigrations(migrations); err != nil {
		return Migrated{}, err
	}
	c, err := s.conn(ctx, o, file, true)
	if err != nil {
		return Migrated{}, err
	}
	defer s.release(c)
	ctx, cancel := context.WithTimeout(ctx, MigrateTimeout)
	defer cancel()
	c.mu.Lock()
	defer c.mu.Unlock()
	v, err := c.number(ctx, "PRAGMA user_version")
	if err != nil {
		return Migrated{}, sqlview.MapErr(err)
	}
	from := int(v)
	if from < 0 {
		return Migrated{}, fmt.Errorf("%w: the database has version %d, which no migration made", ErrInvalid, from)
	}
	if from >= len(migrations) {
		return Migrated{From: from, To: from}, nil
	}
	mode, err := s.allowed(ctx, o, ModeWrite)
	if err != nil {
		return Migrated{}, err
	}
	if mode != ModeWrite {
		return Migrated{}, fmt.Errorf("%w: migration %d has to change the tables and the owner switched that off for this data", ErrDenied, from+1)
	}
	if used, _ := s.Size(o); used > MaxOwnerBytes {
		return Migrated{}, fmt.Errorf("%w: storage", ErrTooLarge)
	}
	if err := c.copyAside(ctx); err != nil {
		return Migrated{}, err
	}
	wrote, err := c.writeLocked(ctx, ModeWrite, func(ctx context.Context, w *sql.Conn) error {
		for i := from; i < len(migrations); i++ {
			if _, err := w.ExecContext(ctx, migrations[i]); err != nil {
				return fmt.Errorf("migration %d: %w", i+1, sqlview.MapErr(err))
			}
		}
		if err := c.control(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migrations))); err != nil {
			return sqlview.MapErr(err)
		}
		return c.sound(ctx, int64(len(migrations)))
	})
	if err != nil {
		after := context.WithoutCancel(ctx)
		if c.sound(after, v) != nil {
			if rerr := c.restore(after); rerr != nil {
				return Migrated{}, errors.Join(err, rerr)
			}
		}
		_ = os.Remove(c.path + copySuffix)
		return Migrated{}, err
	}
	_ = os.Remove(c.path + copySuffix)
	// The file list reads the version from the header of the file.
	_ = c.control(ctx, "PRAGMA wal_checkpoint(PASSIVE)")
	s.told(o, wrote, nil)
	return Migrated{From: from, To: len(migrations)}, nil
}

// sound is nil when the file has the version and passes SQLite's own check.
func (c *conn) sound(ctx context.Context, version int64) error {
	m := c.mode.Swap(int32(modeCopy))
	defer c.mode.Store(m)
	var got int64
	if err := c.c.QueryRowContext(ctx, "PRAGMA user_version").Scan(&got); err != nil {
		return sqlview.MapErr(err)
	}
	var ok string
	if err := c.c.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&ok); err != nil {
		return sqlview.MapErr(err)
	}
	if got != version || ok != "ok" {
		return fmt.Errorf("%w: the database did not pass the check after the migration", ErrFailed)
	}
	return nil
}

// copyAside copies the file page by page next to itself.
func (c *conn) copyAside(ctx context.Context) error {
	dst := c.path + copySuffix
	for _, p := range []string{dst, dst + "-wal", dst + "-shm", dst + "-journal"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return ErrFailed
		}
	}
	m := c.mode.Swap(int32(modeCopy))
	defer c.mode.Store(m)
	err := c.c.Raw(func(dc any) error {
		b, ok := dc.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		})
		if !ok {
			return ErrFailed
		}
		bk, err := b.NewBackup("file:" + dst)
		if err != nil {
			return err
		}
		for more := true; more; {
			if err := ctx.Err(); err != nil {
				_ = bk.Finish()
				return err
			}
			if more, err = bk.Step(1024); err != nil {
				_ = bk.Finish()
				return err
			}
		}
		return bk.Finish()
	})
	if err != nil {
		_ = os.Remove(dst)
		return sqlview.MapErr(err)
	}
	return nil
}

// restore puts the copy back. It needs mu and leaves the writer open. The copy gets its new name first, so a
// stop in the middle is finished when the file is opened next.
func (c *conn) restore(ctx context.Context) error {
	if err := os.Rename(c.path+copySuffix, c.path+restoreSuffix); err != nil {
		return ErrFailed
	}
	defer c.drain()()
	_ = c.closeWriter()
	if err := finishRestore(c.path); err != nil {
		return ErrFailed
	}
	return c.openWriter(ctx)
}

func finishRestore(path string) error {
	src := path + restoreSuffix
	if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return os.Rename(src, path)
}

// Behind says whether migrations of the list have not run on a file. A file that does not exist is behind.
func (s *Store) Behind(ctx context.Context, o Owner, file string, migrations []string) (bool, error) {
	if err := CheckMigrations(migrations); err != nil {
		return false, err
	}
	c, err := s.conn(ctx, o, file, false)
	if errors.Is(err, ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	defer s.release(c)
	c.mu.Lock()
	defer c.mu.Unlock()
	v, err := c.number(ctx, "PRAGMA user_version")
	if err != nil {
		return false, sqlview.MapErr(err)
	}
	return int(v) < len(migrations), nil
}

// Scratch is a store of its own with a copy of one file. The caller ends it with Discard.
func (s *Store) Scratch(ctx context.Context, o Owner, file string) (*Store, error) {
	base := filepath.Join(s.dir, ".incoming")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return nil, ErrFailed
	}
	dir, err := os.MkdirTemp(base, "draft-")
	if err != nil {
		return nil, ErrFailed
	}
	out := New(dir, s.now)
	dst := out.path(o, file)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		_ = out.Discard()
		return nil, ErrFailed
	}
	if err := s.copyOut(ctx, o, file, dst); err != nil && !errors.Is(err, ErrNotFound) {
		_ = out.Discard()
		return nil, err
	}
	return out, nil
}

// Discard closes a scratch store and deletes its files.
func (s *Store) Discard() error { return errors.Join(s.Close(), os.RemoveAll(s.dir)) }
