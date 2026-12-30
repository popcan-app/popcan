package calls

import (
	"context"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/speech/hear"
)

// MayCall says whether captions of calls may be written down at all, here or on a device.
func (s *Service) MayCall(ctx context.Context) bool {
	return s.on(ctx, KeyCaptions) && s.transcribing(ctx)
}

// hearable says whether this session has a call whose captions were allowed when it began and whose notice was played.
func (s *Service) hearable(ctx context.Context, session string) bool {
	if session == "" || !s.MayCall(ctx) {
		return false
	}
	of := auth.HashToken(session)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.live {
		if !c.isOver() && c.holder.device != "" && sessionOfKey(c.holder.device) == of && c.captioned.Load() && !c.unheard.Load() {
			return true
		}
	}
	return false
}

// refuseEars stops a device that writes the captions of a call that may not be written down, or not any more.
func (s *Service) refuseEars(ctx context.Context, c *liveCall) bool {
	if !c.elsewhere.Load() || !c.asked.Load() || c.captioned.Load() && s.MayCall(ctx) {
		return false
	}
	s.caption(c, "", string(wire.CaptionConsent))
	return true
}

// CallEars writes down phrases of the other side that a device of this session cut itself. The consent is asked again
// before each one.
func (s *Service) CallEars(ctx context.Context, session string) (hear.Transcriber, error) {
	switch {
	case !s.hearable(ctx, session):
		return nil, hear.ErrConsent
	case s.listener() == nil:
		return nil, hear.ErrUnset
	}
	return toldEars{callEars{s}, session}, nil
}

type toldEars struct {
	callEars
	session string
}

func (e toldEars) Transcribe(ctx context.Context, pcm []int16) (string, error) {
	if !e.s.hearable(ctx, e.session) {
		return "", hear.ErrConsent
	}
	return e.callEars.Transcribe(ctx, pcm)
}
