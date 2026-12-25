package backup

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/cron"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrNotFound  = errors.New("backup: not found")
	ErrBusy      = errors.New("backup: another backup or restore is running")
	ErrInvalid   = errors.New("backup: invalid request")
	ErrNotDone   = errors.New("backup: the backup did not finish")
	ErrPinned    = errors.New("backup: the backup is pinned")
	ErrNoArchive = errors.New("backup: the backup has no archive")
)

const (
	idPrefix = "bk_"

	CodeKey = "key"

	triggerUpdate = "before-update"
	triggerWeekly = "weekly"

	weeklyEvery = 6 * 24 * time.Hour
)

type BackupDeviceSnapshot struct {
	Device string `json:"device"`
	Name   string `json:"name,omitempty"`
	Ref    string `json:"ref"`
	Size   int64  `json:"size,omitempty" doc:"Bytes of the snapshot's files; absent when not known"`
}

type Devices interface {
	// SnapshotPhone stops the phone for the copy. A copy beside an error is whole: only the phone is not back yet.
	SnapshotPhone(ctx context.Context, backupID string) (BackupDeviceSnapshot, error)
	Restore(ctx context.Context, snaps []BackupDeviceSnapshot) error
	Drop(ctx context.Context, snaps []BackupDeviceSnapshot) error
	// Taken answers the refs of the snapshots that were taken for a backup and still exist.
	Taken(ctx context.Context, backupID string) ([]string, error)
}

type BackupItem struct {
	ID        string                 `json:"id"`
	Trigger   string                 `json:"trigger" enum:"manual,schedule,before-update,weekly"`
	Status    string                 `json:"status" enum:"running,done,failed"`
	Created   int64                  `json:"created"`
	Finished  int64                  `json:"finished,omitempty"`
	Size      int64                  `json:"size"`
	Parts     []string               `json:"parts"`
	Devices   []BackupDeviceSnapshot `json:"devices"`
	Error     string                 `json:"error,omitempty" doc:"A short code: failed, too-large, key, interrupted, or of an archive found in the folder damaged or newer"`
	PhoneOnly bool                   `json:"phoneOnly,omitempty" doc:"Set for a backup of the phone only; its snapshot is the only part"`
	Label     string                 `json:"label,omitempty" doc:"What the backup was taken for: image, or app:<package>"`
	Pinned    bool                   `json:"pinned"`
	KeyID     string                 `json:"keyId,omitempty" doc:"The key the archive is encrypted to; absent for a backup of the phone only"`
	KeyHere   bool                   `json:"keyHere" doc:"The key is on this server, so a restore needs no typing"`
	Contents  []BackupContent        `json:"contents" doc:"What the skills declared for backups, with sizes, and what could not be taken"`
}

type BackupListResult struct {
	Items []BackupItem `json:"items"`
	Next  string       `json:"next,omitempty"`
}

type BackupStatus struct {
	Schedule      string              `json:"schedule"`
	ScheduleValid bool                `json:"scheduleValid"`
	Next          int64               `json:"next,omitempty"`
	Keep          int                 `json:"keep"`
	Count         int                 `json:"count"`
	Bytes         int64               `json:"bytes"`
	Last          *BackupItem         `json:"last,omitempty"`
	Running       bool                `json:"running"`
	Pending       string              `json:"pendingRestore,omitempty"`
	DevicesReady  bool                `json:"devicesReady"`
	PhoneCopy     int64               `json:"phoneCopy,omitempty" doc:"When the newest whole copy of the phone was made; absent when there is none"`
	Restoring     *BackupRestoreState `json:"restoring,omitempty"`
	LastRestore   *BackupRestore      `json:"lastRestore,omitempty"`
	Keys          []BackupKey         `json:"keys" doc:"The current key first, then older ones that are still on this server"`
	KeyBroken     bool                `json:"keyBroken" doc:"The current key cannot be read; backups fail until there is a new one"`
	AppFiles      int                 `json:"appFiles,omitempty" doc:"Apps whose restored files wait for the phone"`
}

type BackupRestoreState struct {
	ID        string `json:"id"`
	PhoneOnly bool   `json:"phoneOnly,omitempty"`
	Progress  *int   `json:"progress,omitempty" doc:"Percent of the archive read; absent while a phone copy runs"`
}

