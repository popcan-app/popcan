package calls

import (
	"context"
	"slices"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/calls/notice"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/voice"
)

const (
	KeyRecordStart    = "calls.recordStart"
	KeyNoticeLanguage = "calls.noticeLanguage"

	// The values of calls.record.
	RecordManual = "manual"
	RecordWaits  = "waits"
	RecordEvery  = "every"
	// StartOnce is the value of calls.recordStart that does not wait for the phrase.
	StartOnce = "once"

	// phraseTail is the silence after a phrase, while its last words are still on their way.
	phraseTail = 10
	// earlySpeech is how many loud frames before the start of a recording mean that its beginning was missed.
	earlySpeech = 15
	speechLevel = 400
)

func (s *Service) recordsBySelf(ctx context.Context, c *liveCall) bool {
	switch s.setting(ctx, KeyRecord) {
	case RecordEvery:
		return true
	case RecordWaits:
		return c.wait != ""
	}
	return false
}

// tells says whether the other side of a call has to be told that it is recorded or turned into text.
func (s *Service) tells(ctx context.Context, wait string) bool {
	switch s.noticeScope(ctx) {
	case NoticeOff:
		return false
	case NoticeNotWaits:
		return wait == ""
	}
	return true
}

func (s *Service) noticeKind(ctx context.Context) notice.Kind {
	if s.transcribing(ctx) {
		return notice.Transcribed
	}
	return notice.Recorded
}

// phrase is the owner's own notice or the ready-made one.
func (s *Service) phrase(ctx context.Context) []int16 {
	if own := s.ownPhrase(ctx); len(own) > 0 {
		return own
	}
	return s.phrases(s.setting(ctx, KeyNoticeLanguage), s.noticeKind(ctx))
}

// announce puts the notice on its way into a call whose other side was not told yet. The caller holds Service.mu.
func (s *Service) announce(c *liveCall, phrase []int16) {
	switch {
	case c.notice == wire.NoticePlaying || c.notice == wire.NoticePlayed:
	case len(phrase) == 0:
		c.notice = wire.NoticeFailed
	default:
		c.notice = wire.NoticePlaying
		c.phrase.add(slices.Concat(phrase, make([]int16, phraseTail*voice.FrameSamples)))
	}
}

// startRecording records a call, after its notice when it needs one.
func (s *Service) startRecording(ctx context.Context, c *liveCall) error {
	tells, after := s.tells(ctx, c.wait), s.setting(ctx, KeyRecordStart) != StartOnce
	var phrase []int16
	if tells {
		phrase = s.phrase(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.isOver() {
		return ErrNotFound
	}
	if tells {
		s.announce(c, phrase)
		if after && c.notice == wire.NoticeFailed {
			return ErrNotTold
		}
		if after && c.notice == wire.NoticePlaying {
			c.waiting.Store(true)
			return nil
		}
	}
	return s.record(c)
}

// record opens the recording of a call or goes on with it. The caller holds Service.mu.
func (s *Service) record(c *liveCall) error {
	c.legMu.Lock()
	defer c.legMu.Unlock()
	if c.rec == nil {
		r := s.newRecorder(c.id, "recording", MaxRecording, true)
		if r.err != nil {
			r.discard()
			s.log.Warn("call not recorded", "call", c.id)
			return r.err
		}
		c.rec = r
	}
	c.recording.Store(true)
	return nil
}

func (s *Service) stopRecording(c *liveCall) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.waiting.Store(false)
	c.recording.Store(false)
}

// told ends the notice of a call: what waited for it starts, or stays off when the phrase did not get through.
func (s *Service) told(c *liveCall, played bool) {
	s.mu.Lock()
	if c.notice == wire.NoticePlaying {
		c.notice = wire.NoticeFailed
		if played {
			c.notice = wire.NoticePlayed
			c.unheard.Store(false)
		}
		if c.waiting.Swap(false) && played && !c.isOver() {
			_ = s.record(c)
		}
	}
	s.mu.Unlock()
	s.broadcast()
}

// sayPhrase sends the next frame of the notice instead of the owner's voice. The caller holds farMu.
func (s *Service) sayPhrase(c *liveCall, far voice.Leg) bool {
	pcm := c.phrase.take(voice.FrameSamples)
	if pcm == nil {
		return false
	}
	pcm = slices.Concat(pcm, make([]int16, voice.FrameSamples-len(pcm)))
	if rec := c.recorder(); rec != nil {
		rec.add(1, pcm)
	}
	err := far.WriteFrame(audio.Encode(audio.Codec(far.Codec()), pcm, nil))
	if err != nil {
		c.phrase.clear()
	}
	if err != nil || c.phrase.empty() {
		s.told(c, err == nil)
	}
	return true
}

// early notes that the other side already speaks while the recording waits for the notice. Its sound is not kept.
func (c *liveCall) early(pcm []int16) {
	if c.waiting.Load() && audio.Level(pcm) > speechLevel {
		c.spokeEarly.Add(1)
	}
}

func (s *Service) keepNotice(ctx context.Context, c *liveCall) {
	s.mu.Lock()
	n := c.notice
	if n == wire.NoticePlaying {
		n = wire.NoticeFailed
		c.notice = n
	}
	s.mu.Unlock()
	missed := c.spokeEarly.Load() >= earlySpeech
	if n == "" && !missed {
		return
	}
	if err := s.st.Q.CallLogSetNotice(ctx, db.CallLogSetNoticeParams{Notice: string(n), StartMissed: b2i(missed), ID: c.id}); err != nil {
		s.log.Warn("call log failed", "call", c.id)
	}
}

// greeting is what a caller hears before the tone of voicemail, and whether the notice is in it.
func (s *Service) greeting(ctx context.Context, codec audio.Codec) (frames [][]byte, told bool) {
	pause := make([]int16, 15*voice.FrameSamples)
	pcm := pause
	if s.tells(ctx, "") {
		p := s.phrase(ctx)
		told = len(p) > 0
		pcm = slices.Concat(pcm, p, pause)
	}
	pcm = slices.Concat(pcm, s.phrases(s.setting(ctx, KeyNoticeLanguage), notice.Voicemail), pause, audio.Tone(1000, 20*voice.FrameSamples, 0.3, 0))
	for len(pcm) > 0 {
		n := min(len(pcm), voice.FrameSamples)
		frames = append(frames, audio.Encode(codec, slices.Concat(pcm[:n], make([]int16, voice.FrameSamples-n)), nil))
		pcm = pcm[n:]
	}
	return frames, told
}
