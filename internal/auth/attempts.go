package auth

import (
	"context"
	"sync"
	"time"
)

const (
	failWindow  = 10 * time.Minute
	maxFailures = 20
	// maxAttempts bounds guessing from many addresses at once, and the memory it takes.
	maxAttempts = 200
	// maxHashing is how many password hashes, 64 MiB each, are made at once.
	maxHashing = 2
)

type attempt struct {
	visitor string
	at      time.Time
}

// attempts are wrong passwords of the last minutes and passwords being checked now.
type attempts struct {
	mu   sync.Mutex
	list []*attempt
}

func (a *attempts) add(visitor string, now time.Time) (forget func(), ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cut, own := now.Add(-failWindow), 0
	kept := make([]*attempt, 0, len(a.list)+1)
	for _, t := range a.list {
		if t.at.After(cut) {
			kept = append(kept, t)
			if t.visitor == visitor {
				own++
			}
		}
	}
	a.list = kept
	if own >= maxFailures || len(kept) >= maxAttempts {
		return nil, false
	}
	t := &attempt{visitor: visitor, at: now}
	a.list = append(a.list, t)
	return func() { a.drop(t) }, true
}

func (a *attempts) drop(t *attempt) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, x := range a.list {
		if x == t {
			a.list = append(a.list[:i], a.list[i+1:]...)
			return
		}
	}
}

func (s *Service) hashPassword(ctx context.Context, password string) (string, error) {
	done, err := s.hashSlot(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	return s.hash(password)
}

func (s *Service) checkPassword(ctx context.Context, encoded, password string) (bool, error) {
	done, err := s.hashSlot(ctx)
	if err != nil {
		return false, err
	}
	defer done()
	return s.check(encoded, password), nil
}

func (s *Service) hashSlot(ctx context.Context) (func(), error) {
	if ctx.Err() != nil {
		return nil, ErrRateLimited
	}
	select {
	case s.hashing <- struct{}{}:
		return func() { <-s.hashing }, nil
	case <-ctx.Done():
		return nil, ErrRateLimited
	}
}