type BackupRestore struct {
	ID             string `json:"id"`
	PhoneOnly      bool   `json:"phoneOnly,omitempty"`
	NeedsRestart   bool   `json:"needsRestart"`
	DevicesSkipped bool   `json:"devicesSkipped"`
	Error          string `json:"error,omitempty" enum:"failed,damaged,newer,key"`
	Finished       int64  `json:"finished,omitempty"`
}

type Service struct {
	db       *sql.DB
	q        *db.Queries
	data     string
	version  string
	now      func() time.Time
	lim      Limits
	mu       sync.Mutex
	running  bool
	devices  Devices
	source   Source
	started  time.Time
	failures func(ctx context.Context, id, code string)
	rand     io.Reader
	keys     *keyring
	progress *BackupRestoreState
	last     *BackupRestore
	bg       sync.WaitGroup
	finished func(ctx context.Context, id string)
	rename   func(from, to string) error
	sync     func(path string) error
}

func New(sqldb *sql.DB, q *db.Queries, dataDir, version string, now func() time.Time) *Service {
	return &Service{
		db: sqldb, q: q, data: dataDir, version: version, now: now, lim: DefaultLimits, started: now(), rand: rand.Reader, rename: os.Rename, sync: syncPath,
		keys: &keyring{dir: filepath.Join(dataDir, dirKeys), rand: rand.Reader, now: now},
	}
}

func (s *Service) Wait() { s.bg.Wait() }

func (s *Service) SetDevices(d Devices) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devices = d
}

func (s *Service) OnFailure(f func(ctx context.Context, id, code string)) { s.failures = f }

func (s *Service) OnFinished(f func(ctx context.Context, id string)) { s.finished = f }

func (s *Service) dir() string           { return filepath.Join(s.data, "backups") }
func (s *Service) file(id string) string { return filepath.Join(s.dir(), id+".tar.gz") }
func (s *Service) staging() string       { return filepath.Join(s.data, "restore") }

func (s *Service) begin() (Devices, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil, ErrBusy
	}
	s.running = true
	return s.devices, nil
}

func (s *Service) end() {
	s.mu.Lock()
	s.running = false
	s.mu.Unlock()
}

func (s *Service) Create(ctx context.Context, trigger string) (BackupItem, error) {
	if trigger != "manual" && trigger != "schedule" {
		return BackupItem{}, ErrInvalid
	}
	_, err := s.begin()
	if err != nil {
		return BackupItem{}, err
	}
	defer s.end()
	id := ids.New(idPrefix)
	at := s.now()
	pub, kerr := s.sealing(ctx)
	keyID := ""
	if kerr == nil {
		keyID = pub.ID()
	}
	if err := s.q.BackupInsert(ctx, db.BackupInsertParams{ID: id, Trigger: trigger, CreatedAt: at.UnixMilli(), KeyID: keyID}); err != nil {
		return BackupItem{}, err
	}
	if kerr != nil {
		return s.fail(ctx, id, CodeKey)
	}
	m, size, err := s.write(ctx, id, trigger, at, pub)
	if err != nil {
		code := "failed"
		if errors.Is(err, ErrTooLarge) {
			code = "too-large"
		}
		return s.fail(ctx, id, code)
	}
	if err := s.q.BackupFinish(ctx, finish(m, size, s.now().UnixMilli())); err != nil {
		return BackupItem{}, err
	}
	if s.finished != nil {
		s.finished(context.WithoutCancel(ctx), id)
	}
	return s.Get(ctx, id)
}

func (s *Service) fail(ctx context.Context, id, code string) (BackupItem, error) {
	ctx = context.WithoutCancel(ctx)
	_ = s.q.BackupFail(ctx, db.BackupFailParams{FinishedAt: s.now().UnixMilli(), Error: code, ID: id})
	if s.failures != nil {
		s.failures(ctx, id, code)
	}
	return s.Get(ctx, id)
}

func ValidLabel(label string) bool {
	if label == "image" {
		return true
	}
	pkg, ok := strings.CutPrefix(label, "app:")
	if !ok || pkg == "" || len(pkg) > 255 {
		return false
	}
	for i := range len(pkg) {
		c := pkg[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' {
			return false
		}
	}
	return true
}

func (s *Service) CreatePhone(ctx context.Context, label string) (BackupItem, error) {
	if !ValidLabel(label) {
		return BackupItem{}, ErrInvalid
	}
	return s.copyPhone(ctx, triggerUpdate, label)
}

