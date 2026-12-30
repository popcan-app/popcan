package stats

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/popcan-app/contracts/ingest"
	"github.com/popcan-app/contracts/sign"

	"github.com/popcan-app/popcan/internal/stats/statsdb"
)

const (
	// Kept is how many batches the owner can look at.
	Kept = 30

	achievements = "achievements"

	every      = time.Minute
	soonAgain  = time.Hour
	firstRetry = 5 * time.Minute
	lastRetry  = 6 * time.Hour
	longHold   = ingest.MaxRetryAfter * time.Second
	day        = 24 * time.Hour
	// batchesAtOnce is enough for every day popcan.app takes.
	batchesAtOnce = ingest.MaxPastDays/ingest.MaxDays + 2
)

// sane is before any Popcan that counts: a clock that shows less was never set.
var sane = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

var (
	ErrNoID   = errors.New("stats: this server has no popcan.app ID")
	ErrOff    = errors.New("stats: popcan.app is switched off")
	ErrMerged = errors.New("stats: this popcan.app ID was merged into another")
)

// Link carries what is sent. An error means that popcan.app gave no answer that can be read.
type Link interface {
	// PopID is the ID of this server, false while there is none or popcan.app is off.
	PopID(ctx context.Context) (string, bool)
	// SendBatch fails when the server has another ID by now. EraseStatistics works for an earlier one too as long as Owes
	// says yes, and answers ErrNoID when nobody can sign for it.
	SendBatch(ctx context.Context, popID string, body []byte, at time.Time) (ingest.Answer, error)
	EraseStatistics(ctx context.Context, popID string, at time.Time) (ingest.Answer, error)
	// Settle forgets the words of earlier IDs for which nothing is owed any more.
	Settle(ctx context.Context) error
}

// Run sends once a day and when SendSoon was called, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	if s == nil {
		return
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := s.Turn(ctx); err != nil && ctx.Err() == nil {
			s.o.Log.Warn("the statistics for popcan.app wait", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kick:
		}
	}
}

// SendSoon asks for a batch with the present day in it, for a reward that waits for it. It comes at most once an hour.
func (s *Service) SendSoon() {
	if s == nil || !s.counting.Load() {
		return
	}
	s.wanted.Store(true)
	s.wake()
}

