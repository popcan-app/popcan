package speech

import (
	"context"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/speech/hear"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// MaxSaid is the most text one SpeakPCM reads, and MaxSaidSeconds the most sound it gives back.
	MaxSaid        = 1000
	MaxSaidSeconds = 120
)

// Usage keeps the seconds of sound written down for captions per day, so the count outlives a restart.
type Usage interface {
	AddCaptionSeconds(ctx context.Context, arg db.AddCaptionSecondsParams) error
	GetCaptionSeconds(ctx context.Context, day string) (float64, error)
	PruneCaptionUsage(ctx context.Context, day string) error
}

const usageDays = 31

// minutes counts the seconds of sound sent for captions, of the phone and of calls, on each day.
type minutes struct {
	mu     sync.Mutex
	day    string
	secs   float64
	loaded bool
	now    func() time.Time
	q      Usage
}

func (m *minutes) add(samples int) {
	secs := float64(samples) / hear.Rate
	m.mu.Lock()
	m.roll()
	m.secs += secs
	day := m.day
	m.mu.Unlock()
	if m.q != nil {
		_ = m.q.AddCaptionSeconds(context.Background(), db.AddCaptionSecondsParams{Day: day, Seconds: secs})
	}
}

func (m *minutes) seconds() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.roll()
	return int(m.secs)
}

// roll starts a new day, from what the store kept of it; m.mu is held.
func (m *minutes) roll() {
	now := m.clock()
	d := now.Format(time.DateOnly)
	if d == m.day && m.loaded {
		return
	}
	m.day, m.secs, m.loaded = d, 0, true
	if m.q == nil {
		return
	}
	ctx := context.Background()
	if v, err := m.q.GetCaptionSeconds(ctx, d); err == nil {
		m.secs = v
	}
	_ = m.q.PruneCaptionUsage(ctx, now.AddDate(0, 0, -usageDays).Format(time.DateOnly))
}

func (m *minutes) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

type captioner struct{ s *Service }

func (c captioner) Transcribe(ctx context.Context, pcm []int16) (string, error) {
	text, err := c.s.Transcribe(ctx, pcm)
	if err == nil {
		c.s.captioned.add(min(len(pcm), hear.MaxPhrase))
	}
	return text, err
}

// earlyAI is what a router of models may do too: write down a phrase while it is still being said.
type earlyAI interface {
	Listen(ctx context.Context, c ai.Caller, language string, partial func(string)) (ai.Listening, error)
}

func (c captioner) Begin(ctx context.Context, partial func(string)) hear.Phrase {
	l, ok := c.s.d.AI.(earlyAI)
	if !ok {
		return nil
	}
	p, err := l.Listen(ctx, ai.Caller{Popcan: caller, Consent: c.s.consent}, "", partial)
	if err != nil {
		return nil
	}
	return &counted{Listening: p, s: c.s}
}

// counted adds the sound of a phrase to the day's captions once its words are there.
type counted struct {
	ai.Listening
	s *Service
	n int
}

func (c *counted) Audio(pcm []int16) {
	c.n += len(pcm)
	c.Listening.Audio(pcm)
}

func (c *counted) End(ctx context.Context) (string, error) {
	text, err := c.Listening.End(ctx)
	if err == nil {
		c.s.captioned.add(min(c.n, hear.MaxPhrase))
	}
	return text, mapErr(err)
}

// Captioner writes down phrases for captions through the role stt and counts their sound.
func (s *Service) Captioner() hear.Transcriber { return captioner{s} }

// CaptionSeconds is how much sound went to the role stt for captions today, of the phone and of calls.
func (s *Service) CaptionSeconds() int { return s.captioned.seconds() }

// CountCaption adds sound written down for captions elsewhere, such as a call's, to today's count.
func (s *Service) CountCaption(samples int) { s.captioned.add(min(samples, hear.MaxPhrase)) }

// SpeakPCM reads text aloud through the role tts and returns it as mono samples at rate, for the phone's microphone or
// a call. The model is asked for WAV; any other answer is refused.
func (s *Service) SpeakPCM(ctx context.Context, text string, rate int) ([]int16, error) {
	if text == "" {
		return nil, ErrEmpty
	}
	text = cut(text, MaxSaid)
	out, _, err := s.d.AI.Speak(ctx, ai.Caller{Popcan: caller, Consent: s.consent}, ai.SpeechCall{Text: text, WAV: true})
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