// WeeklyDue says that the last weekly copy of the phone is six days old, or that there is none.
func (s *Service) WeeklyDue(ctx context.Context) (bool, error) {
	last, err := s.q.BackupWeekly(ctx)
	if err != nil || len(last) == 0 {
		return err == nil, err
	}
	return s.now().Sub(time.UnixMilli(last[0].CreatedAt)) >= weeklyEvery, nil
}

// CreateWeekly copies the phone and then drops the weekly copies before it, except pinned ones.
func (s *Service) CreateWeekly(ctx context.Context) (BackupItem, error) {
	it, err := s.copyPhone(ctx, triggerWeekly, "")
	if it.Status != "done" {
		return it, err
	}
	old, lerr := s.q.BackupWeekly(ctx)
	if lerr != nil {
		return it, errors.Join(err, lerr)
	}
	for _, r := range old {
		if r.ID != it.ID && r.Pinned == 0 {
			err = errors.Join(err, s.drop(ctx, toItem(r)))
		}
	}
	return it, err
}

// copyPhone answers a finished copy also beside an error, when the phone did not come back in time.
func (s *Service) copyPhone(ctx context.Context, trigger, label string) (BackupItem, error) {
	devs, err := s.begin()
	if err != nil {
		return BackupItem{}, err
	}
	defer s.end()
	if devs == nil {
		return BackupItem{}, ErrInvalid
	}
	id := ids.New(idPrefix)
	if err := s.q.BackupInsert(ctx, db.BackupInsertParams{ID: id, Trigger: trigger, CreatedAt: s.now().UnixMilli(), Device: fleet.PhoneID, Label: label}); err != nil {
		return BackupItem{}, err
	}
	snap, late := devs.SnapshotPhone(ctx, id)
	ctx = context.WithoutCancel(ctx)
	if snap.Ref == "" {
		if _, err := s.fail(ctx, id, "failed"); err != nil {
			return BackupItem{}, err
		}
		return BackupItem{}, late
	}
	if snap.Device == "" {
		snap.Device = fleet.PhoneID
	}
	m := Manifest{ID: id, Parts: []string{"devices"}, Devices: []BackupDeviceSnapshot{snap}, Contents: []BackupContent{}}
	if err := s.q.BackupFinish(ctx, finish(m, max(snap.Size, 0), s.now().UnixMilli())); err != nil {
		return BackupItem{}, err
	}
	if s.finished != nil {
		s.finished(ctx, id)
	}
	it, err := s.Get(ctx, id)
	return it, errors.Join(late, err)
}

func (s *Service) write(ctx context.Context, id, trigger string, at time.Time, pub PublicKey) (Manifest, int64, error) {
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return Manifest{}, 0, err
	}
	snap := filepath.Join(s.dir(), id+".db.part")
	defer os.Remove(snap)
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", snap); err != nil {
		return Manifest{}, 0, err
	}
	m := Manifest{Format: Format, ID: id, Trigger: trigger, Created: at.UnixMilli(), Version: s.version, Parts: []string{"database"}, Devices: []BackupDeviceSnapshot{}}
	part := s.file(id) + ".part"
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return Manifest{}, 0, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(part)
		}
	}()
	seal, err := newSealer(f, pub, s.rand)
	if err != nil {
		return Manifest{}, 0, err
	}
	w := newWriter(seal, s.lim, at)
	if err := w.addFile(nameDB, snap); err != nil {
		return Manifest{}, 0, err
	}
	if _, err := os.Stat(filepath.Join(s.data, nameKey)); err == nil {
		if err := w.addFile(nameKey, filepath.Join(s.data, nameKey)); err != nil {
			return Manifest{}, 0, err
		}
		m.Parts = append(m.Parts, "stash-key")
	}
	added, err := w.addTree(dirSkills, filepath.Join(s.data, dirSkills))
	if err != nil {
		return Manifest{}, 0, err
	}
	if added {
		m.Parts = append(m.Parts, "skills")
	}
	more, err := s.collect(ctx, id, w)
	if err != nil {
		return Manifest{}, 0, err
	}
	m.Parts, m.Contents, m.Apps = append(m.Parts, more.parts()...), more.contents, more.apps
	mb, _ := json.Marshal(m)
	if err := w.addBytes(nameManifest, mb); err != nil {
		return Manifest{}, 0, err
	}
	if err := w.close(); err != nil {
		return Manifest{}, 0, err
	}
	if err := seal.Close(); err != nil {
		return Manifest{}, 0, err
	}
	st, err := f.Stat()
	if err != nil {
		return Manifest{}, 0, err
	}
	if err := s.sync(part); err != nil {
		return Manifest{}, 0, err
	}
	if err := f.Close(); err != nil {
		return Manifest{}, 0, err
	}
	ok = true
	if err := s.rename(part, s.file(id)); err != nil {
		_ = os.Remove(part)
		return Manifest{}, 0, err
	}
	if err := s.sync(s.dir()); err != nil {
		return Manifest{}, 0, err
	}
	return m, st.Size(), nil
}

