package calls

import (
	"context"

	"github.com/popcan-app/popcan/internal/voice"
)

// SoundOffer is one half of the WebRTC exchange.
type SoundOffer struct {
	SDP string `json:"sdp" minLength:"1" maxLength:"32768"`
}

type soundCheck struct{ cancel context.CancelFunc }

// CheckSound answers a browser's sound without a call. The browser sees whether it gets through and closes it; a new
// check ends the one before.
func (s *Service) CheckSound(ctx context.Context, host, sdp string) (string, error) {
	ans, leg, err := s.soft.Accept(ctx, sdp, voice.PCMU, s.reachFrom(ctx, host))
	if err != nil {
		return "", ErrDial
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.soundWait)
	mine := &soundCheck{cancel}
	s.mu.Lock()
	if s.check != nil {
		s.check.cancel()
	}
	s.check = mine
	s.mu.Unlock()
	go func() {
		defer cancel()
		select {
		case <-leg.Done():
		case <-ctx.Done():
		}
		_ = leg.Hangup(context.WithoutCancel(ctx))
		s.mu.Lock()
		if s.check == mine {
			s.check = nil
		}
		s.mu.Unlock()
	}()
	return ans, nil
}
