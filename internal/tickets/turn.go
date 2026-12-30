package tickets

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/contracts/ingest"
	wire "github.com/popcan-app/contracts/tickets"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	every     = time.Minute
	readSoon  = 5 * time.Minute
	readDaily = day
	// atOnce leaves room below what an edge takes of one ID in a row.
	atOnce     = 8
	lastRetry  = time.Hour
	clockRetry = time.Hour
	longHold   = ingest.MaxRetryAfter * time.Second
)

// after is when something is sent again that was sent so many times.
func after(tries int64) time.Duration {
	switch tries {
	case 0:
		return 0
	case 1:
		return 15 * time.Minute
	case 2:
		return time.Hour
	case 3:
		return 6 * time.Hour
	}
	return day
}

func due(sentAt, tries int64, now time.Time) bool {
	return sentAt > now.Unix() || !now.Before(time.Unix(sentAt, 0).Add(after(tries)))
}

// Run writes and reads until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := s.Turn(ctx); err != nil && ctx.Err() == nil {
			s.o.Log.Warn("the letters to support wait", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kick:
		}
	}
}

type work struct {
	box     db.TicketBox
	letters []db.TicketLetterSinceRow
	fresh   []string
	open    bool
	wanted  bool
	stop    bool
}

func (w work) pending() []db.TicketLetterSinceRow {
	return slices.DeleteFunc(slices.Clone(w.letters), func(l db.TicketLetterSinceRow) bool { return l.Listed == 1 || l.Why != "" })
}

// soon says that something is on its way or an answer may come any time.
func (w work) soon() bool {
	return w.open || len(w.fresh) > 0 || w.box.Found == foundNone || w.box.Found == foundBroken || len(w.pending()) > 0
}

func (s *Service) see(ctx context.Context, now time.Time) (work, error) {
	var w work
	_, waiting := s.o.Link.Waiting(ctx)
	err := s.mine(ctx, func(q *db.Queries, b *db.TicketBox) error {
		mend(b, now)
		threads, err := q.TicketThreadList(ctx)
		if err != nil {
			return err
		}
		w.open = slices.ContainsFunc(threads, func(t db.TicketThread) bool { return isOpen(t.State) })
		if w.letters, err = q.TicketLetterSince(ctx, now.Add(-wire.LetterLifetime).Unix()); err != nil {
			return err
		}
		if w.fresh, err = q.TicketMessageNew(ctx, wire.MaxGot); err != nil {
			return err
		}
		w.wanted = w.open || waiting || len(w.letters) > 0
		switch {
		case !w.wanted:
			b.WantedAt = 0
		case b.WantedAt == 0:
			b.WantedAt = now.Unix()
		}
		gone, err := deleting(ctx, q, b.PopID)
		w.stop = gone || b.PopID == "" || b.Stopped != ""
		w.box = *b
		return err
	})
	return w, err
}

// mend forgets waits a clock that was changed left behind.
func mend(b *db.TicketBox, now time.Time) {
	last := now.Add(longHold + time.Hour).Unix()
	if b.LettersHold > last {
		b.LettersHold = 0
	}
	if b.BoxHold > last {
		b.BoxHold = 0
	}
	if b.WantedAt > now.Unix() {
		b.WantedAt = now.Unix()
	}
}

// Turn does what is due now: deletions of an ID, the box, then hello, receipt and letters.
func (s *Service) Turn(ctx context.Context) error {
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	case <-ctx.Done():
		return ctx.Err()
	}
	now := s.now()
	if now.Before(sane) || !s.o.Link.On(ctx) || s.o.Held(ctx) {
		return nil
	}
	if err := s.deletions(ctx, now); err != nil {
		return err
	}
	w, err := s.see(ctx, now)
	if err != nil || w.stop {
		return err
	}
	if s.readDue(ctx, w, now) {
		err := s.read(ctx, w.box.PopID, now)
		if err != nil {
			return ignoreOther(err)
		}
		if w, err = s.see(ctx, now); err != nil || w.stop {
			return err
		}
	}
	return ignoreOther(s.send(ctx, w, now))
}

func ignoreOther(err error) error {
	if errors.Is(err, errOtherID) {
		return nil
	}
	return err
}

func (s *Service) readDue(ctx context.Context, w work, now time.Time) bool {
	look := s.look.Load()
	b := w.box
	if now.Unix() < b.BoxHold {
		return false
	}
	revision, waiting := s.o.Link.Waiting(ctx)
	switch {
	case look && (w.wanted || b.ReadAt == 0), waiting && revision != b.Waited:
		return true
	case !w.wanted:
		return false
	case b.ReadAt == 0:
		return b.HelloAt > 0 || b.Revision > 0 || w.open || waiting
	}
	wait := readDaily
	if w.soon() {
		wait = readSoon
	}
	return b.ReadAt > now.Unix() || !now.Before(time.Unix(b.ReadAt, 0).Add(wait))
}