func toItem(r db.Backup) BackupItem {
	it := BackupItem{ID: r.ID, Trigger: r.Trigger, Status: r.Status, Created: r.CreatedAt / 1000, Finished: r.FinishedAt / 1000, Size: r.Size, Error: r.Error, Parts: []string{}, Devices: []BackupDeviceSnapshot{}, PhoneOnly: r.Device != "", Label: r.Label, Pinned: r.Pinned == 1, KeyID: r.KeyID}
	_ = json.Unmarshal([]byte(r.Parts), &it.Parts)
	_ = json.Unmarshal([]byte(r.Devices), &it.Devices)
	it.Contents = decodeContents(r.Contents)
	if it.Parts == nil {
		it.Parts = []string{}
	}
	if it.Devices == nil {
		it.Devices = []BackupDeviceSnapshot{}
	}
	return it
}

func (s *Service) Get(ctx context.Context, id string) (BackupItem, error) {
	if !ids.Valid(id, idPrefix) {
		return BackupItem{}, ErrNotFound
	}
	r, err := s.q.BackupGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return BackupItem{}, ErrNotFound
	}
	if err != nil {
		return BackupItem{}, err
	}
	return s.items(r)[0], nil
}

func (s *Service) items(rows ...db.Backup) []BackupItem {
	keys, _ := s.keys.list()
	out := make([]BackupItem, 0, len(rows))
	for _, r := range rows {
		it := toItem(r)
		it.KeyHere = slices.ContainsFunc(keys, func(k BackupKey) bool { return k.OnServer && k.ID == it.KeyID })
		out = append(out, it)
	}
	return out
}

func (s *Service) List(ctx context.Context, cursor string, limit int) (BackupListResult, error) {
	c, ok := page.Parse(cursor)
	if !ok {
		return BackupListResult{}, ErrInvalid
	}
	if c.ID == "" {
		c.ID = "\U0010FFFF"
	}
	lim := page.Limit(limit)
	rows, err := s.q.BackupList(ctx, db.BackupListParams{BeforeAt: c.At, BeforeID: c.ID, Lim: int64(lim) + 1})
	if err != nil {
		return BackupListResult{}, err
	}
	res := BackupListResult{}
	if len(rows) > lim {
		rows = rows[:lim]
		res.Next = page.Cursor{At: rows[lim-1].CreatedAt, ID: rows[lim-1].ID}.String()
	}
	res.Items = s.items(rows...)
	return res, nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	it, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if it.Status == "running" {
		return ErrBusy
	}
	if it.Pinned {
		return ErrPinned
	}
	return s.drop(ctx, it)
}

