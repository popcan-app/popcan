package backup

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ids"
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

// room is what is free and about what a backup of the server needs: a copy of the database first, then an archive as
// large as the last one. Both are 0 when the disk does not tell.
func (s *Service) room(ctx context.Context) (free, need int64) {
	if s.free == nil {
		return 0, 0
	}
	free, err := s.free()
	if err != nil {
		return 0, 0
	}
	st, err := os.Stat(filepath.Join(s.data, nameDB))
	if err != nil {
		return free, 0
	}
	last, err := s.q.BackupLastSize(ctx, int64(OfServer))
	if err != nil || last == 0 {
		last = st.Size()
	}
	return free, st.Size() + last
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

// sweep removes what a backup or a restore that was cut off left behind. It runs before either can start.
func (s *Service) sweep() {
	if _, err := os.Lstat(filepath.Join(s.staging(), pendingFile)); errors.Is(err, os.ErrNotExist) {
		_ = os.RemoveAll(s.staging())
	}
	files, err := os.ReadDir(s.dir())
	if err != nil {
		return
	}
	for _, f := range files {
		for _, suffix := range []string{".db.part", ".tar.gz.part", ".work"} {
			if id, ok := strings.CutSuffix(f.Name(), suffix); ok && ids.Valid(id, idPrefix) {
				_ = os.RemoveAll(filepath.Join(s.dir(), f.Name()))
			}
		}
	}
}

func (s *Service) dropPrevious(keep time.Duration) error {
	dir := filepath.Join(s.data, dirPrevious)
	st, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if s.now().Sub(st.ModTime()) < keep {
		return nil
	}
	return os.RemoveAll(dir)
}

// Forget removes the data from before the last restore, for a reset of Popcan.
func (s *Service) Forget() error {
	return errors.Join(os.RemoveAll(filepath.Join(s.data, dirPrevious)), os.RemoveAll(filepath.Join(s.data, lastFile)))
}
