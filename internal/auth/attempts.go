package auth

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/attempts"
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

func newAttempts() *attempts.List {
	return attempts.New(attempts.Limits{Window: failWindow, Own: maxFailures, Near: maxWideFailures, All: maxAttempts})
}

// Limited is an ErrRateLimited that knows when the visitor may try again.
type Limited struct{ After time.Duration }

func (l *Limited) Error() string { return ErrRateLimited.Error() }

func (l *Limited) Is(target error) bool { return target == ErrRateLimited }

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
