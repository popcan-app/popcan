package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrNotFound = errors.New("backup: not found")
	ErrBusy     = errors.New("backup: another backup or restore is running")
	ErrInvalid  = errors.New("backup: invalid request")
	ErrNotDone  = errors.New("backup: the backup did not finish")
	ErrPinned   = errors.New("backup: the backup is pinned")
)

const (
	idPrefix = "bk_"

	CodeNoRoom = "no-space"

	triggerManual   = "manual"
	triggerSchedule = "schedule"
	triggerUpdate   = "before-update"
	triggerWeekly   = "weekly"
	triggerRestore  = "before-restore"

	labelImage = "image"

	codeInterrupted = "interrupted"

	shortWork = 20 * time.Second

	weeklyEvery = 6 * 24 * time.Hour
	failedKeep  = 30 * 24 * time.Hour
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
	// OrderRestore leaves a restore the last server did not end to the phone, which tells RestoreEnded.
	OrderRestore(ctx context.Context, snap BackupDeviceSnapshot) error
	Drop(ctx context.Context, snaps []BackupDeviceSnapshot) error
	// Taken answers the refs of the snapshots that were taken for a backup and still exist.
	Taken(ctx context.Context, backupID string) ([]string, error)
	// Copies answers every copy of the phone the owner may put back, and nil when that is not known now.
	Copies(ctx context.Context) ([]PhoneCopy, error)
}

// PhoneCopy is a copy the engine has. Backup is the id of the backup it was taken for, if its name tells one.
type PhoneCopy struct {
	Ref, Name, Backup string
	Created           time.Time
	Size              int64
	// Update marks the copy an update of the phone's system made for its way back.
	Update bool
}

type BackupItem struct {
	ID        string                 `json:"id"`
	Trigger   string                 `json:"trigger" enum:"manual,before-update,weekly"`
	Status    string                 `json:"status" enum:"running,done,failed"`
	Created   int64                  `json:"created"`
	Finished  int64                  `json:"finished,omitempty"`
	Size      int64                  `json:"size"`
	Parts     []string               `json:"parts"`
	Devices   []BackupDeviceSnapshot `json:"devices"`
	Error     string                 `json:"error,omitempty" doc:"A short code: failed, no-space or interrupted"`
	PhoneOnly bool                   `json:"phoneOnly,omitempty" doc:"Set for a backup of the phone only; its snapshot is the only part"`
	Label     string                 `json:"label,omitempty" doc:"What the backup was taken for: image, or app:<package>"`
	Pinned    bool                   `json:"pinned"`
}

type BackupListResult struct {
	Items []BackupItem `json:"items"`
	Next  string       `json:"next,omitempty"`
}

type BackupStatus struct {
	Running      bool                `json:"running" doc:"Work on a backup goes on, Popcan's own included"`
	DevicesReady bool                `json:"devicesReady"`
	PhoneCopy    int64               `json:"phoneCopy,omitempty" doc:"When the newest whole copy of the phone was made; absent when there is none"`
	PhoneKeep    int                 `json:"phoneKeep" doc:"How many copies of the phone made before updates stay"`
	PhoneCount   int                 `json:"phoneCount" doc:"Copies of the phone"`
	PhoneBytes   int64               `json:"phoneBytes" doc:"Their size"`
	PhoneDue     int64               `json:"phoneDue,omitempty" doc:"From when on the next weekly copy may be made; absent when there is no weekly copy yet"`
	Weekly       *BackupWeeklyTry    `json:"weekly,omitempty" doc:"How service time ended with the weekly copy last time"`
	Free         int64               `json:"free,omitempty" doc:"Free bytes on the disk of the backups"`
	PhoneNeeded  int64               `json:"phoneNeeded,omitempty" doc:"About how many free bytes the next copy of the phone needs, by its last copy"`
	Restoring    *BackupRestoreState `json:"restoring,omitempty"`
	LastRestore  *BackupRestore      `json:"lastRestore,omitempty"`
}

