// Package stats counts how Popcan is used and sends it to popcan.app, never what is in it.
package stats

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/contracts/ingest"
	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	"github.com/popcan-app/popcan/internal/stats/statsdb"
)

// File lies beside the database and is in no backup: after a restore a day would go out twice and seq would go back.
const File = "stats.db"

// Quiet is how long a new server sends nothing.
const Quiet = 24 * time.Hour

const closeWait = 5 * time.Second

const (
	OffOwner  = "owner"
	OffServer = "server"
	OffLink   = "link"
)

var ErrGone = errors.New("stats: the file of the statistics cannot be used")

//go:embed migrations/*.sql
var migrations embed.FS

type Options struct {
	Now func() time.Time
	// Passed is the time since the start, whatever is done to the clock. It comes with the default of Now.
	Passed func() time.Duration
	// Off says that whoever started the server turned statistics off, and why: OffServer or OffLink.
	Off string
	Log *slog.Logger
	// Link carries what is sent; nil sends nothing.
	Link Link
	// Model is the ID under which popcan.app lists a model, false for one it does not list.
	Model func(ctx context.Context, name string) (string, bool)
	// About is what a batch says of the server.
	About func(ctx context.Context) ingest.Server
	// Choice keeps the owner's "off" in the backups too, so that a server that starts from one stays silent.
	Choice Choice
}

// Choice is the owner's "off" outside of the file of the statistics.
type Choice interface {
	Off(ctx context.Context) (bool, error)
	SetOff(ctx context.Context, off bool) error
}

// Service keeps the numbers. A nil one counts nothing and answers ErrGone.
type Service struct {
	o    Options
	db   *sql.DB
	q    *statsdb.Queries
	keys map[string]ingest.Key

	counting atomic.Bool
	wanted   atomic.Bool
	kick     chan struct{}

	// mu guards what is only in memory, so whoever counts never waits for the disk.
	mu   sync.Mutex
	wait pending
	once map[string]bool

	// work is held by every step that writes the file, before mu.
	work   sync.Mutex
	pruned string

	// switching lets one change of the switch run at a time. cut, under mu, ends the batch that is on its way.
	switching sync.Mutex
	cut       context.CancelFunc

	// sending has room for one: whoever talks to popcan.app. It also guards fails, soonAt and the last look at the clock.
	sending chan struct{}
	fails   int
	soonAt  time.Time
	looked  time.Time
	passed  time.Duration
}

func Open(ctx context.Context, path string, o Options) (*Service, error) {
	if o.Now == nil {
		start := time.Now()
		o.Now = time.Now
		o.Passed = func() time.Duration { return time.Since(start) }
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	dsn := "file::memory:"
	if path != ":memory:" {
		dsn = "file:" + (&url.URL{Path: path}).EscapedPath() + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(FULL)&_pragma=secure_delete(1)&_txlock=immediate"
	}
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrGone, err)
	}
	conn.SetMaxOpenConns(1)
	s := &Service{o: o, db: conn, q: statsdb.New(conn), keys: map[string]ingest.Key{}, kick: make(chan struct{}, 1), wait: newPending(), once: map[string]bool{}, sending: make(chan struct{}, 1)}
	s.looked = o.Now()
	for _, k := range ingest.Keys() {
		s.keys[k.Name] = k
	}
	if err := errors.Join(migrate(ctx, conn), s.begin(ctx)); err != nil {
		return nil, errors.Join(fmt.Errorf("%w: %w", ErrGone, err), conn.Close())
	}
	return s, nil
}

func migrate(ctx context.Context, conn *sql.DB) error {
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, conn, files, goose.WithLogger(goose.NopLogger()))
	if err != nil {
		return err
	}
	_, err = p.Up(ctx)
	return err
}

func newInstance() string { return "in_" + strings.ToLower(rand.Text()) }

func (s *Service) begin(ctx context.Context) error {
	if err := s.q.Begin(ctx, statsdb.BeginParams{Instance: newInstance(), BeganAt: s.o.Now().Unix()}); err != nil {
		return err
	}
	names, err := s.q.OnceNames(ctx)
	if err != nil {
		return err
	}
	for _, name := range names {
		s.once[name] = true
	}
	off, err := s.offByOwner(ctx)
	if err != nil {
		return err
	}
	if s.counting.Store(s.o.Off == "" && !off); s.counting.Load() {
		return nil
	}
	return s.level(ctx)
}

// offByOwner is true when either place says so: of the two one may come from an older backup, and silence is the safer mistake.
func (s *Service) offByOwner(ctx context.Context) (bool, error) {
	st, err := s.q.State(ctx)
	if err != nil || st.Enabled == 0 || s.o.Choice == nil {
		return st.Enabled == 0, err
	}
	return s.o.Choice.Off(ctx)
}

// level forgets what was counted and not sent, and keeps what a later batch of the same day has to be reckoned from.
func (s *Service) level(ctx context.Context) error {
	return s.tx(ctx, func(q *statsdb.Queries) error {
		return errors.Join(q.ForgetUnsent(ctx), q.LevelTotals(ctx), dropBatches(ctx, q))
	})
}

func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	ctx, stop := context.WithTimeout(context.Background(), closeWait)
	defer stop()
	return errors.Join(s.Flush(ctx), s.db.Close())
}

