package engine

import (
	"context"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/speech/local"
)

const (
	hearRate = 16000
	lineRate = 8000
	// maxHeard is the length of a recording at the highest rate that is read.
	maxHeard = ai.MaxAudio
)

// Speech answers for the roles stt and tts with the languages that are installed.
type Speech struct {
	e  *Engine
	in local.Installed
}

var _ ai.Local = (*Speech)(nil)

func (e *Engine) Speech(in local.Installed) *Speech { return &Speech{e: e, in: in} }

func (s *Speech) Ready(_ context.Context, role ai.Role) bool {
	switch role {
	case ai.STT:
		return len(s.in.Understood()) > 0
	case ai.TTS:
		return len(s.in.Voices()) > 0
	}
	return false
}

// ask names the language when it is known, also because only one is installed, and lets the program guess among them otherwise.
func (s *Speech) ask(language string, rate int) (ask, error) {
	have := s.in.Understood()
	if len(have) == 0 {
		return ask{}, ai.ErrUnset
	}
	q := ask{Rate: rate}
	switch code := local.Code(language); {
	case code != "" && slices.Contains(have, code):
		q.Language = code
	case len(have) == 1:
		q.Language = have[0]
	default:
		q.Among = have
	}
	return q, nil
}

func public(err error) error {
	switch {
	case err == nil, errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, errOff):
		return ai.ErrUnset
	}
	for _, k := range ai.Public {
		if errors.Is(err, k) {
			return k
		}
	}
	return ai.ErrFailed
}

// Transcribe takes WAV alone: what else a skill may have would need a decoder of its own.
func (s *Speech) Transcribe(ctx context.Context, r ai.AudioCall) (string, error) {
	if ai.AudioFormat(r.Audio) != "wav" {
		return "", ai.ErrRejected
	}
	pcm, rate, err := audio.DecodeWAV(r.Audio, maxHeard)
	if err != nil {
		return "", ai.ErrRejected
	}
	if rate != lineRate && rate != hearRate {
		pcm, rate = audio.Resample(pcm, rate, hearRate), hearRate
	}
	q, err := s.ask(r.Language, rate)
	if err != nil {
		return "", err
	}
	a, err := s.e.used.hear(ctx, q, pcm)
	return a.Text, public(err)
}

// Listen begins to write down sound at 16 kHz while it is still coming.
func (s *Speech) Listen(ctx context.Context, language string, partial func(string)) (ai.Listening, error) {
	q, err := s.ask(language, hearRate)
	if err != nil {
		return nil, err
	}
	l, err := s.e.used.listen(ctx, q, partial)
	if err != nil {
		return nil, public(err)
	}
	return l, nil
}

// Speak reads a text in the voice of its language, which the program finds in the text. A name that is no voice of ours is
// one of another model and is not used.
func (s *Speech) Speak(ctx context.Context, r ai.SpeechCall) (ai.Audio, error) {
	voices := s.in.Voices()
	if len(voices) == 0 {
		return ai.Audio{}, ai.ErrUnset
	}
	q := say{Text: r.Text}
	for _, id := range voices {
		if id == r.Voice {
			q.Voice = id
		}
	}
	if q.Voice == "" {
		q.Prefer = s.prefer(voices)
		if voices[r.After] != "" {
			q.Prefer = append([]string{r.After}, slices.DeleteFunc(q.Prefer, func(c string) bool { return c == r.After })...)
		}
	}
	pcm, language, rate, err := s.e.used.speak(ctx, q)
	if err != nil {
		return ai.Audio{}, public(err)
	}
	if voices[language] == "" {
		language = ""
	}
	return ai.Audio{Format: "wav", Data: audio.EncodedAt(rate, pcm), Language: language}, nil
}

// prefer has the languages that are understood first, in the order the owner added them.
func (s *Speech) prefer(voices map[string]string) []string {
	var out, rest []string
	for _, c := range s.in.Understood() {
		if voices[c] != "" {
			out = append(out, c)
		}
	}
	for c := range voices {
		if !slices.Contains(out, c) {
			rest = append(rest, c)
		}
	}
	slices.Sort(rest)
	return append(out, rest...)
}
