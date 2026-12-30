package hear

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

var (
	ErrUnset   = errors.New("speech: no model is set for this kind of work")
	ErrCloud   = errors.New("speech: the model is not on this server or the home network, and voice may not leave it")
	ErrEmpty   = errors.New("speech: nothing to say")
	ErrFailed  = errors.New("speech: the speech model failed")
	ErrRefused = errors.New("speech: the speech model cannot do this")
)

const (
	ModePushToTalk   = "pushToTalk"
	ModeConversation = "conversation"

	maxControl = 256
	queued     = 4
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

// Out is one message to the panel.
type Out struct {
	Type          string `json:"type"`
	ID            int    `json:"id,omitempty"`
	Text          string `json:"text,omitempty"`
	Code          string `json:"code,omitempty"`
	Rate          int    `json:"rate,omitempty"`
	EndOfSpeechMs int    `json:"endOfSpeechMs,omitempty"`
	// App names the app on the phone's screen when a caption was heard: a guess at where the sound came from.
	App string `json:"app,omitempty"`
}

type phrase struct {
	id    int
	pcm   []int16
	early Phrase
}

// Session is one microphone of the panel: push to talk sends what was said between start and end, conversation finds
// the end of each phrase itself. Phrases are written down one after another; a cancel drops those not yet answered.
type Session struct {
	t    Transcriber
	send func(Out)

	ctx    context.Context
	cancel context.CancelFunc
	queue  chan phrase
	done   chan struct{}

	mode      string
	listening bool
	held      []int16
	ep        Endpointer
	next      int
	// early is set for captions alone: words show while somebody speaks.
	early Early
	now   Phrase
	sent  int

	mu      sync.Mutex
	dropped int
	current context.CancelFunc
}

// NewSession starts a session; Close ends it. send is called from two goroutines and has to be safe for that.
func NewSession(ctx context.Context, t Transcriber, endMs int, send func(Out)) *Session {
	ctx, cancel := context.WithCancel(ctx)
	s := &Session{t: t, send: send, ctx: ctx, cancel: cancel, queue: make(chan phrase, queued), done: make(chan struct{}), ep: Endpointer{EndMs: endMs}}
	go s.work()
	send(Out{Type: "ready", Rate: Rate, EndOfSpeechMs: endMs})
	return s
}

func (s *Session) Close() {
	s.cancel()
	<-s.done
	s.drop()
	for {
		select {
		case p := <-s.queue:
			if p.early != nil {
				p.early.Close()
			}
		default:
			return
		}
	}
}

func (s *Session) drop() {
	if s.now != nil {
		s.now.Close()
	}
	s.now, s.sent = nil, 0
}

// follow sends what is new of the phrase that is being said to whoever writes it down already.
func (s *Session) follow(r Result) {
	if s.early == nil {
		return
	}
	if r.Started && s.now == nil {
		id := s.next + 1
		s.now = s.early.Begin(s.ctx, func(text string) {
			if text = strings.TrimSpace(text); text != "" && s.ctx.Err() == nil {
				s.send(Out{Type: "partial", ID: id, Text: text})
			}
		})
	}
	if s.now != nil {
		if said := s.ep.Speaking(); len(said) > s.sent {
			s.now.Audio(append([]int16(nil), said[s.sent:]...))
			s.sent = len(said)
		}
	}
}

// finish hands over the early words of a phrase that ended, with the rest of its sound.
func (s *Session) finish(pcm []int16) Phrase {
	p := s.now
	if p != nil && len(pcm) > s.sent {
		p.Audio(append([]int16(nil), pcm[s.sent:]...))
	}
	s.now, s.sent = nil, 0
	return p
}

func (s *Session) write(ctx context.Context, p phrase) (string, error) {
	if p.early != nil {
		defer p.early.Close()
		if text, err := p.early.End(ctx); err == nil || ctx.Err() != nil {
			return text, err
		}
	}
	return s.t.Transcribe(ctx, p.pcm)
}

func (s *Session) work() {
	defer close(s.done)
	for {
		select {
		case <-s.ctx.Done():
			return
		case p := <-s.queue:
			s.transcribe(p)
		}
	}
}

func (s *Session) transcribe(p phrase) {
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	s.mu.Lock()
	if p.id <= s.dropped {
		s.mu.Unlock()
		if p.early != nil {
			p.early.Close()
		}
		return
	}
	s.current = cancel
	s.mu.Unlock()
	text, err := s.write(ctx, p)
	s.mu.Lock()
	s.current = nil
	gone := p.id <= s.dropped
	s.mu.Unlock()
	if gone || s.ctx.Err() != nil {
		return
	}
	text = strings.TrimSpace(text)
	switch {
	case err != nil:
		s.send(Out{Type: "error", ID: p.id, Code: Code(err)})
	case text == "":
		s.send(Out{Type: "nothing", ID: p.id})
	default:
		s.send(Out{Type: "transcript", ID: p.id, Text: text})
	}
}

// Code is the panel's name for a failure.
func Code(err error) string {
	switch {
	case errors.Is(err, ErrUnset):
		return "unset"
	case errors.Is(err, ErrCloud):
		return "cloud"
	case errors.Is(err, ErrRefused), errors.Is(err, ErrEmpty):
		return "refused"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	return "failed"
}

func (s *Session) enqueue(pcm []int16, early Phrase) {
	s.next++
	id := s.next
	select {
	case s.queue <- phrase{id: id, pcm: pcm, early: early}:
		s.send(Out{Type: "heard", ID: id})
	default:
		if early != nil {
			early.Close()
		}
		s.send(Out{Type: "error", ID: id, Code: "busy"})
	}
}

// Control handles a text message: start, end or cancel.
func (s *Session) Control(raw []byte) {
	if len(raw) > maxControl {
		s.send(Out{Type: "error", Code: "bad_input"})
		return
	}
	var m struct {
		Type string `json:"type"`
		Mode string `json:"mode"`
	}
	if json.Unmarshal(raw, &m) != nil {
		s.send(Out{Type: "error", Code: "bad_input"})
		return
	}
	switch m.Type {
	case "start":
		if m.Mode != ModePushToTalk && m.Mode != ModeConversation {
			s.send(Out{Type: "error", Code: "bad_input"})
			return
		}
		s.mode, s.listening, s.held = m.Mode, true, s.held[:0]
		s.ep.Reset()
	case "end":
		if !s.listening {
			return
		}
		s.listening = false
		if s.mode == ModePushToTalk {
			s.endHeld()
		}
		s.ep.Reset()
	case "cancel":
		s.listening, s.held = false, s.held[:0]
		s.ep.Reset()
		s.mu.Lock()
		s.dropped = s.next
		if s.current != nil {
			s.current()
		}
		s.mu.Unlock()
	default:
		s.send(Out{Type: "error", Code: "bad_input"})
	}
}

func (s *Session) endHeld() {
	pcm := append([]int16(nil), s.held...)
	s.held = s.held[:0]
	if !Heard(pcm) {
		s.next++
		s.send(Out{Type: "nothing", ID: s.next})
		return
	}
	s.enqueue(pcm, nil)
}

// Audio handles a binary message: 16 kHz mono PCM, signed 16-bit little-endian, at most a second.
func (s *Session) Audio(b []byte) {
	if len(b) == 0 || len(b)%2 != 0 || len(b) > MaxMessage {
		s.send(Out{Type: "error", Code: "bad_input"})
		return
	}
	if !s.listening {
		return
	}
	pcm := make([]int16, len(b)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	if s.mode == ModePushToTalk {
		s.held = append(s.held, pcm...)
		if len(s.held) >= MaxPhrase {
			s.held = s.held[:MaxPhrase]
			s.listening = false
			s.endHeld()
		}
		return
	}
	r := s.ep.Push(pcm)
	if r.Started {
		s.send(Out{Type: "speech"})
	}
	for _, p := range r.Ended {
		s.enqueue(p, s.finish(p))
	}
	if s.now != nil && s.ep.Speaking() == nil {
		s.drop()
	}
	s.follow(r)
}
