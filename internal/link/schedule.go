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
	case err == nil, errors.Is(err, ErrOff), errors.Is(err, ErrUnpinned), errors.Is(err, ErrNoService):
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
		s.prune(ctx)
		if err := s.Statistics().Settle(ctx); err != nil {
			s.opt.Log.Warn("the words of an earlier popcan.app ID are kept", "err", err)
		}
		err := s.Refresh(ctx)
		if err == nil || errors.Is(err, ErrOff) || errors.Is(err, ErrUnpinned) || errors.Is(err, ErrNoService) {
			fails = 0
		} else {
			fails++
		}
		t := time.NewTimer(s.wake(ctx, NextDelay(every, err, fails)))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

func (s *Service) prune(ctx context.Context) {
	_ = s.opt.Q.LinkExportPrune(ctx, s.opt.Now().Add(-exportLifetime).Unix())
}

func (s *Service) wake(ctx context.Context, delay time.Duration) time.Duration {
	at, err := s.opt.Q.LinkExportOldest(ctx)
	if err != nil {
		return delay
	}
	return min(delay, max(time.Unix(at, 0).Add(exportLifetime).Sub(s.opt.Now()), time.Second))
}
