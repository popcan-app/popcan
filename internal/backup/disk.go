package backup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
)

const (
	dirPrevious = "restore.previous"
	// previousKeep is how long the data from before a restore stays; the Stash key lies in it unencrypted.
	previousKeep = 7 * 24 * time.Hour
)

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
func (s *Service) Forget() error { return os.RemoveAll(filepath.Join(s.data, dirPrevious)) }