type BackupWeeklyTry struct {
	At     int64  `json:"at"`
	Status string `json:"status" enum:"done,nothing,skipped,failed,late"`
	Code   string `json:"code,omitempty" doc:"no-space, busy, phone-off, slow-start, unsupported, timeout or error"`
}

type BackupRestoreState struct {
	ID        string `json:"id"`
	PhoneOnly bool   `json:"phoneOnly,omitempty"`
}

type BackupRestore struct {
	ID        string `json:"id"`
	PhoneOnly bool   `json:"phoneOnly,omitempty"`
	Error     string `json:"error,omitempty" enum:"failed,no-space,interrupted" doc:"interrupted: Popcan ended meanwhile, and the restore could not be finished in several tries"`
	Finished  int64  `json:"finished,omitempty"`
}

// Service keeps the copies of the phone. Popcan is beside it and shares its one turn for work.
type Service struct {
	db      *sql.DB
	q       *db.Queries
	data    string
	now     func() time.Time
	mu      sync.Mutex
	running bool
	// short is work without a name in the status, queue how many wait for its end.
	short    bool
	queue    int
	changed  chan struct{}
	devices  Devices
	failures func(ctx context.Context, id, code string)
	progress *BackupRestoreState
	last     *BackupRestore
	// order is the restore that did not end yet, and inherited says that the last server began it.
	order     *lastRestore
	inherited bool
	bg        sync.WaitGroup
	finished  func(ctx context.Context, id string)
	rename    func(from, to string) error
	sync      func(path string) error
	life      context.Context //nolint:containedctx // what runs in the background ends with the service
	stop      context.CancelFunc
	free      func() (int64, error)
	weekly    func(ctx context.Context) *BackupWeeklyTry
	adopting  sync.Mutex
}

func New(sqldb *sql.DB, q *db.Queries, dataDir string, now func() time.Time) *Service {
	life, stop := context.WithCancel(context.Background())
	return &Service{changed: make(chan struct{}), life: life, stop: stop, db: sqldb, q: q, data: dataDir, now: now, rename: os.Rename, sync: syncPath}
}

func (s *Service) Wait() { s.bg.Wait() }

// Close cuts off what still runs in the background and waits for it.
func (s *Service) Close() error {
	s.stop()
	s.bg.Wait()
	return nil
}

// Running says that a backup or a restore goes on.
func (s *Service) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// SetFree tells how many bytes are free where backups lie.
func (s *Service) SetFree(f func() (int64, error)) { s.free = f }

// SetWeekly tells how service time ended with the weekly copy.
func (s *Service) SetWeekly(f func(ctx context.Context) *BackupWeeklyTry) { s.weekly = f }

func (s *Service) SetDevices(d Devices) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devices = d
}

func (s *Service) OnFailure(f func(ctx context.Context, id, code string)) { s.failures = f }

func (s *Service) OnFinished(f func(ctx context.Context, id string)) { s.finished = f }

func (s *Service) staging() string { return filepath.Join(s.data, dirStaging) }

// turn takes the turn for work. It waits a little for a short piece that has no name in the status, since the caller
// could not know of it, and answers ErrBusy for any other.
func (s *Service) turn(ctx context.Context) (Devices, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue++
	defer func() { s.queue-- }()
	late := time.NewTimer(shortWork)
	defer late.Stop()
	for s.running && s.short {
		changed := s.changed
		s.mu.Unlock()
		out := false
		select {
		case <-changed:
		case <-late.C:
			out = true
		case <-ctx.Done():
			out = true
		}
		s.mu.Lock()
		if out {
			break
		}
	}
	if s.running {
		return nil, ErrBusy
	}
	s.running = true
	return s.devices, nil
}

// shortTurn takes the turn for a piece nobody asked for, unless somebody waits.
func (s *Service) shortTurn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running || s.queue > 0 {
		return false
	}
	s.running, s.short = true, true
	return true
}

