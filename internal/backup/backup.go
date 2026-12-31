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

// Service is what every backup shares: the data folder, the turn for work on this server, those of the places elsewhere,
// and what goes on in the background.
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
	kept    *keeping
	changed chan struct{}
	lanes
	closed bool
	bg     sync.WaitGroup
	rename func(from, to string) error
	sync   func(path string) error
	life   context.Context //nolint:containedctx // what runs in the background ends with the service
	stop   context.CancelFunc
	free   func() (int64, error)
}

func New(sqldb *sql.DB, q *db.Queries, dataDir string, now func() time.Time) *Service {
	life, stop := context.WithCancel(context.Background())
	return &Service{changed: make(chan struct{}), lanes: newLanes(), life: life, stop: stop, db: sqldb, q: q, data: dataDir, now: now, rename: os.Rename, sync: syncPath}
}

func (s *Service) Wait() { s.bg.Wait() }

// Close cuts off what still runs in the background and waits for it.
func (s *Service) Close() error {
	s.stop()
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.bg.Wait()
	return nil
}

// spawn runs f in the background unless the service has ended.
func (s *Service) spawn(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.bg.Go(f)
	}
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
	s.await(ctx, shortWork, func() bool { return !s.running || !s.short })
	mine, _ := ctx.Value(keepingKey{}).(*keeping)
	if s.running || s.kept != nil && s.kept != mine {
		return ErrBusy
	}
	s.running = true
	return nil
}

type (
	keepingKey struct{}
	keeping    struct{ _ byte }
)

// keepTurn lets no other work take the turn until leave, once what goes on now is over. The first who keeps it has it.
func (s *Service) keepTurn(ctx context.Context) (context.Context, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kept != nil {
		return ctx, func() {}
	}
	s.kept = &keeping{}
	return context.WithValue(ctx, keepingKey{}, s.kept), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.kept = nil
		s.tell()
	}
}

// shortTurn takes the turn for a piece nobody asked for, unless somebody waits.
func (s *Service) shortTurn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running || s.queue > 0 || s.kept != nil {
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

func (s *Service) end() {
	s.mu.Lock()
	s.running, s.short, s.still = false, false, false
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
