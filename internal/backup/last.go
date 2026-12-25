package backup

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/popcan-app/popcan/internal/fleet"
)

// lastFile holds the last restore: the order from before anything happens, then how it ended. It stands beside the
// database, which a restore of the server replaces.
const lastFile = "restore.last"

type lastRestore struct {
	BackupRestore
	// Open is true from the order to the end.
	Open bool `json:"open,omitempty"`
	// Ref is the copy an open restore of the phone puts back.
	Ref string `json:"ref,omitempty"`
}

func readLast(dataDir string) (lastRestore, bool) {
	var l lastRestore
	b, err := os.ReadFile(filepath.Join(dataDir, lastFile))
	return l, err == nil && json.Unmarshal(b, &l) == nil && l.ID != ""
}

func writeLast(dataDir string, l lastRestore, sync func(string) error, rename func(from, to string) error) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	file := filepath.Join(dataDir, lastFile)
	if err := os.WriteFile(file+".new", b, 0o600); err != nil {
		return err
	}
	if err := sync(file + ".new"); err != nil {
		return err
	}
	return errors.Join(rename(file+".new", file), sync(dataDir))
}

// ended stores how the restore ended. An end that cannot be stored takes the order with it: a restore done twice would
// cost what the phone got since.
func (s *Service) ended(res BackupRestore) {
	if err := writeLast(s.data, lastRestore{BackupRestore: res}, s.sync, s.rename); err != nil {
		_ = os.Remove(filepath.Join(s.data, lastFile))
	}
}

// RestoreEnded is told by the phone how a copy was put back, before the phone forgets the work.
func (s *Service) RestoreEnded(_ context.Context, ref string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.order == nil || s.order.Ref != ref {
		return
	}
	res := BackupRestore{ID: s.order.ID, PhoneOnly: true, Finished: s.now().Unix()}
	if err != nil {
		res.Error = restoreCode(err)
	}
	s.close(res)
	if s.inherited {
		s.progress, s.running, s.inherited = nil, false, false
	}
}

// close ends the open restore. The caller holds s.mu.
func (s *Service) close(res BackupRestore) {
	s.order, s.last = nil, &res
	s.ended(res)
}

// recall reads the last restore. One of the server that was cut off did not happen; one of the phone waits for Resume.
func (s *Service) recall() {
	l, ok := readLast(s.data)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case !l.Open:
		s.last = &l.BackupRestore
		s.last.NeedsRestart = l.NeedsRestart && s.Pending() == l.ID
	case l.PhoneOnly:
		s.order, s.inherited, s.running = &l, true, true
		s.progress = &BackupRestoreState{ID: l.ID, PhoneOnly: true, Step: "restore"}
	default:
		s.close(BackupRestore{ID: l.ID, Error: codeInterrupted, Finished: s.now().Unix()})
	}
}

// Resume gives the phone the restore of a copy that the last server was asked for and did not end.
func (s *Service) Resume(ctx context.Context) error {
	s.mu.Lock()
	l, devs, inherited := s.order, s.devices, s.inherited
	s.mu.Unlock()
	if l == nil || !inherited {
		return nil
	}
	err := ErrInvalid
	if devs != nil {
		err = devs.OrderRestore(ctx, BackupDeviceSnapshot{Device: fleet.PhoneID, Ref: l.Ref})
	}
	if err != nil {
		s.RestoreEnded(ctx, l.Ref, errors.Join(fleet.ErrGivenUp, err))
	}
	return err
}

// applied notes that the server's own restore took its place at a start.
func applied(dataDir, id string) error {
	l, ok := readLast(dataDir)
	if !ok || l.ID != id || l.PhoneOnly {
		return nil
	}
	l.Open, l.NeedsRestart, l.Error = false, false, ""
	return writeLast(dataDir, l, syncPath, os.Rename)
}
