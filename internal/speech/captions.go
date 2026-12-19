package speech

import (
	"context"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/speech/hear"
)

const (
	// MaxSaid is the most text one SpeakPCM reads, and MaxSaidSeconds the most sound it gives back.
	MaxSaid        = 1000
	MaxSaidSeconds = 120
)

// minutes counts the seconds of sound sent for captions on each day, in the server's time zone, while it runs.
type minutes struct {
	mu   sync.Mutex
	day  string
	secs float64
	now  func() time.Time
}

func (m *minutes) add(samples int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d := m.today(); d != m.day {
		m.day, m.secs = d, 0
	}
	m.secs += float64(samples) / hear.Rate
}

func (m *minutes) seconds() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.today() != m.day {
		return 0
	}
	return int(m.secs)
}

func (m *minutes) today() string {
	now := time.Now
	if m.now != nil {
		now = m.now
	}
	return now().Format(time.DateOnly)
}

type captioner struct{ s *Service }

func (c captioner) Transcribe(ctx context.Context, pcm []int16) (string, error) {
	text, err := c.s.Transcribe(ctx, pcm)
	if err == nil {
		c.s.captioned.add(min(len(pcm), hear.MaxPhrase))
	}
	return text, err
}

// Captioner writes down phrases for captions through the role stt and counts their sound.
func (s *Service) Captioner() hear.Transcriber { return captioner{s} }

// CaptionSeconds is how much sound went to the role stt for captions today.
func (s *Service) CaptionSeconds() int { return s.captioned.seconds() }

// SpeakPCM reads text aloud through the role tts and returns it as mono samples at rate, for the phone's microphone or
// a call. The model is asked for WAV; any other answer is refused.
func (s *Service) SpeakPCM(ctx context.Context, text string, rate int) ([]int16, error) {
	if text == "" {
		return nil, ErrEmpty
	}
	text = cut(text, MaxSaid)
	out, _, err := s.d.AI.Speak(ctx, ai.Caller{Popcan: caller, Consent: s.consent}, ai.SpeechCall{Text: text, Voice: s.d.Settings.Get(ctx, "voice.ttsVoice"), WAV: true})
	if err != nil {
		return nil, mapErr(err)
	}
	pcm, from, err := audio.DecodeWAV(out.Data, MaxSaidSeconds*48000)
	if err != nil {
		return nil, ErrRefused
	}
	pcm = audio.Resample(pcm, from, rate)
	if len(pcm) > MaxSaidSeconds*rate {
		pcm = pcm[:MaxSaidSeconds*rate]
	}
	return pcm, nil
}
