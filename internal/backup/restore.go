package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/popcan-app/popcan/internal/fleet"
)

const (
	pendingFile = "PENDING"
	dirCalls    = "calls"
)

type RestoreRequest struct {
	PhoneOnly   bool   `json:"phoneOnly,omitempty" doc:"Restore only the phone snapshot from the backup"`
	RecoveryKey string `json:"recoveryKey,omitempty" maxLength:"256" doc:"Needed to restore an encrypted backup"`
}

type plan struct {
	it        BackupItem
	phoneOnly bool
	snaps     []BackupDeviceSnapshot
	priv      []byte
}

func (s *Service) plan(ctx context.Context, id string, req RestoreRequest) (plan, error) {
	it, err := s.Get(ctx, id)
	if err != nil {
		return plan{}, err
	}
	if it.Status != "done" {
		return plan{}, ErrNotDone
	}
	p := plan{it: it, phoneOnly: req.PhoneOnly || it.PhoneOnly}
	if p.phoneOnly {
		if it.PhoneOnly {
			p.snaps = slices.Clone(it.Devices)
		} else {
			for _, sn := range it.Devices {
				if sn.Device == fleet.PhoneID {
					p.snaps = append(p.snaps, sn)
				}
			}
			if len(p.snaps) == 0 && len(it.Devices) == 1 {
				p.snaps = slices.Clone(it.Devices)
			}
		}
		if len(p.snaps) == 0 {
			return plan{}, ErrNotFound
		}
		return p, nil
	}
	if it.Encrypted {
		priv, pub, err := ParseRecoveryKey(req.RecoveryKey)
		if err != nil || pub.ID() != it.KeyID {
			return plan{}, ErrKey
		}
		p.priv = priv
	}
	return p, nil
}

func (s *Service) Restore(ctx context.Context, id string, req RestoreRequest) (BackupRestore, error) {
	p, err := s.plan(ctx, id, req)
	if err != nil {
		return BackupRestore{}, err
	}
	devs, err := s.begin()
	if err != nil {
		return BackupRestore{}, err
	}
	defer s.end()
	return s.run(ctx, p, devs, nil)
}

func (s *Service) StartRestore(ctx context.Context, id string, req RestoreRequest) (BackupRestoreState, error) {
	p, err := s.plan(ctx, id, req)
	if err != nil {
		return BackupRestoreState{}, err
	}
	devs, err := s.begin()
	if err != nil {
		return BackupRestoreState{}, err
	}
	state := BackupRestoreState{ID: id, PhoneOnly: p.phoneOnly}
	if !p.phoneOnly {
		zero := 0
		state.Progress = &zero
	}
	live := state
	s.mu.Lock()
	s.progress = &live
	s.mu.Unlock()
	report := func(n int64, total int64) {
		pct := 0
		if total > 0 {
			pct = int(min(n*100/total, 99))
		}
		s.mu.Lock()
		if s.progress != nil && s.progress.Progress != nil {
			s.progress.Progress = &pct
		}
		s.mu.Unlock()
	}
	ctx = context.WithoutCancel(ctx)
	s.bg.Go(func() {
		res, err := s.run(ctx, p, devs, report)
		if err != nil {
			res = BackupRestore{ID: id, PhoneOnly: p.phoneOnly, Error: restoreCode(err)}
		}
		res.Finished = s.now().Unix()
		s.mu.Lock()
		s.progress, s.last = nil, &res
		s.running = false
		s.mu.Unlock()
	})
	return state, nil
}

func restoreCode(err error) string {
	switch {
	case errors.Is(err, ErrKey):
		return "key"
	case errors.Is(err, ErrArchive), errors.Is(err, ErrTooLarge):
		return "damaged"
	}
	return "failed"
}

func (s *Service) run(ctx context.Context, p plan, devs Devices, report func(n, total int64)) (BackupRestore, error) {
	if p.phoneOnly {
		if devs == nil {
			return BackupRestore{}, ErrInvalid
		}
		if err := devs.Restore(ctx, p.snaps); err != nil {
			return BackupRestore{}, err
		}
		return BackupRestore{ID: p.it.ID, PhoneOnly: true}, nil
	}
	f, err := os.Open(s.file(p.it.ID))
	if err != nil {
		return BackupRestore{}, ErrNotFound
	}
	defer f.Close()
	var r io.Reader = f
	if report != nil {
		if st, err := f.Stat(); err == nil {
			r = &counting{r: f, total: st.Size(), report: report}
		}
	}
	if p.priv != nil {
		if r, err = newOpener(r, p.priv); err != nil {
			return BackupRestore{}, err
		}
	}
	if err := os.RemoveAll(s.staging()); err != nil {
		return BackupRestore{}, err
	}
	if err := os.MkdirAll(s.staging(), 0o700); err != nil {
		return BackupRestore{}, err
	}
	m, err := Extract(r, s.staging(), s.lim)
	if err != nil {
		_ = os.RemoveAll(s.staging())
		return BackupRestore{}, err
	}
	if m.ID != p.it.ID {
		_ = os.RemoveAll(s.staging())
		return BackupRestore{}, ErrArchive
	}
	res := BackupRestore{ID: p.it.ID, NeedsRestart: true}
	if len(m.Devices) > 0 {
		if devs == nil {
			res.DevicesSkipped = true
		} else if err := devs.Restore(ctx, m.Devices); err != nil {
			_ = os.RemoveAll(s.staging())
			return BackupRestore{}, err
		}
	}
	if err := os.WriteFile(filepath.Join(s.staging(), pendingFile), []byte(p.it.ID), 0o600); err != nil {
		_ = os.RemoveAll(s.staging())
		return BackupRestore{}, err
	}
	return res, nil
}

type counting struct {
	r      io.Reader
	n      int64
	total  int64
	report func(n, total int64)
}

func (c *counting) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	c.report(c.n, c.total)
	return n, err
}

func (s *Service) CancelRestore() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return ErrBusy
	}
	s.last = nil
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
	if err := keepAudio(filepath.Join(dataDir, dirCalls), filepath.Join(prev, dirCalls)); err != nil {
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

// keepAudio links the recordings of calls next to the previous database: the restored one does not know the newer calls,
// so their files are swept.
func keepAudio(from, to string) error {
	files, err := os.ReadDir(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	for _, f := range files {
		if !f.Type().IsRegular() {
			continue
		}
		src, dst := filepath.Join(from, f.Name()), filepath.Join(to, f.Name())
		if os.Link(src, dst) == nil {
			continue
		}
		if err := copyFile(src, dst); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func moveIfExists(from, to string) error {
	if _, err := os.Lstat(from); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return os.Rename(from, to)
}
