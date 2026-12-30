package hear

import (
	"context"
	"encoding/binary"
	"slices"
	"sync"
	"testing"
	"time"

	wire "github.com/popcan-app/contracts/speech"
)

type heard struct {
	mu    sync.Mutex
	got   [][]int16
	text  string
	err   error
	block chan struct{}
}

func (h *heard) Transcribe(ctx context.Context, pcm []int16) (string, error) {
	h.mu.Lock()
	h.got = append(h.got, pcm)
	block := h.block
	h.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return h.text, h.err
}

type box[T any] struct {
	mu   sync.Mutex
	out  []T
	kind func(T) string
}

type outbox = box[Out]

func captionBox() *outbox { return &outbox{kind: func(o Out) string { return o.Type }} }

func (o *box[T]) send(m T) {
	o.mu.Lock()
	o.out = append(o.out, m)
	o.mu.Unlock()
}

func (o *box[T]) wait(t *testing.T, typ string) T {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		o.mu.Lock()
		for i, m := range o.out {
			if o.kind(m) == typ {
				o.out = append(o.out[:i:i], o.out[i+1:]...)
				o.mu.Unlock()
				return m
			}
		}
		o.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no %q", typ)
	return *new(T)
}

func (o *box[T]) has(typ string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.ContainsFunc(o.out, func(m T) bool { return o.kind(m) == typ })
}

func frames(pcm []int16) [][]byte {
	var out [][]byte
	for i := 0; i < len(pcm); i += 1600 {
		part := pcm[i:min(i+1600, len(pcm))]
		b := make([]byte, 2*len(part))
		for j, v := range part {
			binary.LittleEndian.PutUint16(b[2*j:], uint16(v))
		}
		out = append(out, b)
	}
	return out
}

type line struct {
	*Session
	*box[wire.Message]
	t *testing.T
}

func session(t *testing.T, h Transcriber) line {
	t.Helper()
	o := &box[wire.Message]{kind: wire.Message.Type}
	s := NewSession(t.Context(), 500, func(u wire.Use) (Transcriber, error) {
		if u == wire.ForCall {
			return nil, ErrConsent
		}
		return h, nil
	}, func(m wire.Message) {
		if _, err := wire.Encode(m); err != nil {
			t.Errorf("%+v: %v", m, err)
		}
		o.send(m)
	})
	t.Cleanup(s.Close)
	if r := o.wait(t, "ready"); r != (wire.Ready{Rate: Rate, EndMs: 500}) {
		t.Fatalf("%+v", r)
	}
	return line{s, o, t}
}

func (l line) start(phrase int64, use wire.Use) {
	l.t.Helper()
	b, err := wire.Encode(wire.Start{Phrase: phrase, Use: use})
	if err != nil {
		l.t.Fatal(err)
	}
	l.Control(b)
}

func (l line) say(pcm []int16) {
	for _, f := range frames(pcm) {
		l.Audio(f)
	}
}

func (l line) end() { l.Control([]byte(`{"type":"end"}`)) }

func (l line) wants(want wire.Message) {
	l.t.Helper()
	if got := l.wait(l.t, want.Type()); got != want {
		l.t.Fatalf("%+v, not %+v", got, want)
	}
}

func (h *heard) times() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.got)
}

func TestAPhraseIsWrittenDownUnderItsNumber(t *testing.T) {
	h := &heard{text: " go\nback\u202e "}
	l := session(t, h)
	said := join(hiss(200, 60), tone(600, 8000), hiss(200, 60))
	l.say(said)
	l.start(41, wire.ForChat)
	l.say(said)
	l.end()
	l.wants(wire.Heard{Phrase: 41})
	l.wants(wire.Transcript{Phrase: 41, Text: "go back"})
	if len(h.got) != 1 || len(h.got[0]) != len(said) {
		t.Fatal("not the sound between start and end")
	}
	l.end()
	l.start(7, wire.ForChat)
	l.say(hiss(1000, 60))
	l.end()
	l.wants(wire.Nothing{Phrase: 7})
	if h.times() != 1 || l.has("heard") {
		t.Fatal("silence was sent to the model")
	}
	l.start(41, wire.ForPhone)
	l.say(said)
	l.end()
	l.wants(wire.Transcript{Phrase: 41, Text: "go back"})
}

func TestAPhraseThatWasNotEndedIsForgotten(t *testing.T) {
	h := &heard{text: "x"}
	l := session(t, h)
	l.start(1, wire.ForChat)
	l.say(tone(2000, 8000))
	l.start(2, wire.ForChat)
	l.say(tone(400, 8000))
	l.end()
	l.wants(wire.Transcript{Phrase: 2, Text: "x"})
	if h.times() != 1 || len(h.got[0]) != 400*Rate/1000 {
		t.Fatal("sound of the phrase before went along")
	}
}

func TestAPhraseEndsAfterThirtySeconds(t *testing.T) {
	h := &heard{text: "long"}
	l := session(t, h)
	l.start(1, wire.ForChat)
	l.say(tone(31_000, 8000))
	l.wants(wire.Transcript{Phrase: 1, Text: "long"})
	l.end()
	if h.times() != 1 || len(h.got[0]) != MaxPhrase || l.has("heard") && l.has("error") {
		t.Fatal(h.times(), len(h.got[0]))
	}
}

