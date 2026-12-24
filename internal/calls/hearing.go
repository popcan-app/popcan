package calls

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/speech/hear"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	KeyCaptions = "calls.captions"
	// MaxSay is the most text one say message reads into a call.
	MaxSay   = wire.MaxSay
	sayWait  = 2 * time.Minute
	heardLag = 50
)

var ErrNoSpeaker = errors.New("calls: nothing reads text aloud")

// Speaker reads typed text aloud as samples at rate; speech.Service is one.
type Speaker interface {
	SpeakPCM(ctx context.Context, text string, rate int) ([]int16, error)
}

// captionCounter adds a call's captioned sound to the day's count of the panel's captions; speech.Service is one.
type captionCounter interface {
	CountCaption(samples int)
}

// SetSpeaker hands over the voice of the panel, which starts after the calls.
func (s *Service) SetSpeaker(sp Speaker) {
	s.speakMu.Lock()
	s.speaker = sp
	s.speakMu.Unlock()
}

func (s *Service) speakerOf() Speaker {
	s.speakMu.Lock()
	defer s.speakMu.Unlock()
	return s.speaker
}

// said is typed text on its way into a call, mixed over the owner's side frame by frame.
type said struct {
	mu    sync.Mutex
	queue []int16
}

func (q *said) add(pcm []int16) {
	q.mu.Lock()
	q.queue = append(q.queue, pcm...)
	q.mu.Unlock()
}

func (q *said) take(n int) []int16 {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.queue) == 0 {
		return nil
	}
	n = min(n, len(q.queue))
	out := q.queue[:n:n]
	q.queue = q.queue[n:]
	return out
}

// Say reads text aloud into a live call, on the owner's side: the other side hears it as if the owner spoke.
func (s *Service) Say(ctx context.Context, id, text string) error { return s.say(ctx, id, text, "") }

// say is Say for one device, which must still have the call when its text is ready.
func (s *Service) say(ctx context.Context, id, text, device string) error {
	if text == "" || utf8.RuneCountInString(text) > MaxSay {
		return ErrInvalid
	}
	s.mu.Lock()
	c := s.live[id]
	active := c != nil && c.status == "active"
	s.mu.Unlock()
	if !active {
		return ErrNotFound
	}
	sp := s.speakerOf()
	if sp == nil {
		return ErrNoSpeaker
	}
	ctx, cancel := context.WithTimeout(ctx, sayWait)
	defer cancel()
	pcm, err := sp.SpeakPCM(ctx, text, audio.SampleRate)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case c.isOver():
		return ErrNotFound
	case device != "" && c.holder.device != device:
		return ErrBusy
	}
	c.said.add(pcm)
	return nil
}

func sayCode(err error) string {
	switch {
	case errors.Is(err, ErrNoSpeaker), errors.Is(err, hear.ErrUnset):
		return "speakUnset"
	case errors.Is(err, hear.ErrCloud):
		return "speakCloud"
	case errors.Is(err, ErrNotFound):
		return "gone"
	case errors.Is(err, ErrInvalid):
		return "invalid"
	}
	return "speakFailed"
}

// caption tells every panel, and every device that has or hears the call, what was said or why nothing is written down.
func (s *Service) caption(c *liveCall, text, code string) {
	m := wire.Caption{Call: c.id, Text: textcap.Line(text, wire.MaxCaption), Code: wire.CaptionCode(code)}
	if code != "" && !slices.Contains(wire.CaptionCodes(), m.Code) {
		m.Code = wire.CaptionFailed
	}
	if m.Text == "" && m.Code == "" {
		return
	}
	s.mu.Lock()
	ps := make([]*Panel, 0, len(s.panels))
	for p := range s.panels {
		if c.wait == "" {
			ps = append(ps, p)
		}
	}
	for key, k := range s.devices {
		if c.holder.device == key || c.hears(key) {
			k.send(m)
		}
	}
	s.mu.Unlock()
	for _, p := range ps {
		p.send(PanelOut{Type: "caption", Call: c.id, Text: text, Code: code})
	}
}

// callEars writes down the other side of a call for the panel's captions, through the role stt with the consent of
// calls.transcribe.
type callEars struct {
	s *Service
	l Listener
}

func (e callEars) Transcribe(ctx context.Context, pcm []int16) (string, error) {
	text, _, err := e.l.Transcribe(ctx, ai.Caller{Popcan: "calls", Consent: e.s.mayHear}, ai.AudioCall{Audio: audio.EncodedAt(hear.Rate, pcm)})
	if err != nil {
		switch p, _, _ := problemOf(err); p {
		case "unset", "key":
			return "", hear.ErrUnset
		case "consent":
			return "", hear.ErrCloud
		}
		return "", err
	}
	if c, ok := e.s.speakerOf().(captionCounter); ok {
		c.CountCaption(len(pcm))
	}
	text, ok := spoken(text, len(pcm)/(hear.Rate/50))
	if !ok {
		return "", nil
	}
	return text, nil
}

// captions listens to the other side of a call until it ends and tells the panels what was said. Nothing is kept.
func (s *Service) captions(ctx context.Context, c *liveCall, heard <-chan []int16, done <-chan struct{}) {
	if !s.transcribing(ctx) {
		s.caption(c, "", "consent")
		return
	}
	l := s.listener()
	if l == nil {
		s.caption(c, "", "unset")
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var failed atomic.Bool
	sess := hear.NewCaptions(ctx, callEars{s, l}, func(o hear.Out) {
		switch o.Type {
		case "transcript":
			s.caption(c, o.Text, "")
		case "error":
			if failed.CompareAndSwap(false, true) {
				s.caption(c, "", o.Code)
			}
		}
	})
	defer sess.Close()
	var b []byte
	for {
		select {
		case <-done:
			return
		case <-ctx.Done():
			return
		case pcm := <-heard:
			up := audio.Resample(pcm, audio.SampleRate, hear.Rate)
			b = b[:0]
			for _, v := range up {
				b = append(b, byte(v), byte(uint16(v)>>8))
			}
			sess.Audio(b)
		}
	}
}