func (s *Service) Pin(ctx context.Context, id string, pinned bool) (BackupItem, error) {
	it, err := s.Get(ctx, id)
	if err != nil {
		return BackupItem{}, err
	}
	if it.Status != "done" {
		return BackupItem{}, ErrNotDone
	}
	v := int64(0)
	if pinned {
		v = 1
	}
	if err := s.q.BackupSetPinned(ctx, db.BackupSetPinnedParams{Pinned: v, ID: id}); err != nil {
		return BackupItem{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) drop(ctx context.Context, it BackupItem) error {
	if err := os.Remove(s.file(it.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s.mu.Lock()
	devs := s.devices
	s.mu.Unlock()
	if devs != nil && len(it.Devices) > 0 {
		_ = devs.Drop(ctx, it.Devices)
	}
	return s.q.BackupDelete(ctx, it.ID)
}

func (s *Service) Open(ctx context.Context, id string) (io.ReadCloser, int64, error) {
	it, err := s.Get(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	if it.Status != "done" {
		return nil, 0, ErrNotDone
	}
	if it.PhoneOnly {
		return nil, 0, ErrNoArchive
	}
	f, err := os.Open(s.file(id))
	if err != nil {
		return nil, 0, ErrNotFound
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	return f, st.Size(), nil
}

func (s *Service) Prune(ctx context.Context, keep int) (int, error) {
	if keep < 1 {
		keep = 1
	}
	scopes, err := s.q.BackupDeviceKeys(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, scope := range scopes {
		done, err := s.q.BackupDone(ctx, db.BackupDoneParams{Device: scope, Lim: int64(keep) + 200})
		if err != nil {
			return n, err
		}
		if len(done) <= keep {
			continue
		}
		for _, r := range done[keep:] {
			if err := s.drop(ctx, toItem(r)); err != nil {
				return n, err
			}
			n++
		}
	}
	old, err := s.q.BackupFailedBefore(ctx, s.now().Add(-30*24*time.Hour).UnixMilli())
	if err != nil {
		return n, err
	}
	for _, id := range old {
		if err := s.q.BackupDelete(ctx, id); err != nil {
			return n, err
		}
		n++
	}
	// An archive that cannot be read stays listed for as long as it takes up space.
	unread, err := s.q.BackupUnread(ctx, maxRows)
	if err != nil {
		return n, err
	}
	for _, id := range unread {
		if _, err := os.Lstat(s.file(id)); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := s.q.BackupDelete(ctx, id); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (s *Service) Pending() string {
	b, err := os.ReadFile(filepath.Join(s.staging(), pendingFile))
	if err != nil || len(b) > 64 {
		return ""
	}
	return string(b)
}

func (s *Service) Status(ctx context.Context, spec string, keep int) BackupStatus {
	st := BackupStatus{Schedule: spec, Keep: keep, Pending: s.Pending()}
	if sched, err := cron.Parse(spec); err == nil {
		st.ScheduleValid = true
		if n := sched.Next(s.baseline(ctx)); !n.IsZero() {
			st.Next = n.Unix()
		}
	}
	if t, err := s.q.BackupTotals(ctx); err == nil {
		st.Count, st.Bytes = int(t.N), t.Bytes
	}
	if at, err := s.q.BackupLastPhone(ctx); err == nil {
		st.PhoneCopy = at / 1000
	}
	if last, err := s.q.BackupLast(ctx); err == nil && len(last) == 1 {
		st.Last = &s.items(last...)[0]
	}
	keys, err := s.keys.list()
	st.Keys, st.KeyBroken = keys, err != nil
	st.AppFiles = len(s.waitingApps())
	s.mu.Lock()
	st.Running, st.DevicesReady = s.running, s.devices != nil
	if s.progress != nil {
		p := *s.progress
		if p.Progress != nil {
			v := *p.Progress
			p.Progress = &v
		}
		st.Restoring = &p
	}
	if s.last != nil {
		l := *s.last
		st.LastRestore = &l
	}
	s.mu.Unlock()
	return st
}

func (s *Service) baseline(ctx context.Context) time.Time {
	last, err := s.q.BackupLastScheduled(ctx)
	if err != nil || last == 0 {
		return s.started
	}
	return time.UnixMilli(last).In(s.now().Location())
}

func (s *Service) Tick(ctx context.Context, spec string, keep int) (bool, error) {
	sched, perr := cron.Parse(spec)
	if perr != nil {
		return false, nil //nolint:nilerr // an unparsable schedule means scheduled backups are off
	}
	next := sched.Next(s.baseline(ctx))
	if next.IsZero() || s.now().Before(next) {
		return false, nil
	}
	if _, err := s.Create(ctx, "schedule"); err != nil {
		return false, err
	}
	_, err := s.Prune(ctx, keep)
	return true, err
}

func (s *Service) Run(ctx context.Context, every time.Duration, spec func(context.Context) string, keep func(context.Context) int) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_ = s.dropPrevious(previousKeep)
			_, _ = s.Tick(ctx, spec(ctx), keep(ctx))
		}
	}
}

func (s *Service) sealing(ctx context.Context) (PublicKey, error) {
	if err := s.EnsureKey(ctx); err != nil {
		return PublicKey{}, err
	}
	return s.keys.sealing()
}
