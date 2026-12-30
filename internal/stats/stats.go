// Package stats counts how Popcan is used and will send it to popcan.app, never what is in it.
package stats

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strings"
	"time"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	"github.com/popcan-app/popcan/internal/stats/statsdb"
)

// File lies beside the database and is in no backup: after a restore a day would go out twice and seq would go back.
const File = "stats.db"

// Quiet is how long a new server sends nothing.
const Quiet = 24 * time.Hour

const (
	OffOwner  = "owner"
	OffServer = "server"
	OffLink   = "link"
)

var (
	ErrNotBuilt = errors.New("stats: not built yet")
	ErrGone     = errors.New("stats: the file of the statistics cannot be used")
)

//go:embed migrations/*.sql
var migrations embed.FS

type Options struct {
	Now func() time.Time
	// Off says that whoever started the server turned statistics off, and why: OffServer or OffLink.
	Off string
}

// Service keeps the numbers. A nil one counts nothing and answers ErrGone.
type Service struct {
	o  Options
	db *sql.DB
	q  *statsdb.Queries
}

func Open(ctx context.Context, path string, o Options) (*Service, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	dsn := "file::memory:"
	if path != ":memory:" {
		dsn = "file:" + (&url.URL{Path: path}).EscapedPath() + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=secure_delete(1)&_txlock=immediate"
	}
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrGone, err)
	}
	conn.SetMaxOpenConns(1)
	s := &Service{o: o, db: conn, q: statsdb.New(conn)}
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
	return s.q.Begin(ctx, statsdb.BeginParams{Instance: newInstance(), BeganAt: s.o.Now().Unix()})
}

func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	return s.db.Close()
}

// Forget begins anew, as another installation. Only a reset of the whole server does that.
func (s *Service) Forget(ctx context.Context) error {
	if s == nil {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	if err := errors.Join(q.ForgetState(ctx), q.ForgetTotals(ctx), q.ForgetOnce(ctx), q.ForgetBatches(ctx),
		q.Begin(ctx, statsdb.BeginParams{Instance: newInstance(), BeganAt: s.o.Now().Unix()})); err != nil {
		return err
	}
	return tx.Commit()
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
	out := StatsStatus{Off: s.o.Off, FirstAt: st.BeganAt + int64(Quiet/time.Second), SentAt: sent, ErasedAt: st.ErasedAt, Erasing: st.EraseAskedAt > st.ErasedAt}
	if out.Off == "" && st.Enabled == 0 {
		out.Off = OffOwner
	}
	out.On = out.Off == ""
	return out, nil
}

// Switch turns counting and sending on or off. It deletes nothing that was sent.
func (s *Service) Switch(context.Context, bool) error { return ErrNotBuilt }

// StatsBatch is one batch as it left.
type StatsBatch struct {
	Seq    int64  `json:"seq"`
	SentAt int64  `json:"sentAt"`
	Body   string `json:"body" doc:"The batch letter for letter: JSON of contracts/ingest"`
}

type StatsSent struct {
	Items []StatsBatch `json:"items" doc:"The last batches popcan.app took, newest first"`
}

func (s *Service) Sent(context.Context) (StatsSent, error) { return StatsSent{}, ErrNotBuilt }

// Erase asks popcan.app to delete what this ID has sent. What it did not take yet is asked again by Run.
func (s *Service) Erase(context.Context) error { return ErrNotBuilt }