// named says that the work that goes on is in the status from now on.
func (s *Service) named() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.short = false
	s.tell()
}

// tell wakes who waits in turn. The caller holds the lock.
func (s *Service) tell() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// Start makes a copy of the phone in the background and answers the one that began. after runs when it is over.
func (s *Service) Start(ctx context.Context, after func(context.Context)) (BackupItem, error) {
	devs, err := s.turn(ctx)
	if err != nil {
		return BackupItem{}, err
	}
	id := ""
	if err = ErrInvalid; devs != nil {
		id, err = s.openPhone(ctx, triggerManual, "")
	}
	if err != nil {
		s.end()
		return BackupItem{}, err
	}
	it, err := s.Get(ctx, id)
	s.bg.Go(func() {
		_, _ = s.makePhone(s.life, devs, id)
		s.end()
		if after != nil {
			after(s.life)
		}
	})
	return it, err
}

func (s *Service) end() {
	s.mu.Lock()
	s.running, s.short = false, false
	s.tell()
	s.mu.Unlock()
}

func failure(ctx context.Context, err error) string {
	switch {
	case ctx.Err() != nil:
		return codeInterrupted
	case noRoom(err):
		return CodeNoRoom
	}
	return "failed"
}

func (s *Service) fail(ctx context.Context, id, code string) (BackupItem, error) {
	ctx = context.WithoutCancel(ctx)
	_ = s.q.BackupFail(ctx, db.BackupFailParams{FinishedAt: s.now().UnixMilli(), Error: code, ID: id})
	if s.failures != nil && code != codeInterrupted {
		s.failures(ctx, id, code)
	}
	return s.Get(ctx, id)
}

