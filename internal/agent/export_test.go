package agent

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func SetChatStreamLife(t *testing.T, d time.Duration) {
	before := chatStreamLife.Swap(int64(d))
	t.Cleanup(func() { chatStreamLife.Store(before) })
}

// StreamOf is the event stream of chats without the check who listens.
func StreamOf(s *Service) http.Handler { return http.HandlerFunc(s.stream) }

// Settle waits until no chat and no small request has gone on for a moment.
func (s *Service) Settle(ctx context.Context) error {
	for calm := 0; calm < 10; {
		s.mu.Lock()
		busy := len(s.live) + len(s.hints)
		s.mu.Unlock()
		if calm++; busy > 0 {
			calm = 0
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Millisecond):
		}
	}
	return nil
}

// SetHintTimeout shortens how long a small request may take.
func (s *Service) SetHintTimeout(d time.Duration) { s.hintTimeout = d }

// SetCutPause shortens the wait between two tries to let a cut chat go on.
func (s *Service) SetCutPause(d time.Duration) { s.cutPause = d }