func (s *Service) wake() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Service) enter(ctx context.Context) error {
	select {
	case s.sending <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) leave() { <-s.sending }

// Turn does what is due now: the deletion the owner asked for, a batch that waits, new ones.
func (s *Service) Turn(ctx context.Context) error {
	if s == nil || s.o.Link == nil || s.o.Off == OffLink {
		return nil
	}
	if err := s.enter(ctx); err != nil {
		return err
	}
	defer s.leave()
	now := s.o.Now()
	if now.Before(sane) {
		return nil
	}
	jump := s.jumped(now)
	st, err := s.change(ctx, func(st *statsdb.StatsState) {
		if jump > 0 && now.Add(-jump).Before(time.Unix(st.BeganAt, 0).Add(Quiet)) {
			st.BeganAt += int64(jump / time.Second)
		}
		mend(st, now)
	})
	if err != nil {
		return err
	}
	popID, ok := s.o.Link.PopID(ctx)
	if st, err = s.adopt(ctx, popID); err != nil {
		return err
	}
	if err := s.eraseOwed(ctx); err != nil {
		s.o.Log.Warn("the deletion of the statistics of an earlier popcan.app ID waits", "err", err)
	}
	if !ok {
		return nil
	}
	if now.Unix() < st.HoldUntil {
		return nil
	}
	if erasing(st) {
		if done, err := s.erase(ctx, popID); err != nil || !done {
			return err
		}
	}
	if !s.counting.Load() || st.StoppedFor == popID || now.Before(time.Unix(st.BeganAt, 0).Add(Quiet)) {
		return nil
	}
	return s.batches(ctx, popID)
}

func (s *Service) batches(ctx context.Context, popID string) error {
	soon := s.wanted.Load() && !s.justSent()
	for range batchesAtOnce {
		b, err := s.q.WaitingBatch(ctx)
		if err == nil {
			var left bool
			if b, left, err = s.trim(ctx, b); err == nil && !left {
				err = sql.ErrNoRows
			}
		}
		if errors.Is(err, sql.ErrNoRows) {
			st, err := s.q.State(ctx)
			if err != nil {
				return err
			}
			due := s.o.Now().Unix() >= st.NextAt
			if !soon && !due {
				return nil
			}
			err = s.locked(func() error {
				if !s.counting.Load() {
					return errNothing
				}
				if err := s.flush(ctx); err != nil {
					return err
				}
				return s.prepare(ctx, soon)
			})
			if errors.Is(err, errNothing) {
				return s.done(ctx, due, soon)
			}
			if err != nil {
				_, _ = s.change(ctx, func(st *statsdb.StatsState) { st.HoldUntil = s.o.Now().Add(lastRetry).Unix() })
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if went, err := s.send(ctx, popID, b); err != nil || !went {
			return err
		}
	}
	return nil
}

// justSent keeps openings of a page from telling at which hour something happened.
func (s *Service) justSent() bool {
	ago := s.o.Now().Sub(s.soonAt)
	return !s.soonAt.IsZero() && ago >= 0 && ago < soonAgain
}

func (s *Service) done(ctx context.Context, due, soon bool) error {
	if soon {
		s.wanted.Store(false)
		s.soonAt = s.o.Now()
	}
	if !due {
		return nil
	}
	_, err := s.change(ctx, func(st *statsdb.StatsState) { st.NextAt = tomorrow(s.o.Now()) })
	return err
}

// tomorrow is a random minute of the next day in UTC.
func tomorrow(now time.Time) int64 {
	return startOfDay(now).Add(day).Add(time.Duration(rand.Int64N(int64(day/time.Minute))) * time.Minute).Unix() //nolint:gosec // spreads requests, hides nothing
}

// trim takes the days out of a batch that got too old for popcan.app while it waited, false when none is left. The number
// stays: when the batch did arrive once, popcan.app passes over this one too.
func (s *Service) trim(ctx context.Context, b statsdb.StatsBatch) (statsdb.StatsBatch, bool, error) {
	got, _, err := ingest.Decode(b.Body)
	if err != nil {
		return b, false, s.locked(func() error { return s.q.ForgetWaiting(ctx) })
	}
	days := len(got.Days)
	oldest := dayOf(s.o.Now().AddDate(0, 0, -ingest.MaxPastDays))
	got.Days = slices.DeleteFunc(got.Days, func(d ingest.Day) bool { return d.Date < oldest })
	switch len(got.Days) {
	case days:
		return b, true, nil
	case 0:
		return b, false, s.locked(func() error { return s.q.ForgetWaiting(ctx) })
	}
	if b.Body, err = json.Marshal(got); err != nil {
		return b, false, err
	}
	return b, true, s.locked(func() error {
		return s.q.PutBody(ctx, statsdb.PutBodyParams{Body: b.Body, Seq: b.Seq})
	})
}

// send is true when the batch is off the list and the next one may go.
func (s *Service) send(ctx context.Context, popID string, b statsdb.StatsBatch) (bool, error) {
	st, err := s.q.State(ctx)
	if err != nil {
		return false, err
	}
	if !s.counting.Load() {
		return false, nil
	}
	at := time.Unix(max(s.o.Now().Unix(), st.ErasedAt+1), 0)
	way, end := context.WithCancel(ctx)
	defer end()
	s.mu.Lock()
	s.cut = end
	s.mu.Unlock()
	on := false
	err = s.locked(func() error {
		if on = s.counting.Load(); !on {
			return nil
		}
		return s.q.PutTried(ctx, statsdb.PutTriedParams{TriedAt: at.Unix(), Seq: b.Seq})
	})
	if err != nil || !on {
		return false, err
	}
	ans, err := s.o.Link.SendBatch(way, popID, b.Body, at)
	s.mu.Lock()
	s.cut = nil
	s.mu.Unlock()
	if err != nil {
		if ctx.Err() == nil {
			s.o.Log.Info("popcan.app did not take the statistics, they go out later", "err", err)
		}
		return false, s.retry(ctx, at, 0)
	}
	if !ans.Accepted {
		err := s.locked(func() error { return s.q.PutTried(ctx, statsdb.PutTriedParams{Seq: b.Seq}) })
		return false, errors.Join(err, s.refused(ctx, popID, ans))
	}
	s.fails = 0
	now := s.o.Now()
	return true, s.locked(func() error {
		return s.tx(ctx, func(q *statsdb.Queries) error {
			st, err := q.State(ctx)
			if err != nil {
				return err
			}
			st.SignedAt = max(st.SignedAt, at.Unix())
			return errors.Join(
				save(ctx, q, st),
				q.PutBatch(ctx, statsdb.PutBatchParams{Seq: b.Seq, Body: b.Body, MadeAt: b.MadeAt, SentAt: now.Unix()}),
				q.ForgetOldBatches(ctx, Kept),
				q.ForgetDays(ctx, statsdb.ForgetDaysParams{First: dayOf(now.AddDate(0, 0, -ingest.MaxPastDays)), Last: dayOf(now.AddDate(0, 0, 1))}),
			)
		})
	})
}

func (s *Service) refused(ctx context.Context, popID string, ans ingest.Answer) error {
	switch ans.Error {
	case ingest.KindRateLimited, ingest.KindUnavailable:
		return s.retry(ctx, time.Time{}, ans.RetryAfter)
	case ingest.KindMerged, ingest.KindDeleted:
		s.o.Log.Info("popcan.app counts nothing for this ID any more", "code", string(ans.Error))
		return s.stop(ctx, popID)
	case ingest.KindClock:
		s.o.Log.Warn("popcan.app refused the statistics: the clock of this server is wrong", "ahead", s.o.Now().Sub(ans.ServerTime).Round(time.Second).String())
		return s.retry(ctx, time.Time{}, time.Hour)
	case ingest.KindShape, ingest.KindTooLarge:
		s.o.Log.Error("popcan.app cannot read a batch of the statistics; it is dropped", "code", string(ans.Error))
		_, err := s.change(ctx, func(st *statsdb.StatsState) { st.NextAt = tomorrow(s.o.Now()) })
		return errors.Join(err, s.locked(func() error { return s.q.ForgetWaiting(ctx) }))
	}
	return s.retry(ctx, time.Time{}, day)
}

// stop ends sending until the server has another ID.
func (s *Service) stop(ctx context.Context, popID string) error {
	s.wanted.Store(false)
	_, err := s.change(ctx, func(st *statsdb.StatsState) { st.StoppedFor = popID })
	return errors.Join(err, s.locked(func() error { return dropBatches(ctx, s.q) }))
}

// retry waits as long as popcan.app says, and without a word longer each time. A request without an answer may have
// arrived, so the time it was signed at counts.
func (s *Service) retry(ctx context.Context, signed time.Time, after time.Duration) error {
	s.fails++
	wait := pause(s.fails, after)
	_, err := s.change(ctx, func(st *statsdb.StatsState) {
		st.HoldUntil = s.o.Now().Add(wait).Unix()
		if !signed.IsZero() {
			st.SignedAt = max(st.SignedAt, signed.Unix())
		}
	})
	return err
}

func pause(fails int, after time.Duration) time.Duration {
	if after > 0 {
		return min(max(after, every), longHold)
	}
	wait := min(firstRetry<<min(fails-1, 8), lastRetry)
	return wait + rand.N(wait/4) //nolint:gosec // spreads requests, hides nothing
}

// jumped is how far the clock was set forward since the last look, so that nobody's first day is over early.
func (s *Service) jumped(now time.Time) time.Duration {
	if s.o.Passed == nil {
		return 0
	}
	passed := s.o.Passed()
	was, before := s.looked, s.passed
	s.looked, s.passed = now, passed
	if was.IsZero() {
		return 0
	}
	if jump := now.Round(0).Sub(was.Round(0)) - (passed - before); jump > every {
		return jump
	}
	return 0
}

// dropBatches ends what waits. One that left without an answer may have arrived, so it stays among those shown.
func dropBatches(ctx context.Context, q *statsdb.Queries) error {
	return errors.Join(q.GiveUpWaiting(ctx), q.ForgetWaiting(ctx))
}

// mend puts right what a clock that was changed left behind.
func mend(st *statsdb.StatsState, now time.Time) {
	if st.BeganAt < sane.Unix() || st.BeganAt > now.Unix() {
		st.BeganAt = now.Unix()
	}
	if st.HoldUntil > now.Add(longHold+time.Hour).Unix() {
		st.HoldUntil = 0
	}
	if st.NextAt == 0 || st.NextAt > now.Add(3*day).Unix() {
		first := max(st.BeganAt+int64(Quiet/time.Second), now.Unix())
		st.NextAt = first + rand.Int64N(int64(day/time.Minute))*60 //nolint:gosec // spreads requests, hides nothing
	}
}

// adopt goes on under another ID, or under none when popID is empty.
func (s *Service) adopt(ctx context.Context, popID string) (statsdb.StatsState, error) {
	s.work.Lock()
	defer s.work.Unlock()
	var out statsdb.StatsState
	var fresh bool
	err := s.tx(ctx, func(q *statsdb.Queries) error {
		var err error
		if out, err = q.State(ctx); err != nil {
			return err
		}
		was := out
		if popID == "" {
			err = putAside(ctx, q, &out)
		} else {
			fresh, err = under(ctx, q, &out, popID)
		}
		if err != nil || out == was {
			return err
		}
		return save(ctx, q, out)
	})
	if err == nil && fresh {
		s.anew()
	}
	return out, err
}

// under makes the state that of an ID. What an earlier one has sent must not be joined with it, so the server is then
// another installation, unless nothing was sent yet.
func under(ctx context.Context, q *statsdb.Queries, st *statsdb.StatsState, popID string) (fresh bool, err error) {
	if st.PopID == popID {
		return false, takeUp(ctx, q, st, popID)
	}
	if err := putAside(ctx, q, st); err != nil {
		return false, err
	}
	fresh = st.PopID != "" && st.Seq > 0
	st.PopID, st.StoppedFor = popID, ""
	if err := takeUp(ctx, q, st, popID); err != nil || !fresh {
		return false, err
	}
	st.Instance, st.HoldUntil = newInstance(), 0
	return true, errors.Join(q.ForgetTotals(ctx), q.ForgetOnce(ctx), dropBatches(ctx, q))
}

// anew forgets what is in memory of another installation. The caller holds work.
func (s *Service) anew() {
	s.dropWaiting()
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.once)
}

// change is the only way to write the state outside of a longer step.
func (s *Service) change(ctx context.Context, f func(*statsdb.StatsState)) (statsdb.StatsState, error) {
	s.work.Lock()
	defer s.work.Unlock()
	var out statsdb.StatsState
	err := s.tx(ctx, func(q *statsdb.Queries) error {
		st, err := q.State(ctx)
		if err != nil {
			return err
		}
		out = st
		if f(&out); out == st {
			return nil
		}
		return save(ctx, q, out)
	})
	return out, err
}

func (s *Service) locked(f func() error) error {
	s.work.Lock()
	defer s.work.Unlock()
	return f()
}

// Erase asks popcan.app to delete what this ID has sent. What was counted and not sent goes at once. A request popcan.app
// did not take is made again by Run, also while statistics are off.
func (s *Service) Erase(ctx context.Context) error {
	switch {
	case s == nil:
		return ErrGone
	case s.o.Link == nil, s.o.Off == OffLink:
		return ErrOff
	}
	popID, ok := s.o.Link.PopID(ctx)
	if !ok {
		return ErrNoID
	}
	err := s.locked(func() error {
		var fresh bool
		err := s.tx(ctx, func(q *statsdb.Queries) error {
			st, err := q.State(ctx)
			if err != nil {
				return err
			}
			if fresh, err = under(ctx, q, &st, popID); err != nil {
				return err
			}
			st.EraseAskedAt = eraseAt(st, s.o.Now())
			return errors.Join(save(ctx, q, st), q.ForgetTotals(ctx), q.ForgetWaiting(ctx))
		})
		switch {
		case err != nil:
		case fresh:
			s.anew()
		default:
			s.dropWaiting()
		}
		return err
	})
	if err != nil {
		return err
	}
	if err := s.enter(ctx); err != nil {
		s.wake()
		return nil
	}
	defer s.leave()
	st, err := s.q.State(ctx)
	if err != nil {
		return err
	}
	if !erasing(st) {
		return nil
	}
	_, err = s.erase(ctx, popID)
	return err
}

// eraseAt is when a deletion is signed. It covers only what was signed until then, so after the clock was set back it is as
// late as the last batch. popcan.app takes a time of at most sign.Window from its own: a clock further behind than two of
// them is refused whatever is signed, and must not be believed about the batches either.
func eraseAt(st statsdb.StatsState, now time.Time) int64 {
	at := max(now.Unix(), st.ErasedAt+1)
	if st.SignedAt > at && st.SignedAt-now.Unix() <= int64(2*sign.Window/time.Second) {
		at = st.SignedAt
	}
	return at
}

func (s *Service) erase(ctx context.Context, popID string) (bool, error) {
	st, err := s.change(ctx, func(st *statsdb.StatsState) {
		if st.PopID == popID {
			st.EraseAskedAt = eraseAt(*st, s.o.Now())
		}
	})
	if err != nil || st.PopID != popID {
		return false, err
	}
	at := time.Unix(st.EraseAskedAt, 0)
	ans, err := s.o.Link.EraseStatistics(ctx, popID, at)
	if err != nil {
		return false, s.retry(ctx, time.Time{}, 0)
	}
	switch {
	case ans.Accepted, ans.Error == ingest.KindDeleted:
	case ans.Error == ingest.KindMerged:
		_, err := s.change(ctx, func(st *statsdb.StatsState) {
			if st.PopID == popID {
				st.EraseAskedAt, st.StoppedFor = st.ErasedAt, popID
			}
		})
		return false, errors.Join(ErrMerged, err)
	case ans.Error == ingest.KindRateLimited, ans.Error == ingest.KindUnavailable:
		return false, s.retry(ctx, time.Time{}, ans.RetryAfter)
	default:
		s.o.Log.Warn("popcan.app did not take the request to delete the statistics; it is made again", "code", string(ans.Error))
		return false, s.retry(ctx, time.Time{}, time.Hour)
	}
	s.fails = 0
	return true, s.taken(ctx, popID, at, ans.Error == ingest.KindDeleted)
}
