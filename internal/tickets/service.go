// Package tickets writes letters to the support of popcan.app and keeps what came back.
package tickets

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/ingest"
	wire "github.com/popcan-app/contracts/tickets"

	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// Watched is how many of the newest letters a box has to list even after an older one did.
	Watched = 50

	day = 24 * time.Hour

	// sending is a talk no box has shown yet, lost one that popcan.app no longer has. Both words are only of this server.
	sending = "sending"
	lost    = "lost"
	// notTaken is why a letter ended that an edge cannot read.
	notTaken = "edge"

	foundOK     = "ok"
	foundNone   = "none"
	foundBroken = "broken"

	stoppedMerged  = "merged"
	stoppedDeleted = "deleted"
)

// Reasons why nothing can be written, beside those of the contract.
const (
	WhyOff      = "off"
	WhyNoID     = "no-id"
	WhyMerged   = "merged"
	WhyDeleting = "deleting"
	WhyRemoved  = "removed"
	WhyNoKey    = "no-key"
	WhyUpdate   = "update"
)

// sane is before any Popcan that writes letters: a clock that shows less was never set.
var sane = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

var (
	ErrNotFound = errors.New("tickets: no such talk")
	ErrEmpty    = errors.New("tickets: nothing to send")
	ErrTooLong  = errors.New("tickets: the text is too long")
	ErrInput    = errors.New("tickets: invalid input")

	errOtherID = errors.New("tickets: this server has another popcan.app ID by now")
)

// RefusedError says why a text cannot be written now.
type RefusedError struct{ Why string }

func (e *RefusedError) Error() string { return "tickets: nothing can be written now (" + e.Why + ")" }

// Link is popcan.app. An error of Send, Box and DeleteID means that nobody gave an answer that can be read, but for
// wire.ErrBox, a box that does not open.
type Link interface {
	On(ctx context.Context) bool
	Help(ctx context.Context) *bundle.Help
	Waiting(ctx context.Context) (revision int64, waiting bool)
	Public(ctx context.Context, popID string) ([]byte, error)
	Fits(ctx context.Context, popID string, l wire.Letter) error
	Send(ctx context.Context, popID string, l wire.Letter) (ingest.Answer, error)
	Box(ctx context.Context, popID string) (wire.Box, wire.Contents, ingest.Answer, error)
	DeleteID(ctx context.Context, popID string) (ingest.Answer, error)
	Deleted(ctx context.Context, popID string) error
}

type Options struct {
	Store *store.Store
	Link  Link
	// Held is true while a server made from a backup waits for the owner's word whether it is the main one.
	Held func(context.Context) bool
	// Unseen is told the talk with the newest message the owner has not seen, or nothing when there is none: after
	// messages came, and after some were seen or erased.
	Unseen func(ctx context.Context, ticket string, came bool)
	// Checks are what this server found about a topic. Nothing of it leaves but what the owner puts into a letter.
	Checks  func(ctx context.Context, topic string) []TicketFinding
	Version string
	Now     func() time.Time
	Log     *slog.Logger
}

type Service struct {
	o Options

	turn chan struct{}
	kick chan struct{}
	look atomic.Bool

	mu     sync.Mutex
	looked time.Time

	telling sync.Mutex

	// Only a turn uses these.
	letterFails, boxFails, deleteFails int
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Held == nil {
		o.Held = func(context.Context) bool { return false }
	}
	return &Service{o: o, turn: make(chan struct{}, 1), kick: make(chan struct{}, 1)}
}

func (s *Service) now() time.Time { return s.o.Now().UTC().Truncate(time.Second) }

func (s *Service) wake() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// mine runs f in one transaction with the row of the box, after everything that belongs to another ID was erased.
func (s *Service) mine(ctx context.Context, f func(*db.Queries, *db.TicketBox) error) error {
	return s.o.Store.Tx(ctx, func(q *db.Queries) error {
		b, err := q.TicketBoxGet(ctx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		ident, err := q.LinkIdentityGet(ctx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		was := b
		if b.PopID != ident.PopID {
			if err := clearAll(ctx, q); err != nil {
				return err
			}
			b = db.TicketBox{Slot: was.Slot, PopID: ident.PopID}
		}
		if f != nil {
			if err := f(q, &b); err != nil {
				return err
			}
		}
		if b == was {
			return nil
		}
		return q.TicketBoxPut(ctx, db.TicketBoxPutParams{
			PopID: b.PopID, Revision: b.Revision, ExpiresAt: b.ExpiresAt, Found: b.Found, ReadAt: b.ReadAt, GoodAt: b.GoodAt,
			WantedAt: b.WantedAt, Waited: b.Waited, HelloAt: b.HelloAt, HelloTries: b.HelloTries, ReceiptAt: b.ReceiptAt,
			ReceiptTries: b.ReceiptTries, LettersHold: b.LettersHold, BoxHold: b.BoxHold, ClockWrong: b.ClockWrong, Stopped: b.Stopped,
		})
	})
}

// of is mine for what was asked or answered under one ID.
func (s *Service) of(ctx context.Context, popID string, f func(*db.Queries, *db.TicketBox) error) error {
	return s.mine(ctx, func(q *db.Queries, b *db.TicketBox) error {
		if b.PopID != popID {
			return errOtherID
		}
		return f(q, b)
	})
}

func clearAll(ctx context.Context, q *db.Queries) error {
	return errors.Join(q.TicketThreadsClear(ctx), q.TicketLettersClear(ctx), q.TicketMessagesClear(ctx), q.TicketDraftClear(ctx))
}

// IDChanged erases what belongs to an ID this server no longer has.
func (s *Service) IDChanged(ctx context.Context) {
	if err := s.mine(ctx, nil); err != nil {
		s.o.Log.Warn("the letters to support of an earlier popcan.app ID were not erased yet", "err", err)
	}
	s.tell(ctx, false)
	s.wake()
}

// tell reads and tells in one go, so that an answer and the owner who reads it never leave the wrong word behind.
func (s *Service) tell(ctx context.Context, came bool) {
	if s.o.Unseen == nil {
		return
	}
	s.telling.Lock()
	defer s.telling.Unlock()
	a, err := s.all(ctx, nil)
	if err != nil {
		s.o.Log.Warn("the owner is not told about the answers of support", "err", err)
		return
	}
	ticket := ""
	for _, m := range a.messages {
		if m.Seen == 0 {
			ticket = m.Ticket
		}
	}
	s.o.Unseen(ctx, ticket, came)
}

// Look asks for the answers now, for somebody who opened Help. It comes at most once a minute.
func (s *Service) Look() {
	now := s.o.Now()
	s.mu.Lock()
	ago := now.Sub(s.looked)
	soon := !s.looked.IsZero() && ago >= 0 && ago < every
	if !soon {
		s.looked = now
	}
	s.mu.Unlock()
	if soon {
		return
	}
	s.look.Store(true)
	s.wake()
}

func deleting(ctx context.Context, q *db.Queries, popID string) (bool, error) {
	_, err := q.LinkDeletionGet(ctx, popID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func isOpen(state string) bool {
	return state == wire.StateWaitsUs || state == wire.StateWaitsYou || state == ""
}

func bit(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
