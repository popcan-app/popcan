package hear

import (
	"context"
	"encoding/binary"
	"errors"

	wire "github.com/popcan-app/contracts/speech"

	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrUnset   = errors.New("speech: no model is set for this kind of work")
	ErrCloud   = errors.New("speech: the model is not on this server or the home network, and voice may not leave it")
	ErrConsent = errors.New("speech: this may not be written down")
	ErrEmpty   = errors.New("speech: nothing to say")
	ErrFailed  = errors.New("speech: the speech model failed")
	ErrRefused = errors.New("speech: the speech model cannot do this")
)

// Transcriber is what a listening session sends its phrases to.
type Transcriber interface {
	Transcribe(ctx context.Context, pcm []int16) (string, error)
}

// Early is a Transcriber that can write down a phrase while it is still being said. Without a Phrase it cannot now.
type Early interface {
	Transcriber
	Begin(ctx context.Context, partial func(string)) Phrase
}

// Phrase gets the sound of one phrase, 16 kHz mono, as it comes. Audio never waits.
type Phrase interface {
	Audio(pcm []int16)
	End(ctx context.Context) (string, error)
	Close()
}

// Code is the name of a failure for whoever listens.
func Code(err error) string {
	switch {
	case errors.Is(err, ErrUnset):
		return string(wire.CodeUnset)
	case errors.Is(err, ErrCloud):
		return string(wire.CodeCloud)
	case errors.Is(err, ErrConsent):
		return string(wire.CodeConsent)
	case errors.Is(err, ErrRefused), errors.Is(err, ErrEmpty):
		return string(wire.CodeRefused)
	case errors.Is(err, context.DeadlineExceeded):
		return string(wire.CodeTimeout)
	}
	return string(wire.CodeFailed)
}

// Session is one connection of a device that finds the phrases itself and sends each from its start to its end.
type Session struct {
	*writer
	pick func(wire.Use) (Transcriber, error)
	send func(wire.Message)

	open  bool
	id    int64
	t     Transcriber
	held  []int16
	early Phrase
}

// NewSession starts a session; Close ends it. pick says who writes a phrase down for a use, or why nobody may. send is
// called from several goroutines and has to be safe for that.
func NewSession(ctx context.Context, endMs int, pick func(wire.Use) (Transcriber, error), send func(wire.Message)) *Session {
	s := &Session{pick: pick, send: send}
	s.writer = newWriter(ctx, func(id int64, text string, err error) {
		switch {
		case err != nil:
			s.fail(id, wire.ErrorCode(Code(err)))
		case text == "":
			send(wire.Nothing{Phrase: id})
		default:
			send(wire.Transcript{Phrase: id, Text: text})
		}
	})
	send(wire.Ready{Rate: Rate, EndMs: min(max(endMs, wire.MinEndMs), wire.MaxEndMs)})
	return s
}

func (s *Session) Close() {
	s.forget()
	s.writer.Close()
}

func (s *Session) fail(id int64, code wire.ErrorCode) { s.send(wire.Error{Phrase: id, Code: code}) }

// forget drops the phrase that was not ended.
func (s *Session) forget() {
	if s.early != nil {
		s.early.Close()
	}
	s.open, s.held, s.early, s.t = false, nil, nil, nil
}

// Control handles a text message: start, end or cancel.
func (s *Session) Control(raw []byte) {
	m, err := wire.DecodeDevice(raw)
	if err != nil {
		s.fail(0, wire.CodeBadInput)
		return
	}
	switch m := m.(type) {
	case wire.Start:
		s.start(m)
	case wire.End:
		s.end()
	case wire.Cancel:
		s.forget()
		s.cancelAll()
	}
}

func (s *Session) start(m wire.Start) {
	s.forget()
	t, err := s.pick(m.Use)
	if err != nil {
		s.fail(m.Phrase, wire.ErrorCode(Code(err)))
		return
	}
	s.open, s.id, s.t = true, m.Phrase, t
	if e, ok := t.(Early); ok {
		s.early = e.Begin(s.ctx, func(text string) {
			if text = textcap.Line(text, wire.MaxText); text != "" && s.ctx.Err() == nil {
				s.send(wire.Partial{Phrase: m.Phrase, Text: text})
			}
		})
	}
}

func (s *Session) end() {
	if !s.open {
		return
	}
	j := job{id: s.id, pcm: s.held, t: s.t, early: s.early}
	s.early = nil
	s.forget()
	if !Heard(j.pcm) {
		j.close()
		s.send(wire.Nothing{Phrase: j.id})
		return
	}
	s.send(wire.Heard{Phrase: j.id})
	if !s.add(j) {
		s.fail(j.id, wire.CodeBusy)
	}
}

// Audio handles a binary message: 16 kHz mono PCM, signed 16-bit little-endian, at most a second.
func (s *Session) Audio(b []byte) {
	pcm, ok := samples(b)
	if !ok {
		s.fail(0, wire.CodeBadInput)
		return
	}
	if !s.open {
		return
	}
	pcm = pcm[:min(len(pcm), MaxPhrase-len(s.held))]
	s.held = append(s.held, pcm...)
	if s.early != nil {
		s.early.Audio(pcm)
	}
	if len(s.held) >= MaxPhrase {
		s.end()
	}
}

func samples(b []byte) ([]int16, bool) {
	if len(b) == 0 || len(b)%2 != 0 || len(b) > MaxMessage {
		return nil, false
	}
	pcm := make([]int16, len(b)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return pcm, true
}