func (s *Service) read(ctx context.Context, popID string, now time.Time) error {
	s.look.Store(false)
	revision, _ := s.o.Link.Waiting(ctx)
	box, contents, ans, err := s.o.Link.Box(ctx, popID)
	opens := err == nil && ans.Status != 404 && ans.Error == ""
	var answered []string
	switch {
	case err != nil && !errors.Is(err, wire.ErrBox), ans.Error != "":
		return s.of(ctx, popID, func(_ *db.Queries, b *db.TicketBox) error {
			s.boxFails++
			b.BoxHold = s.refused(b, ans, s.boxFails, now)
			return nil
		})
	case err != nil:
		s.o.Log.Warn("the answers of support do not open", "err", err)
	}
	s.boxFails = 0
	err = s.of(ctx, popID, func(q *db.Queries, b *db.TicketBox) error {
		b.ReadAt, b.BoxHold, b.Waited, b.ClockWrong = now.Unix(), 0, revision, 0
		switch {
		case !opens && ans.Status == 404:
			b.Found = foundNone
		case !opens:
			b.Found = foundBroken
		case box.Revision < b.Revision:
			s.o.Log.Warn("an older box of support was refused")
			b.Found = foundBroken
		default:
			fresh := box.Revision > b.Revision
			b.Found, b.GoodAt, b.HelloAt, b.HelloTries = foundOK, now.Unix(), 0, 0
			b.Revision, b.ExpiresAt = box.Revision, box.ExpiresAt.Unix()
			if fresh {
				var err error
				answered, err = apply(ctx, q, b, contents, now)
				return err
			}
		}
		return nil
	})
	if err == nil && s.o.Answered != nil {
		for _, t := range answered {
			s.o.Answered(ctx, t)
		}
	}
	return err
}

// refused is until when nothing is asked, for an answer that is about the ID, the clock or the edge.
func (s *Service) refused(b *db.TicketBox, ans ingest.Answer, fails int, now time.Time) int64 {
	switch ans.Error {
	case ingest.KindMerged:
		b.Stopped = stoppedMerged
	case ingest.KindDeleted:
		b.Stopped = stoppedDeleted
	case ingest.KindClock:
		b.ClockWrong = 1
		return now.Add(clockRetry).Unix()
	case ingest.KindShape, ingest.KindTooLarge, ingest.KindSignature:
		return now.Add(clockRetry).Unix()
	}
	if b.Stopped != "" {
		s.o.Log.Info("popcan.app takes no letters of this ID any more", "code", string(ans.Error))
		return 0
	}
	return now.Add(pause(fails, ans.RetryAfter)).Unix()
}

func pause(fails int, retry time.Duration) time.Duration {
	if retry > 0 {
		return min(max(retry, every), longHold)
	}
	return min(every<<min(max(fails-1, 0), 10), lastRetry)
}

type outcome int

const (
	took outcome = iota
	// unsure is a request without an answer: it may have arrived.
	unsure
	waits
	refusedForGood
)

func (s *Service) post(ctx context.Context, popID string, l wire.Letter, now time.Time) (outcome, error) {
	ans, err := s.o.Link.Send(ctx, popID, l)
	if ctx.Err() != nil {
		return waits, ctx.Err()
	}
	if errors.Is(err, wire.ErrKey) {
		return waits, nil
	}
	if errors.Is(err, wire.ErrInvalid) || errors.Is(err, wire.ErrTooLarge) {
		return refusedForGood, nil
	}
	out := took
	switch {
	case err != nil:
		out = unsure
	case ans.Accepted:
	case ans.Error == ingest.KindShape, ans.Error == ingest.KindTooLarge, ans.Error == ingest.KindSignature:
		s.o.Log.Warn("popcan.app cannot read a letter to support", "kind", l.Kind, "ticket", wire.Number(l.Ticket), "code", string(ans.Error))
		out = refusedForGood
	default:
		out = waits
	}
	return out, s.of(ctx, popID, func(_ *db.Queries, b *db.TicketBox) error {
		switch out {
		case took:
			s.letterFails = 0
			b.LettersHold, b.ClockWrong = 0, 0
		case unsure, waits:
			s.letterFails++
			b.LettersHold = s.refused(b, ans, s.letterFails, now)
		}
		return nil
	})
}

