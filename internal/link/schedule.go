package link

import (
	"context"
	"errors"
	"time"
)

const (
	firstRetry = 5 * time.Minute
	maxDelay   = 24 * time.Hour
)

func NextDelay(every time.Duration, err error, fails int) time.Duration {
	var busy *Busy
	switch {
	case err == nil, errors.Is(err, ErrOff), errors.Is(err, ErrUnpinned):
		return every
	case errors.As(err, &busy):
		return min(max(busy.After, backoff(fails)), maxDelay)
	}
	return min(backoff(fails), every)
}

func backoff(fails int) time.Duration {
	d := firstRetry
	for range min(max(fails-1, 0), 10) {
		d *= 2
	}
	return min(d, maxDelay)
}

func (s *Service) Run(ctx context.Context, every time.Duration) {
	fails := 0
	for {
		err := s.Refresh(ctx)
		if err == nil || errors.Is(err, ErrOff) || errors.Is(err, ErrUnpinned) {
			fails = 0
		} else {
			fails++
		}
		t := time.NewTimer(NextDelay(every, err, fails))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}
