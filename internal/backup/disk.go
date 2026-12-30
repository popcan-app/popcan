package backup

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	dirPrevious = "restore.previous"
	// previousKeep is how long the files from before a restore stay.
	previousKeep = 7 * 24 * time.Hour
	// readableKeep is how long the database and the Stash key from before a restore stay when no backup has them.
	readableKeep = 24 * time.Hour
	// copyCovers is how old a backup may be at the restart to stand for what was there.
	copyCovers = time.Hour
)

var errNoRoom = errors.New("backup: not enough room on the disk")

func noRoom(err error) bool {
	var full *sqlite.Error
	return errors.Is(err, errNoRoom) || errors.Is(err, fleet.ErrNoSpace) || errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) ||
		errors.As(err, &full) && full.Code()&0xff == sqlite3.SQLITE_FULL
}

// erased says that the backup or the place some work was about went meanwhile, as "Erase everything" takes them.
func erased(err error) bool {
	e, ok := errors.AsType[*sqlite.Error](err)
	return ok && e.Code() == sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY
}

func (s *Service) freeBytes() int64 {
	if s.free == nil {
		return 0
	}
	n, err := s.free()
	if err != nil {
		return 0
	}
	return n
}

// syncPath waits until a file, or the names in a folder, are on the disk.
func syncPath(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func syncTree(dir string, sync func(string) error) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Type().IsRegular() {
			return sync(p)
		}
		return nil
	})
}

// pending says that a restore waits for the next start. The file appears whole and only after what it speaks of.
func (s *Service) pending(id string) error {
	file := filepath.Join(s.staging(), pendingFile)
	if err := os.WriteFile(file+".new", []byte(id), 0o600); err != nil {
		return err
	}
	if err := s.sync(file + ".new"); err != nil {
		return err
	}
	return errors.Join(s.rename(file+".new", file), s.sync(s.staging()), s.sync(s.data))
}

// sweep removes a staging that was never finished. The engine does not write there, so nothing has to end first.
func (s *Service) sweep() {
	if _, err := os.Lstat(filepath.Join(s.staging(), pendingFile)); errors.Is(err, os.ErrNotExist) {
		_ = os.RemoveAll(s.staging())
	}
}

func (s *Service) dropPrevious(keep time.Duration) error {
	dir := filepath.Join(s.data, dirPrevious)
	// What was put aside is still a backup, and holds a Stash key.
	errs := []error{os.RemoveAll(filepath.Join(s.data, dirAside))}
	st, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return errors.Join(errs...)
	}
	if err == nil && s.now().Sub(st.ModTime()) >= keep {
		err = os.RemoveAll(dir)
	}
	return errors.Join(append(errs, err)...)
}

var readableNames = []string{nameKey, nameDB, nameDB + "-wal", nameDB + "-shm"}

// readableUntil is when the database and the Stash key from before the last restore go, zero when they are not there.
// They go at once when a backup has them, or when the server was empty.
func (p *Popcan) readableUntil(ctx context.Context) time.Time {
	dir := p.at(dirPrevious)
	st, err := os.Lstat(dir)
	if err != nil || !slices.ContainsFunc(readableNames, func(name string) bool {
		_, err := os.Lstat(filepath.Join(dir, name))
		return err == nil
	}) {
		return time.Time{}
	}
	at := st.ModTime()
	p.mu.Lock()
	last := p.last
	p.mu.Unlock()
	if last == nil || last.Open || last.NeedsRestart || last.Error != "" || last.CopySkipped != "" {
		return at.Add(readableKeep)
	}
	if last.Copy == "" {
		return at
	}
	it, err := p.q.BackupItemGet(ctx, last.Copy)
	if err != nil || it.Status != itemDone || at.Sub(time.UnixMilli(it.CreatedAt)) > copyCovers {
		return at.Add(readableKeep)
	}
	if whole, _, err := p.lies(ctx, []db.BackupItem{it}); err != nil || !whole[it.ID] {
		return at.Add(readableKeep)
	}
	return at
}

// dropReadable removes the database and the Stash key from before a restore once nothing needs them.
func (p *Popcan) dropReadable(ctx context.Context) error {
	until := p.readableUntil(ctx)
	if until.IsZero() || p.s.now().Before(until) {
		return nil
	}
	for _, name := range []string{keptApps, keptRows} {
		if _, err := os.Lstat(p.at(name)); !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	dir := p.at(dirPrevious)
	st, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	for _, name := range readableNames {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	// The week of what stays goes on from the restore.
	return errors.Join(p.s.sync(dir), os.Chtimes(dir, st.ModTime(), st.ModTime()))
}

// Forget removes the data from before the last restore, for a reset of Popcan.
func (s *Service) Forget() error {
	var errs []error
	for _, name := range []string{dirPrevious, dirAside, lastFile, ownLastFile, filepath.Join(dirBackups, noteArriving), filepath.Join(dirBackups, lateFile)} {
		errs = append(errs, os.RemoveAll(filepath.Join(s.data, name)))
	}
	return errors.Join(errs...)
}
