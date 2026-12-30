package stats

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/popcan-app/contracts/ingest"

	"github.com/popcan-app/popcan/internal/stats/statsdb"
)

// Owes is true while a deletion the owner asked for still has to be signed by an ID. An error counts as yes.
func (s *Service) Owes(ctx context.Context, popID string) bool {
	if s == nil {
		return false
	}
	st, err := s.q.State(ctx)
	if err != nil || st.PopID == popID && erasing(st) {
		return true
	}
	_, err = s.q.Owed(ctx, popID)
	return !errors.Is(err, sql.ErrNoRows)
}

func erasing(st statsdb.StatsState) bool { return st.EraseAskedAt > st.ErasedAt }

// putAside sets a deletion that is not out yet aside for the ID it is about, which is about to leave the state.
func putAside(ctx context.Context, q *statsdb.Queries, st *statsdb.StatsState) error {
	if st.PopID == "" || !erasing(*st) {
		return nil
	}
	err := q.PutOwed(ctx, statsdb.PutOwedParams{PopID: st.PopID, AskedAt: st.EraseAskedAt, LastSeq: st.Seq})
	st.EraseAskedAt, st.HoldUntil = st.ErasedAt, 0
	return err
}

// takeUp makes a deletion that was set aside for an ID the present one again.
func takeUp(ctx context.Context, q *statsdb.Queries, st *statsdb.StatsState, popID string) error {
	o, err := q.Owed(ctx, popID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	st.EraseAskedAt = max(o.AskedAt, st.ErasedAt+1)
	return q.ForgetOwed(ctx, popID)
}

// eraseOwed asks for the deletions of IDs this server had before. One that waits holds up nothing else.
func (s *Service) eraseOwed(ctx context.Context) error {
	rows, err := s.q.AllOwed(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, o := range rows {
		if now := s.o.Now().Unix(); now >= o.HoldUntil || o.HoldUntil > now+int64((longHold+time.Hour)/time.Second) {
			errs = append(errs, s.eraseFor(ctx, o))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) eraseFor(ctx context.Context, o statsdb.StatsOwed) error {
	st, err := s.q.State(ctx)
	if err != nil {
		return err
	}
	at := time.Unix(eraseAt(st, s.o.Now()), 0)
	ans, err := s.o.Link.EraseStatistics(ctx, o.PopID, at)
	hold := func(after time.Duration) error {
		o.Fails++
		return s.locked(func() error {
			return s.q.HoldOwed(ctx, statsdb.HoldOwedParams{Fails: o.Fails, HoldUntil: s.o.Now().Add(pause(int(o.Fails), after)).Unix(), PopID: o.PopID})
		})
	}
	switch {
	case errors.Is(err, ErrNoID):
		s.o.Log.Error("the words of an earlier popcan.app ID are gone, so nobody can ask to delete its statistics any more")
	case err != nil:
		return hold(0)
	case ans.Accepted, ans.Error == ingest.KindDeleted:
		return s.taken(ctx, o.PopID, at, false)
	case ans.Error == ingest.KindMerged:
		s.o.Log.Warn("an earlier popcan.app ID was merged into another, which holds its statistics now; they were not deleted")
	case ans.Error == ingest.KindRateLimited, ans.Error == ingest.KindUnavailable:
		return hold(ans.RetryAfter)
	default:
		s.o.Log.Warn("popcan.app did not take the request to delete the statistics of an earlier ID; it is made again", "code", string(ans.Error))
		return hold(time.Hour)
	}
	if err := s.locked(func() error { return s.q.ForgetOwed(ctx, o.PopID) }); err != nil {
		return err
	}
	return s.o.Link.Settle(ctx)
}

// taken notes that popcan.app took the deletion of an ID, which may have left this server while it was asked.
func (s *Service) taken(ctx context.Context, popID string, at time.Time, stop bool) error {
	err := s.locked(func() error {
		return s.tx(ctx, func(q *statsdb.Queries) error {
			st, err := q.State(ctx)
			if err != nil {
				return err
			}
			waits := erasing(st)
			st.ErasedAt = max(st.ErasedAt, at.Unix())
			if st.PopID == popID && waits {
				st.HoldUntil, st.EraseAskedAt = 0, min(st.EraseAskedAt, st.ErasedAt)
				if stop {
					st.StoppedFor = popID
				}
				return errors.Join(save(ctx, q, st), q.ForgetSent(ctx))
			}
			if waits {
				st.EraseAskedAt = max(st.EraseAskedAt, st.ErasedAt+1)
			}
			o, err := q.Owed(ctx, popID)
			if errors.Is(err, sql.ErrNoRows) {
				return save(ctx, q, st)
			}
			if err != nil {
				return err
			}
			return errors.Join(save(ctx, q, st), q.ForgetSentUntil(ctx, o.LastSeq), q.ForgetOwed(ctx, popID))
		})
	})
	if err != nil {
		return err
	}
	return s.o.Link.Settle(ctx)
}