func ValidLabel(label string) bool {
	if label == labelImage {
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
	devs, err := s.turn(ctx)
	if err != nil {
		return BackupItem{}, err
	}
	defer s.end()
	if devs == nil {
		return BackupItem{}, ErrInvalid
	}
	id, err := s.openPhone(ctx, trigger, label)
	if err != nil {
		return BackupItem{}, err
	}
	return s.makePhone(ctx, devs, id)
}

func (s *Service) openPhone(ctx context.Context, trigger, label string) (string, error) {
	id := ids.New(idPrefix)
	return id, s.q.BackupInsert(ctx, db.BackupInsertParams{ID: id, Trigger: trigger, CreatedAt: s.now().UnixMilli(), Device: fleet.PhoneID, Label: label})
}

func (s *Service) makePhone(ctx context.Context, devs Devices, id string) (BackupItem, error) {
	snap, late := devs.SnapshotPhone(ctx, id)
	if snap.Ref == "" {
		if _, err := s.fail(ctx, id, failure(ctx, late)); err != nil {
			return BackupItem{}, err
		}
		return BackupItem{}, late
	}
	ctx = context.WithoutCancel(ctx)
	if snap.Device == "" {
		snap.Device = fleet.PhoneID
	}
	m := Manifest{ID: id, Parts: []string{"devices"}, Devices: []BackupDeviceSnapshot{snap}}
	if err := s.q.BackupFinish(ctx, finish(m, max(snap.Size, 0), s.now().UnixMilli())); err != nil {
		return BackupItem{}, err
	}
	if s.finished != nil {
		s.finished(ctx, id)
	}
	it, err := s.Get(ctx, id)
	return it, errors.Join(late, err)
}

func toItem(r db.Backup) BackupItem {
	it := BackupItem{ID: r.ID, Trigger: r.Trigger, Status: r.Status, Created: r.CreatedAt / 1000, Finished: r.FinishedAt / 1000, Size: r.Size, Error: r.Error, Parts: []string{}, Devices: []BackupDeviceSnapshot{}, PhoneOnly: r.Device != "", Label: r.Label, Pinned: r.Pinned == 1}
	_ = json.Unmarshal([]byte(r.Parts), &it.Parts)
	_ = json.Unmarshal([]byte(r.Devices), &it.Devices)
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
	return toItem(r), nil
}

func (s *Service) List(ctx context.Context, cursor string, limit int) (BackupListResult, error) {
	c, ok := page.Parse(cursor)
	if !ok {
		return BackupListResult{}, ErrInvalid
	}
	if c.ID == "" {
		c.ID = "\U0010FFFF"
	}
	if cursor == "" {
		_ = s.adoptCopies(ctx)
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
	res.Items = make([]BackupItem, 0, len(rows))
	for _, r := range rows {
		res.Items = append(res.Items, toItem(r))
	}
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
	s.mu.Lock()
	devs := s.devices
	s.mu.Unlock()
	switch {
	case devs == nil:
	case len(it.Devices) > 0:
		if err := devs.Drop(ctx, it.Devices); errors.Is(err, devices.ErrState) {
			return ErrBusy
		}
	case it.PhoneOnly:
		if err := dropUnfinished(ctx, devs, it.ID); err != nil {
			return err
		}
	}
	return s.q.BackupDelete(ctx, it.ID)
}

// dropUnfinished deletes what a copy of the phone that failed left. Without its row it would be listed as a finished one.
func dropUnfinished(ctx context.Context, devs Devices, id string) error {
	refs, err := devs.Taken(ctx, id)
	if errors.Is(err, devices.ErrNotFound) {
		return nil
	}
	if err != nil || len(refs) == 0 {
		return err
	}
	left := make([]BackupDeviceSnapshot, 0, len(refs))
	for _, ref := range refs {
		left = append(left, BackupDeviceSnapshot{Device: fleet.PhoneID, Ref: ref})
	}
	return devs.Drop(ctx, left)
}

// Prune keeps the newest copies of the phone made before updates and drops failed ones after 30 days.
func (s *Service) Prune(ctx context.Context, keep int) (int, error) {
	keep = max(keep, 1)
	done, err := s.q.BackupDone(ctx, int64(keep)+200)
	if err != nil {
		return 0, err
	}
	n := 0
	for i, r := range done {
		if i < keep {
			continue
		}
		if err := s.drop(ctx, toItem(r)); errors.Is(err, ErrBusy) {
			continue
		} else if err != nil {
			return n, err
		}
		n++
	}
	old, err := s.q.BackupFailedBefore(ctx, s.now().Add(-failedKeep).UnixMilli())
	if err != nil {
		return n, err
	}
	var kept []error
	for _, id := range old {
		it, err := s.Get(ctx, id)
		if err == nil {
			err = s.drop(ctx, it)
		}
		if err != nil {
			kept = append(kept, err)
			continue
		}
		n++
	}
	return n, errors.Join(kept...)
}

func (s *Service) Status(ctx context.Context, keep int) BackupStatus {
	st := BackupStatus{PhoneKeep: keep, Free: s.freeBytes()}
	if t, err := s.q.BackupTotals(ctx); err == nil {
		st.PhoneCount, st.PhoneBytes = int(t.N), t.Bytes
	}
	if n, err := s.q.BackupLastSize(ctx); err == nil && n > 0 {
		st.PhoneNeeded = fleet.CopyNeeds(n)
	}
	if w, err := s.q.BackupWeekly(ctx); err == nil && len(w) > 0 {
		st.PhoneDue = time.UnixMilli(w[0].CreatedAt).Add(weeklyEvery).Unix()
	}
	if s.weekly != nil {
		st.Weekly = s.weekly(ctx)
	}
	if at, err := s.q.BackupLastPhone(ctx); err == nil {
		st.PhoneCopy = at / 1000
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st.Running, st.DevicesReady = s.running, s.devices != nil
	if s.progress != nil {
		p := *s.progress
		st.Restoring = &p
	}
	if s.last != nil {
		l := *s.last
		st.LastRestore = &l
	}
	return st
}
