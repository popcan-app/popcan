package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

const pendingFile = "PENDING"

func (s *Service) Restore(ctx context.Context, id string) (BackupRestore, error) {
	it, err := s.Get(ctx, id)
	if err != nil {
		return BackupRestore{}, err
	}
	if it.Status != "done" {
		return BackupRestore{}, ErrNotDone
	}
	devs, err := s.begin()
	if err != nil {
		return BackupRestore{}, err
	}
	defer s.end()
	f, err := os.Open(s.file(id))
	if err != nil {
		return BackupRestore{}, ErrNotFound
	}
	defer f.Close()
	if err := os.RemoveAll(s.staging()); err != nil {
		return BackupRestore{}, err
	}
	if err := os.MkdirAll(s.staging(), 0o700); err != nil {
		return BackupRestore{}, err
	}
	m, err := Extract(f, s.staging(), s.lim)
	if err != nil {
		_ = os.RemoveAll(s.staging())
		return BackupRestore{}, err
	}
	if m.ID != id {
		_ = os.RemoveAll(s.staging())
		return BackupRestore{}, ErrArchive
	}
	res := BackupRestore{ID: id, NeedsRestart: true}
	if len(m.Devices) > 0 {
		if devs == nil {
			res.DevicesSkipped = true
		} else if err := devs.Restore(ctx, m.Devices); err != nil {
			_ = os.RemoveAll(s.staging())
			return BackupRestore{}, err
		}
	}
	if err := os.WriteFile(filepath.Join(s.staging(), pendingFile), []byte(id), 0o600); err != nil {
		_ = os.RemoveAll(s.staging())
		return BackupRestore{}, err
	}
	return res, nil
}

func (s *Service) CancelRestore() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return ErrBusy
	}
	return os.RemoveAll(s.staging())
}

func ApplyPending(dataDir string) (string, error) {
	staging := filepath.Join(dataDir, "restore")
	b, err := os.ReadFile(filepath.Join(staging, pendingFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(staging, nameDB)); err != nil {
		return "", ErrArchive
	}
	prev := filepath.Join(dataDir, "restore.previous")
	if err := os.RemoveAll(prev); err != nil {
		return "", err
	}
	if err := os.MkdirAll(prev, 0o700); err != nil {
		return "", err
	}
	for _, name := range []string{nameDB, nameDB + "-wal", nameDB + "-shm", nameKey, dirSkills} {
		if err := moveIfExists(filepath.Join(dataDir, name), filepath.Join(prev, name)); err != nil {
			return "", err
		}
	}
	for _, name := range []string{nameDB, nameKey, dirSkills} {
		if err := moveIfExists(filepath.Join(staging, name), filepath.Join(dataDir, name)); err != nil {
			return "", err
		}
	}
	if err := os.RemoveAll(staging); err != nil {
		return "", err
	}
	return string(b), nil
}

func moveIfExists(from, to string) error {
	if _, err := os.Lstat(from); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return os.Rename(from, to)
}
