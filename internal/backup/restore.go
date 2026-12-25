package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
)

const (
	pendingFile = "PENDING"
	startedFile = "STARTED"
	dirCalls    = "calls"

	// KeptAnswers are the owner's newest answers about the services of the phone; they outlive a restore.
	KeptAnswers = "restore.agreements"
)

type RestoreRequest struct {
	PhoneOnly   bool   `json:"phoneOnly,omitempty" doc:"Restore only the phone snapshot from the backup"`
	RecoveryKey string `json:"recoveryKey,omitempty" maxLength:"256" doc:"The saved key of the backup; needed when it is not on this server"`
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
		p.snaps = slices.Clone(it.Devices)
		if len(p.snaps) == 0 {
			return plan{}, ErrNotFound
		}
		return p, nil
	}
	p.priv, err = s.opening(it.KeyID, req.RecoveryKey)
	return p, err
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
	open := lastRestore{ID: id, PhoneOnly: p.phoneOnly, Open: true}
	if p.phoneOnly {
		open.Ref = p.snaps[0].Ref
	}
	if err := writeLast(s.data, open, s.sync, s.rename); err != nil {
		s.end()
		return BackupRestoreState{}, err
	}
	state := BackupRestoreState{ID: id, PhoneOnly: p.phoneOnly, Step: "restore"}
	if !p.phoneOnly {
		state.Step = "copy"
		zero := 0
		state.Progress = &zero
	}
	live := state
	s.mu.Lock()
	s.progress, s.order = &live, &open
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
	s.bg.Go(func() {
		res, err := s.run(s.life, p, devs, report)
		if err != nil {
			res = BackupRestore{ID: id, PhoneOnly: p.phoneOnly, Error: restoreCode(err)}
		}
		res.Finished = s.now().Unix()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.progress, s.running = nil, false
		// What the phone said already stands, also when it is slow to come back. A server that ends leaves the rest open.
		if s.order != nil && (err == nil || s.life.Err() == nil) {
			s.close(res)
		}
	})
	return state, nil
}

func restoreCode(err error) string {
	switch {
	case errors.Is(err, ErrKey):
		return CodeKey
	case noRoom(err):
		return CodeNoRoom
	case errors.Is(err, ErrArchive), errors.Is(err, ErrTooLarge):
		return codeDamaged
	case errors.Is(err, ErrNewer):
		return codeNewer
	case errors.Is(err, ErrOlder):
		return codeOlder
	case errors.Is(err, fleet.ErrGivenUp):
		return codeInterrupted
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
	var r io.Reader = cut{ctx, f}
	if report != nil {
		if st, err := f.Stat(); err == nil {
			r = &counting{r: r, total: st.Size(), report: report}
		}
	}
	if r, err = newOpener(r, p.priv); err != nil {
		return BackupRestore{}, err
	}
	before, skipped := s.copyFirst(ctx, p.it.Size)
	s.mu.Lock()
	if s.progress != nil {
		s.progress.Step = "restore"
	}
	s.mu.Unlock()
	res, err := s.stage(ctx, p, r)
	if err != nil {
		if before != "" {
			_ = s.drop(context.WithoutCancel(ctx), BackupItem{ID: before})
		}
		return BackupRestore{}, err
	}
	res.Copy, res.CopySkipped = before, skipped
	return res, nil
}

// copyFirst backs up what is here now, when the disk has room for that and the restore. A restore goes on without it and
// says why.
func (s *Service) copyFirst(ctx context.Context, restore int64) (id, skipped string) {
	if free, need := s.room(ctx); need > 0 && free < need+restore {
		return "", CodeNoRoom
	}
	j, err := s.open(ctx, triggerRestore)
	if err != nil {
		return "", "failed"
	}
	if it, err := s.make(ctx, j); err == nil && it.Status == "done" {
		return j.id, ""
	} else if it.Error == CodeKey || it.Error == CodeNoRoom {
		return "", it.Error
	}
	return "", "failed"
}

func (s *Service) stage(ctx context.Context, p plan, r io.Reader) (BackupRestore, error) {
	if err := os.RemoveAll(s.staging()); err != nil {
		return BackupRestore{}, err
	}
	if err := os.MkdirAll(s.staging(), 0o700); err != nil {
		return BackupRestore{}, err
	}
	m, err := Extract(r, s.staging(), s.lim)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = os.RemoveAll(s.staging())
		return BackupRestore{}, err
	}
	if m.ID != p.it.ID {
		_ = os.RemoveAll(s.staging())
		return BackupRestore{}, ErrArchive
	}
	if tooOld(ctx, filepath.Join(s.staging(), nameDB)) {
		_ = os.RemoveAll(s.staging())
		return BackupRestore{}, ErrOlder
	}
	if apps := cleanApps(m.Apps); len(apps) > 0 {
		b, _ := json.Marshal(apps)
		if err := os.WriteFile(filepath.Join(s.staging(), appsFile), b, 0o600); err != nil {
			_ = os.RemoveAll(s.staging())
			return BackupRestore{}, err
		}
	}
	// The phone never goes back with the server: the server changes at the next start or not at all, the phone at once.
	res := BackupRestore{ID: p.it.ID, NeedsRestart: true, DevicesSkipped: !p.it.KeyHere}
	if err := errors.Join(syncTree(s.staging(), s.sync), s.pending(p.it.ID)); err != nil {
		_ = os.RemoveAll(s.staging())
		return BackupRestore{}, err
	}
	return res, nil
}