func TestWhatMayNotBeWrittenDownIsThrownAway(t *testing.T) {
	h := &heard{text: "x"}
	l := session(t, h)
	l.start(3, wire.ForCall)
	l.wants(wire.Error{Phrase: 3, Code: wire.CodeConsent})
	l.say(tone(600, 8000))
	l.end()
	l.start(4, wire.ForChat)
	l.say(tone(600, 8000))
	l.end()
	l.wants(wire.Transcript{Phrase: 4, Text: "x"})
	if h.times() != 1 || l.has("error") || l.has("nothing") {
		t.Fatal("a phrase without consent went on")
	}
}

func TestCancelDropsTheAnswer(t *testing.T) {
	h := &heard{text: "type hello", block: make(chan struct{})}
	l := session(t, h)
	for n := range int64(2) {
		l.start(n+1, wire.ForChat)
		l.say(tone(600, 8000))
		l.end()
		l.wants(wire.Heard{Phrase: n + 1})
	}
	l.start(3, wire.ForChat)
	l.say(tone(600, 8000))
	l.Control([]byte(`{"type":"cancel"}`))
	l.end()
	close(h.block)
	l.start(4, wire.ForChat)
	l.say(tone(600, 8000))
	l.end()
	l.wants(wire.Transcript{Phrase: 4, Text: "type hello"})
	if l.has("transcript") || l.has("error") || l.has("nothing") {
		t.Fatal("a cancelled phrase was answered")
	}
}

func TestErrorsHaveCodes(t *testing.T) {
	h := &heard{err: ErrCloud}
	l := session(t, h)
	l.start(1, wire.ForChat)
	l.say(tone(600, 8000))
	l.end()
	l.wants(wire.Error{Phrase: 1, Code: wire.CodeCloud})
	for _, bad := range [][]byte{{1}, make([]byte, MaxMessage+2)} {
		l.Audio(bad)
		l.wants(wire.Error{Code: wire.CodeBadInput})
	}
	for _, bad := range []string{`{`, `{"type":"start","mode":"conversation"}`, `{"type":"start","phrase":1,"use":"mail"}`, `{"type":"jump"}`, `"` + string(make([]byte, 300)) + `"`} {
		l.Control([]byte(bad))
		l.wants(wire.Error{Code: wire.CodeBadInput})
	}
}

func TestAQueueThatIsFullSaysBusy(t *testing.T) {
	h := &heard{text: "x", block: make(chan struct{})}
	l := session(t, h)
	defer close(h.block)
	for n := range int64(wire.MaxWaiting + 2) {
		l.start(n+1, wire.ForChat)
		l.say(tone(400, 8000))
		l.end()
	}
	if m := l.wait(t, "error").(wire.Error); m.Code != wire.CodeBusy {
		t.Fatal(m)
	}
}

// early writes down while it hears, or fails at the end.
type early struct {
	heard
	fail    error
	refuses bool
	mu      sync.Mutex
	open    int
	samples int
}

type earlyPhrase struct {
	e       *early
	partial func(string)
	once    sync.Once
}

func (e *early) Begin(_ context.Context, partial func(string)) Phrase {
	if e.refuses {
		return nil
	}
	e.mu.Lock()
	e.open++
	e.mu.Unlock()
	return &earlyPhrase{e: e, partial: partial}
}

func (p *earlyPhrase) Audio(pcm []int16) {
	p.e.mu.Lock()
	p.e.samples += len(pcm)
	p.e.mu.Unlock()
	p.partial("so far\n")
}

func (p *earlyPhrase) End(context.Context) (string, error) { return "all of it", p.e.fail }

func (p *earlyPhrase) Close() {
	p.once.Do(func() {
		p.e.mu.Lock()
		p.e.open--
		p.e.mu.Unlock()
	})
}

func (e *early) left() (open, samples int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.open, e.samples
}

func TestWordsComeWhileSomebodySpeaks(t *testing.T) {
	said := tone(600, 8000)
	for name, c := range map[string]struct {
		e    *early
		want string
		live bool
	}{
		"live":             {&early{}, "all of it", true},
		"live that breaks": {&early{fail: ErrFailed, heard: heard{text: "whole"}}, "whole", true},
		"not now":          {&early{refuses: true, heard: heard{text: "whole"}}, "whole", false},
	} {
		t.Run(name, func(t *testing.T) {
			l := session(t, c.e)
			l.start(5, wire.ForChat)
			l.say(said)
			if c.live {
				l.wants(wire.Partial{Phrase: 5, Text: "so far"})
			}
			l.end()
			l.wants(wire.Transcript{Phrase: 5, Text: c.want})
			if open, n := c.e.left(); open != 0 || c.live && n != len(said) {
				t.Fatal(open, n)
			}
			l.start(6, wire.ForChat)
			l.say(said)
			l.start(7, wire.ForChat)
			l.Control([]byte(`{"type":"cancel"}`))
			if open, _ := c.e.left(); open != 0 {
				t.Fatal("a forgotten phrase is still listened to")
			}
			l.start(8, wire.ForChat)
			l.Close()
			if open, _ := c.e.left(); open != 0 {
				t.Fatal("a closed session still listens")
			}
		})
	}
}

func FuzzSessionInput(f *testing.F) {
	f.Add([]byte(`{"type":"start","phrase":1,"use":"chat"}`), []byte{1, 2, 3, 4})
	f.Fuzz(func(t *testing.T, control, sound []byte) {
		h := &heard{}
		s := NewSession(context.Background(), 300, func(wire.Use) (Transcriber, error) { return h, nil }, func(m wire.Message) {
			if _, err := wire.Encode(m); err != nil {
				t.Error(err)
			}
		})
		defer s.Close()
		s.Control(control)
		s.Audio(sound)
		s.Control([]byte(`{"type":"end"}`))
	})
}
