package backup

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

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

	shortWork = 20 * time.Second
	// cutWork is longer than a run of the engine gets to stop.
	cutWork = 40 * time.Second

	weeklyEvery = 6 * 24 * time.Hour
	failedKeep  = 30 * 24 * time.Hour
)

type BackupWeeklyTry struct {
	At     int64  `json:"at"`
	Status string `json:"status" enum:"done,nothing,skipped,failed,late"`
	Code   string `json:"code,omitempty" doc:"no-space, busy, phone-off, slow-start, unsupported, timeout or error"`
}

// Service is what every backup shares: the data folder, the one turn for work, and what goes on in the background.
type Service struct {
	db      *sql.DB
	q       *db.Queries
	data    string
	now     func() time.Time
	mu      sync.Mutex
	running bool
	// short is work without a name in the status, queue how many wait for its end.
	short   bool
	queue   int
	changed chan struct{}
	// cut ends work on a place elsewhere, which begins again later. ending says that it was used.
	cut    func()
	ending bool
	bg     sync.WaitGroup
	rename func(from, to string) error
	sync   func(path string) error
	life   context.Context //nolint:containedctx // what runs in the background ends with the service
	stop   context.CancelFunc
	free   func() (int64, error)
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

func (s *Service) staging() string { return filepath.Join(s.data, dirStaging) }

// turn takes the turn for work. It waits a little for a short piece that has no name in the status, since the caller
// could not know of it, and answers ErrBusy for any other.
func (s *Service) turn(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue++
	defer func() { s.queue-- }()
	wait := shortWork
	if s.ending {
		wait = cutWork
	}
	late := time.NewTimer(wait)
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
		return ErrBusy
	}
	s.running = true
	return nil
}

// first is turn for work that must not wait for a slow place: it cuts off what goes on there.
func (s *Service) first(ctx context.Context) error {
	s.mu.Lock()
	if s.running && s.cut != nil {
		s.cut()
		s.short, s.ending, s.cut = true, true, nil
	}
	s.mu.Unlock()
	return s.turn(ctx)
}

func (s *Service) cuttable(cut func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cut = cut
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
	if s.ending {
		return
	}
	s.short = false
	s.tell()
}

// tell wakes who waits in turn. The caller holds the lock.
func (s *Service) tell() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Service) end() {
	s.mu.Lock()
	s.running, s.short, s.ending, s.cut = false, false, false, nil
	s.tell()
	s.mu.Unlock()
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