func readOnly(dbFile string) (*sql.DB, error) {
	return sql.Open("sqlite", "file:"+(&url.URL{Path: dbFile}).EscapedPath()+"?mode=ro&immutable=1")
}

func tooOld(ctx context.Context, dbFile string) bool {
	conn, err := readOnly(dbFile)
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	return errors.Is(store.Readable(ctx, conn), store.ErrOlder)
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
	return errors.Join(os.RemoveAll(filepath.Join(s.data, lastFile)), os.RemoveAll(s.staging()), os.RemoveAll(filepath.Join(s.data, waitingApps)))
}

func ApplyPending(dataDir string) (string, error) { return applyPending(dataDir, os.Rename) }

func applyPending(dataDir string, rename func(from, to string) error) (string, error) {
	staging := filepath.Join(dataDir, "restore")
	b, err := os.ReadFile(filepath.Join(staging, pendingFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	prev := filepath.Join(dataDir, dirPrevious)
	held, err := startedWith(staging)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(staging, nameDB)); err != nil {
		if slices.Contains(held, nameDB) && errors.Is(err, os.ErrNotExist) {
			if err := applied(dataDir, string(b)); err != nil {
				return "", err
			}
			return string(b), dropStaging(staging)
		}
		return "", ErrArchive
	}
	if held == nil {
		if err := errors.Join(os.RemoveAll(prev), os.RemoveAll(filepath.Join(dataDir, waitingApps)), os.RemoveAll(filepath.Join(dataDir, KeptAnswers)), os.RemoveAll(filepath.Join(dataDir, keptRows))); err != nil {
			return "", err
		}
		if held, err = start(staging, syncPath); err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(prev, 0o700); err != nil {
		return "", err
	}
	if err := agreements.SaveAnswers(context.Background(), filepath.Join(dataDir, nameDB), filepath.Join(dataDir, KeptAnswers)); err != nil {
		return "", err
	}
	if err := saveRows(context.Background(), filepath.Join(dataDir, nameDB), filepath.Join(dataDir, keptRows)); err != nil {
		return "", err
	}
	if err := moveAudio(filepath.Join(staging, nameDB), filepath.Join(dataDir, dirCalls), filepath.Join(prev, dirCalls)); err != nil {
		return "", err
	}
	if err := applyDeclared(dataDir); err != nil {
		return "", err
	}
	// The database comes last: while it waits, a restore that stopped half way goes on at the next start.
	for _, name := range []string{nameKey, dirSkills, nameDB + "-wal", nameDB + "-shm", nameDB} {
		if _, err := os.Lstat(filepath.Join(staging, name)); errors.Is(err, os.ErrNotExist) && slices.Contains(held, name) {
			continue
		}
		for _, m := range [][2]string{{dataDir, prev}, {staging, dataDir}} {
			if err := moveIfExists(filepath.Join(m[0], name), filepath.Join(m[1], name), rename); err != nil {
				return "", err
			}
		}
	}
	// What was moved is on the disk before the staging, which could finish the restore, goes.
	if err := errors.Join(syncPath(prev), syncPath(dataDir), applied(dataDir, string(b))); err != nil {
		return "", err
	}
	return string(b), dropStaging(staging)
}

// start marks the restore as under way with the names it holds, so one that goes on knows what is already in place.
func start(staging string, sync func(string) error) ([]string, error) {
	held := []string{}
	for _, name := range []string{nameDB, nameKey, dirSkills} {
		if _, err := os.Lstat(filepath.Join(staging, name)); err == nil {
			held = append(held, name)
		}
	}
	file := filepath.Join(staging, startedFile)
	if err := os.WriteFile(file+".new", []byte(strings.Join(held, "\n")), 0o600); err != nil {
		return nil, err
	}
	if err := sync(file + ".new"); err != nil {
		return nil, err
	}
	if err := os.Rename(file+".new", file); err != nil {
		return nil, err
	}
	return held, sync(staging)
}

func startedWith(staging string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(staging, startedFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return strings.Split(string(b), "\n"), err
}

func dropStaging(staging string) error {
	if err := os.Remove(filepath.Join(staging, pendingFile)); err != nil {
		return err
	}
	return os.RemoveAll(staging)
}

// moveAudio puts the audio of calls the restored database does not know next to the previous one, before it is swept.
func moveAudio(dbFile, from, to string) error {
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
	known := callsWithAudio(dbFile)
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".wav")
		if !ok || known[id] || !f.Type().IsRegular() {
			continue
		}
		if err := os.Rename(filepath.Join(from, f.Name()), filepath.Join(to, f.Name())); err != nil {
			return err
		}
	}
	return nil
}

func callsWithAudio(dbFile string) map[string]bool {
	out := map[string]bool{}
	conn, err := readOnly(dbFile)
	if err != nil {
		return out
	}
	defer func() { _ = conn.Close() }()
	rows, err := conn.QueryContext(context.Background(), "SELECT id FROM tel_calls WHERE media != ''")
	if err != nil {
		return out
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out
}

func moveIfExists(from, to string, rename func(from, to string) error) error {
	if _, err := os.Lstat(from); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return rename(from, to)
}
