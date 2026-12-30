package tickets

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/contracts/bundle"
	wire "github.com/popcan-app/contracts/tickets"

	"github.com/popcan-app/popcan/internal/store/db"
)

// apply takes a newer box over and answers in which talks it had messages this server did not have.
func apply(ctx context.Context, q *db.Queries, b *db.TicketBox, c wire.Contents, now time.Time) ([]string, error) {
	letters, err := q.TicketLetterSince(ctx, now.Add(-wire.LetterLifetime).Unix())
	if err != nil {
		return nil, err
	}
	if err := markLetters(ctx, q, letters, c.Got); err != nil {
		return nil, err
	}
	was, err := q.TicketMessageList(ctx)
	if err != nil {
		return nil, err
	}
	held := map[string]int64{}
	for _, m := range was {
		held[m.ID] = m.New
	}
	var answered []string
	shown, fresh, anew := map[string]bool{}, map[string]bool{}, false
	for _, t := range c.Threads {
		shown[t.Ticket] = true
		kept, err := putThread(ctx, q, t, now)
		if err != nil {
			return nil, err
		}
		if !kept {
			continue
		}
		for _, m := range t.Messages {
			before, known := held[m.ID]
			if !known {
				if _, err := q.TicketMessageAdd(ctx, db.TicketMessageAddParams{ID: m.ID, Ticket: t.Ticket, Text: m.Text, At: m.At.Unix(), New: bit(m.New)}); err != nil {
					return nil, err
				}
				if !slices.Contains(answered, t.Ticket) {
					answered = append(answered, t.Ticket)
				}
			}
			if m.New {
				fresh[m.ID] = true
				anew = anew || before == 0
			}
		}
	}
	for id, isNew := range held {
		if want := bit(fresh[id]); want != isNew {
			if err := q.TicketMessageMark(ctx, db.TicketMessageMarkParams{New: want, ID: id}); err != nil {
				return nil, err
			}
		}
	}
	if anew || len(fresh) == 0 {
		b.ReceiptAt, b.ReceiptTries = 0, 0
	}
	if len(c.Threads) == wire.MaxThreads {
		return answered, nil
	}
	return answered, closeLost(ctx, q, letters, shown, now)
}

// markLetters notes what popcan.app has. One of the newest letters that an earlier box listed and this one does not is lost
// there and goes out again.
func markLetters(ctx context.Context, q *db.Queries, letters []db.TicketLetterSinceRow, got []wire.Got) error {
	listed := map[string]string{}
	for _, g := range got {
		listed[g.ID] = g.Why
	}
	for i, l := range letters {
		why, ok := listed[l.ID]
		var err error
		switch {
		case l.Why != "":
		case ok && (l.Listed == 0 || why != ""):
			err = q.TicketLetterMark(ctx, db.TicketLetterMarkParams{Listed: 1, Why: why, ID: l.ID})
		case !ok && l.Listed == 1 && i < Watched:
			err = q.TicketLetterMark(ctx, db.TicketLetterMarkParams{Listed: 0, ID: l.ID})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// putThread is false for a talk whose messages are not kept.
func putThread(ctx context.Context, q *db.Queries, t wire.Thread, now time.Time) (bool, error) {
	was, err := q.TicketThreadGet(ctx, t.Ticket)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	known := err == nil
	if known && was.State == wire.StateDeleted && was.ClosedBy == wire.ByYou {
		return false, nil
	}
	put := db.TicketThreadPutParams{
		Ticket: t.Ticket, Ours: bit(t.Ours), Topic: t.Topic, State: t.State, ClosedBy: t.ClosedBy, Said: int64(t.Said), ReadAt: was.ReadAt,
	}
	if !t.ReopenUntil.IsZero() {
		put.ReopenUntil = t.ReopenUntil.Unix()
	}
	ended := t.State == wire.StateClosed || t.State == wire.StateDeleted
	switch {
	case !ended:
	case known && was.State == t.State && was.ClosedBy != lost && was.ReopenUntil == put.ReopenUntil:
		put.ClosedAt = was.ClosedAt
	case put.ReopenUntil > 0:
		put.ClosedAt = t.ReopenUntil.Add(-bundle.ReopenFor).Unix()
	default:
		put.ClosedAt = now.Unix()
	}
	if t.State != wire.StateDeleted {
		return true, q.TicketThreadPut(ctx, put)
	}
	if known {
		put.Topic, put.Said = was.Topic, was.Said
	}
	if t.ClosedBy == wire.ByYou {
		err = erase(ctx, q, t.Ticket)
	}
	return false, errors.Join(err, q.TicketThreadPut(ctx, put))
}

func erase(ctx context.Context, q *db.Queries, ticket string) error {
	return errors.Join(q.TicketLetterErase(ctx, ticket), q.TicketMessageErase(ctx, ticket))
}

// closeLost ends the open talks popcan.app no longer has, once none of their texts can bring them back.
func closeLost(ctx context.Context, q *db.Queries, letters []db.TicketLetterSinceRow, shown map[string]bool, now time.Time) error {
	threads, err := q.TicketThreadList(ctx)
	if err != nil {
		return err
	}
	for _, t := range threads {
		if !isOpen(t.State) || shown[t.Ticket] || slices.ContainsFunc(letters, func(l db.TicketLetterSinceRow) bool {
			return l.Ticket == t.Ticket && l.Kind == wire.KindText && l.Why == ""
		}) {
			continue
		}
		err := q.TicketThreadPut(ctx, db.TicketThreadPutParams{
			Ticket: t.Ticket, Ours: t.Ours, Topic: t.Topic, State: wire.StateClosed, ClosedBy: lost, ClosedAt: now.Unix(), Said: t.Said, ReadAt: t.ReadAt,
		})
		if err != nil {
			return err
		}
	}
	return nil
}