func (s *Service) send(ctx context.Context, w work, now time.Time) error {
	b := w.box
	help := s.o.Link.Help(ctx)
	if now.Unix() < b.LettersHold || !w.wanted || help == nil || help.Key == nil || help.Key.Suite == "" {
		return nil
	}
	pending := w.pending()
	expired := b.Found == foundOK && b.ExpiresAt <= now.Unix()
	if (b.Found == foundNone || b.Found == foundBroken || expired || b.Found == "" && len(pending) > 0) && due(b.HelloAt, b.HelloTries, now) {
		public, err := s.o.Link.Public(ctx, b.PopID)
		if err != nil {
			return err
		}
		went, err := s.post(ctx, b.PopID, wire.Letter{V: wire.Version, ID: wire.NewID(), Kind: wire.KindHello, At: now, Public: public}, now)
		if err != nil {
			return err
		}
		if went == took || went == refusedForGood {
			if err := s.of(ctx, b.PopID, func(_ *db.Queries, b *db.TicketBox) error {
				b.HelloAt, b.HelloTries = now.Unix(), b.HelloTries+1
				return nil
			}); err != nil {
				return err
			}
		}
		if went != took {
			return nil
		}
	}
	if len(w.fresh) > 0 && due(b.ReceiptAt, b.ReceiptTries, now) {
		went, err := s.post(ctx, b.PopID, wire.Letter{V: wire.Version, ID: wire.NewID(), Kind: wire.KindReceipt, At: now, Got: w.fresh}, now)
		if err != nil {
			return err
		}
		if went == took || went == refusedForGood {
			if err := s.of(ctx, b.PopID, func(_ *db.Queries, b *db.TicketBox) error {
				b.ReceiptAt, b.ReceiptTries = now.Unix(), b.ReceiptTries+1
				return nil
			}); err != nil {
				return err
			}
		}
		if went == waits || went == unsure {
			return nil
		}
	}
	return s.letters(ctx, b.PopID, pending, now)
}

func (s *Service) letters(ctx context.Context, popID string, pending []db.TicketLetterSinceRow, now time.Time) error {
	pending = slices.DeleteFunc(pending, func(l db.TicketLetterSinceRow) bool {
		return !due(l.SentAt, l.Tries, now) || l.SentAt > 0 && l.At > now.Unix()
	})
	slices.SortStableFunc(pending, func(a, b db.TicketLetterSinceRow) int {
		return cmp.Or(cmp.Compare(bit(a.SentAt > 0), bit(b.SentAt > 0)), cmp.Compare(a.At, b.At))
	})
	for _, p := range pending[:min(len(pending), atOnce)] {
		row, err := s.o.Store.Q.TicketLetterGet(ctx, p.ID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		// A letter nobody has seen may still get the right time, after a clock that was ahead.
		if row.SentAt == 0 {
			row.At = min(row.At, now.Unix())
		}
		l, err := letterOf(row)
		if err != nil {
			return err
		}
		went, err := s.post(ctx, popID, l, now)
		if err != nil {
			return err
		}
		err = s.of(ctx, popID, func(q *db.Queries, _ *db.TicketBox) error {
			switch went {
			case took:
				return q.TicketLetterSent(ctx, db.TicketLetterSentParams{At: row.At, SentAt: now.Unix(), Tries: row.Tries + 1, ID: row.ID})
			case unsure:
				return q.TicketLetterSent(ctx, db.TicketLetterSentParams{At: row.At, SentAt: max(row.SentAt, now.Unix()), Tries: row.Tries, ID: row.ID})
			case refusedForGood:
				return q.TicketLetterMark(ctx, db.TicketLetterMarkParams{Why: notTaken, Tries: row.Tries, ID: row.ID})
			}
			return nil
		})
		if err != nil || went == waits || went == unsure {
			return err
		}
	}
	return nil
}

func letterOf(row db.TicketLetter) (wire.Letter, error) {
	l := wire.Letter{V: wire.Version, ID: row.ID, Kind: row.Kind, At: time.Unix(row.At, 0).UTC(), Ticket: row.Ticket, Topic: row.Topic, Text: row.Text}
	if row.About != "" {
		if err := json.Unmarshal([]byte(row.About), &l.About); err != nil {
			return wire.Letter{}, err
		}
	}
	return l, nil
}

// deletions asks again for every ID the owner wants gone, until an edge says that it is.
func (s *Service) deletions(ctx context.Context, now time.Time) error {
	rows, err := s.o.Store.Q.LinkDeletionList(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if hold := r.Hold; now.Unix() < hold && hold <= now.Add(longHold+time.Hour).Unix() || !due(r.SentAt, r.Tries, now) {
			continue
		}
		ans, err := s.o.Link.DeleteID(ctx, r.PopID)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch {
		case err == nil && (ans.Error == ingest.KindDeleted || ans.Error == ingest.KindMerged):
			err = s.gone(ctx, r.PopID, ans.Error)
		case err == nil && ans.Accepted:
			s.deleteFails = 0
			err = s.o.Store.Q.LinkDeletionTried(ctx, db.LinkDeletionTriedParams{SentAt: now.Unix(), Tries: r.Tries + 1, PopID: r.PopID})
		default:
			s.deleteFails++
			err = s.o.Store.Q.LinkDeletionTried(ctx, db.LinkDeletionTriedParams{
				SentAt: r.SentAt, Tries: r.Tries, Hold: now.Add(pause(s.deleteFails, ans.RetryAfter)).Unix(), PopID: r.PopID,
			})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) gone(ctx context.Context, popID string, kind ingest.ErrorKind) error {
	err := s.of(ctx, popID, func(q *db.Queries, b *db.TicketBox) error {
		*b = db.TicketBox{Slot: b.Slot, PopID: popID, Stopped: stoppedDeleted}
		if kind == ingest.KindMerged {
			b.Stopped = stoppedMerged
		}
		return clearAll(ctx, q)
	})
	if err := ignoreOther(err); err != nil {
		return err
	}
	return s.o.Link.Deleted(ctx, popID)
}
