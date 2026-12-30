package hear

import "context"

const (
	// CaptionEndMs and CaptionMaxMs keep captions close behind the sound: a pause of half a second ends a line, and a
	// voice that never pauses is cut every 8 seconds.
	CaptionEndMs = 500
	CaptionMaxMs = 8000
)

// NewCaptions listens to a stream of sound that never stops, 16 kHz mono PCM16 little-endian, and writes down each
// phrase in it: a conversation session that is always on. A Transcriber that is Early shows words while they are said.
func NewCaptions(ctx context.Context, t Transcriber, send func(Out)) *Session {
	s := NewSession(ctx, t, CaptionEndMs, send)
	s.ep.MaxMs = CaptionMaxMs
	s.mode, s.listening = ModeConversation, true
	s.early, _ = t.(Early)
	return s
}
