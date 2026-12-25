package auth

import (
	"context"
	"net/netip"
	"sync"
	"time"
)

const (
	failWindow  = 10 * time.Minute
	maxFailures = 20
	// maxWideFailures bounds an IPv6 /56, which one ordinary connection may hold.
	maxWideFailures = 60
	// maxAttempts bounds guessing from many addresses at once, and the memory it takes.
	maxAttempts = 200
	// maxHashing is how many password hashes, 64 MiB each, are made at once.
	maxHashing = 2
)

type attempt struct {
	visitor string
	wide    string
	at      time.Time
}

// attempts are wrong passwords of the last minutes and passwords being checked now.
type attempts struct {
	mu   sync.Mutex
	list []*attempt
}

// Limited is an ErrRateLimited that knows when the visitor may try again.
type Limited struct{ After time.Duration }

func (l *Limited) Error() string { return ErrRateLimited.Error() }

func (l *Limited) Is(target error) bool { return target == ErrRateLimited }

// wider is the /56 around a visitor named by a longer IPv6 prefix, and empty for anybody else.
func wider(visitor string) string {
	p, err := netip.ParsePrefix(visitor)
	if err != nil || !p.Addr().Is6() || p.Bits() < 56 {
		return ""
	}
	return netip.PrefixFrom(p.Addr(), 56).Masked().String()
}

// add counts an attempt, or says how long the visitor has to wait for the next one.
func (a *attempts) add(visitor string, now time.Time) (forget func(), wait time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cut, wide := now.Add(-failWindow), wider(visitor)
	var own, near []time.Time
	kept := make([]*attempt, 0, len(a.list)+1)
	all := make([]time.Time, 0, len(a.list))
	for _, t := range a.list {
		if !t.at.After(cut) {
			continue
		}
		kept, all = append(kept, t), append(all, t.at)
		if t.visitor == visitor {
			own = append(own, t.at)
		}
		if wide != "" && t.wide == wide {
			near = append(near, t.at)
		}
	}
	a.list = kept
	if wait := max(until(own, maxFailures, now), until(near, maxWideFailures, now), until(all, maxAttempts, now)); wait > 0 {
		return nil, wait
	}
	t := &attempt{visitor: visitor, wide: wide, at: now}
	a.list = append(a.list, t)
	return func() { a.drop(t) }, 0
}

// until says when fewer than limit of these attempts, oldest first, are in the window.
func until(at []time.Time, limit int, now time.Time) time.Duration {
	if len(at) < limit {
		return 0
	}
	return max(at[len(at)-limit].Add(failWindow).Sub(now), time.Second)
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
