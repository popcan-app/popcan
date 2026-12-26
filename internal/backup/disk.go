package backup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/popcan-app/popcan/internal/fleet"
)

const (
	dirPrevious = "restore.previous"
	// previousKeep is how long the data from before a restore stays; the Stash key lies in it unencrypted.
	previousKeep = 7 * 24 * time.Hour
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
	var errs []error
	for _, name := range []string{dirPrevious, dirAside} {
		dir := filepath.Join(s.data, name)
		st, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil && s.now().Sub(st.ModTime()) >= keep {
			err = os.RemoveAll(dir)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Forget removes the data from before the last restore, for a reset of Popcan.
func (s *Service) Forget() error {
	var errs []error
	for _, name := range []string{dirPrevious, dirAside, lastFile, ownLastFile, filepath.Join(dirBackups, noteArriving)} {
		errs = append(errs, os.RemoveAll(filepath.Join(s.data, name)))
	}
	return errors.Join(errs...)
}