// Forget begins anew, as another installation. Only a reset of the whole server does that.
func (s *Service) Forget(ctx context.Context) error {
	if s == nil {
		return nil
	}
	return s.locked(func() error {
		err := s.tx(ctx, func(q *statsdb.Queries) error {
			return errors.Join(q.ForgetState(ctx), q.ForgetTotals(ctx), q.ForgetOnce(ctx), q.ForgetBatches(ctx), q.ForgetAllOwed(ctx),
				q.Begin(ctx, statsdb.BeginParams{Instance: newInstance(), BeganAt: s.o.Now().Unix()}))
		})
		if err != nil {
			return err
		}
		s.anew()
		s.wanted.Store(false)
		s.counting.Store(s.o.Off == "")
		return nil
	})
}

type StatsStatus struct {
	On       bool   `json:"on" doc:"Whether Popcan counts and sends"`
	Off      string `json:"off,omitempty" enum:"owner,server,link" doc:"Why not: owner, turned off here; server, whoever started the server turned statistics off; link, all of popcan.app is off. Only the first can be changed here"`
	FirstAt  int64  `json:"firstAt" doc:"Nothing is sent before this time, in Unix seconds"`
	SentAt   int64  `json:"sentAt,omitempty" doc:"When the last batch was sent"`
	ErasedAt int64  `json:"erasedAt,omitempty" doc:"When popcan.app last took the request to delete what was sent"`
	Erasing  bool   `json:"erasing" doc:"The owner asked to delete what was sent and popcan.app has not taken it yet"`
}

func (s *Service) Status(ctx context.Context) (StatsStatus, error) {
	if s == nil {
		return StatsStatus{}, ErrGone
	}
	st, err := s.q.State(ctx)
	if err != nil {
		return StatsStatus{}, err
	}
	sent, err := s.q.LastSent(ctx)
	if err != nil {
		return StatsStatus{}, err
	}
	owed, err := s.q.AllOwed(ctx)
	if err != nil {
		return StatsStatus{}, err
	}
	out := StatsStatus{Off: s.o.Off, FirstAt: st.BeganAt + int64(Quiet/time.Second), SentAt: sent, ErasedAt: st.ErasedAt, Erasing: erasing(st) || len(owed) > 0}
	if out.Off == "" {
		off, err := s.offByOwner(ctx)
		if err != nil {
			return StatsStatus{}, err
		}
		if off {
			out.Off = OffOwner
		}
	}
	out.On = out.Off == ""
	return out, nil
}

// Switch turns counting and sending on or off. It deletes nothing that was sent; what was not sent yet goes when it is
// turned off, so what comes after begins with the day it is turned on.
func (s *Service) Switch(ctx context.Context, on bool) error {
	if s == nil {
		return ErrGone
	}
	s.switching.Lock()
	defer s.switching.Unlock()
	if !on {
		s.counting.Store(false)
		s.wanted.Store(false)
		s.mu.Lock()
		if s.cut != nil {
			s.cut()
		}
		s.mu.Unlock()
	}
	if s.o.Choice != nil {
		if err := s.o.Choice.SetOff(ctx, !on); err != nil {
			return err
		}
	}
	enabled := int64(0)
	if on {
		enabled = 1
	}
	if _, err := s.change(ctx, func(st *statsdb.StatsState) { st.Enabled = enabled }); err != nil {
		return err
	}
	if on {
		s.counting.Store(s.o.Off == "")
		return nil
	}
	return s.locked(func() error {
		s.dropWaiting()
		return s.level(ctx)
	})
}

// StatsBatch is one batch as it left.
type StatsBatch struct {
	Seq    int64  `json:"seq"`
	SentAt int64  `json:"sentAt"`
	Body   string `json:"body" doc:"The batch letter for letter: JSON of contracts/ingest"`
}

type StatsSent struct {
	Items []StatsBatch `json:"items" doc:"The last batches that left, newest first"`
}

// Sent are the last batches popcan.app took, or may have taken before the owner turned statistics off.
func (s *Service) Sent(ctx context.Context) (StatsSent, error) {
	if s == nil {
		return StatsSent{}, ErrGone
	}
	rows, err := s.q.SentBatches(ctx, Kept)
	if err != nil {
		return StatsSent{}, err
	}
	out := StatsSent{Items: make([]StatsBatch, 0, len(rows))}
	for _, r := range rows {
		out.Items = append(out.Items, StatsBatch{Seq: r.Seq, SentAt: r.SentAt, Body: string(r.Body)})
	}
	return out, nil
}

// Renew makes the server another installation: its file is an older copy of one that went on elsewhere.
func (s *Service) Renew(ctx context.Context) error {
	if s == nil {
		return nil
	}
	return s.locked(func() error {
		err := s.tx(ctx, func(q *statsdb.Queries) error {
			st, err := q.State(ctx)
			if err != nil {
				return err
			}
			st.Instance = newInstance()
			return errors.Join(save(ctx, q, st), q.ForgetTotals(ctx), dropBatches(ctx, q))
		})
		if err == nil {
			s.dropWaiting()
		}
		return err
	})
}

// Rebooted notes the boot the machine is in and is true when the last one noted was another.
func (s *Service) Rebooted(ctx context.Context, boot string) (bool, error) {
	if s == nil || boot == "" {
		return false, nil
	}
	was := ""
	_, err := s.change(ctx, func(st *statsdb.StatsState) { was, st.Boot = st.Boot, boot })
	return err == nil && was != "" && was != boot, err
}
