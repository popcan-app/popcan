package speech

import (
	"context"
	"encoding/binary"
	"sync"
	"testing"
	"time"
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

type outbox struct {
	mu  sync.Mutex
	out []Out
}

func (o *outbox) send(m Out) {
	o.mu.Lock()
	o.out = append(o.out, m)
	o.mu.Unlock()
}

func (o *outbox) wait(t *testing.T, typ string) Out {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		o.mu.Lock()
		for i, m := range o.out {
			if m.Type == typ {
				o.out = append(o.out[:i:i], o.out[i+1:]...)
				o.mu.Unlock()
				return m
			}
		}
		o.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no %q", typ)
	return Out{}
}

func (o *outbox) has(typ string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, m := range o.out {
		if m.Type == typ {
			return true
		}
	}
	return false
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

func session(t *testing.T, h *heard) (*Session, *outbox) {
	t.Helper()
	o := &outbox{}
	s := NewSession(t.Context(), h, 500, o.send)
	t.Cleanup(s.Close)
	if r := o.wait(t, "ready"); r.Rate != Rate || r.EndOfSpeechMs != 500 {
		t.Fatalf("%+v", r)
	}
	return s, o
}

func TestPushToTalkSendsWhatWasSaid(t *testing.T) {
	h := &heard{text: " go back "}
	s, o := session(t, h)
	said := join(hiss(200, 60), tone(600, 8000), hiss(200, 60))
	for _, f := range frames(said) {
		s.Audio(f)
	}
	if len(h.got) != 0 {
		t.Fatal("sound before start was kept")
	}
	s.Control([]byte(`{"type":"start","mode":"pushToTalk"}`))
	for _, f := range frames(said) {
		s.Audio(f)
	}
	s.Control([]byte(`{"type":"end"}`))
	if m := o.wait(t, "heard"); m.ID != 1 {
		t.Fatal(m)
	}
	if m := o.wait(t, "transcript"); m.Text != "go back" || m.ID != 1 {
		t.Fatalf("%+v", m)
	}
	if len(h.got) != 1 || len(h.got[0]) != len(said) {
		t.Fatal("the whole recording was not sent")
	}
	s.Control([]byte(`{"type":"start","mode":"pushToTalk"}`))
	for _, f := range frames(hiss(1000, 60)) {
		s.Audio(f)
	}
	s.Control([]byte(`{"type":"end"}`))
	if m := o.wait(t, "nothing"); m.ID != 2 {
		t.Fatal(m)
	}
	if len(h.got) != 1 {
		t.Fatal("silence was sent to the model")
	}
}

func TestConversationFindsThePhrases(t *testing.T) {
	h := &heard{text: "scroll down"}
	s, o := session(t, h)
	s.Control([]byte(`{"type":"start","mode":"conversation"}`))
	for _, f := range frames(join(hiss(500, 60), tone(500, 8000), hiss(800, 60), tone(400, 8000), hiss(800, 60))) {
		s.Audio(f)
	}
	o.wait(t, "speech")
	o.wait(t, "speech")
	o.wait(t, "transcript")
	o.wait(t, "transcript")
	if len(h.got) != 2 {
		t.Fatal(len(h.got))
	}
	s.Control([]byte(`{"type":"end"}`))
	for _, f := range frames(tone(800, 8000)) {
		s.Audio(f)
	}
	time.Sleep(20 * time.Millisecond)
	if o.has("speech") {
		t.Fatal("it listened after end")
	}
}

func TestCancelDropsTheAnswer(t *testing.T) {
	h := &heard{text: "type hello", block: make(chan struct{})}
	s, o := session(t, h)
	s.Control([]byte(`{"type":"start","mode":"pushToTalk"}`))
	for _, f := range frames(tone(600, 8000)) {
		s.Audio(f)
	}
	s.Control([]byte(`{"type":"end"}`))
	o.wait(t, "heard")
	s.Control([]byte(`{"type":"cancel"}`))
	close(h.block)
	time.Sleep(50 * time.Millisecond)
	if o.has("transcript") || o.has("error") {
		t.Fatal("a cancelled phrase was answered")
	}
}

func TestErrorsHaveCodes(t *testing.T) {
	h := &heard{err: ErrCloud}
	s, o := session(t, h)
	s.Control([]byte(`{"type":"start","mode":"pushToTalk"}`))
	for _, f := range frames(tone(600, 8000)) {
		s.Audio(f)
	}
	s.Control([]byte(`{"type":"end"}`))
	if m := o.wait(t, "error"); m.Code != "cloud" || m.ID != 1 {
		t.Fatalf("%+v", m)
	}
	for _, bad := range [][]byte{{1}, make([]byte, MaxMessage+2)} {
		s.Audio(bad)
		if m := o.wait(t, "error"); m.Code != "bad_input" {
			t.Fatal(m)
		}
	}
	for _, bad := range []string{`{`, `{"type":"start","mode":"always"}`, `{"type":"jump"}`, `"` + string(make([]byte, 300)) + `"`} {
		s.Control([]byte(bad))
		if m := o.wait(t, "error"); m.Code != "bad_input" {
			t.Fatal(m)
		}
	}
}

func TestAQueueThatIsFullSaysBusy(t *testing.T) {
	h := &heard{text: "x", block: make(chan struct{})}
	s, o := session(t, h)
	defer close(h.block)
	for range queued + 2 {
		s.Control([]byte(`{"type":"start","mode":"pushToTalk"}`))
		for _, f := range frames(tone(400, 8000)) {
			s.Audio(f)
		}
		s.Control([]byte(`{"type":"end"}`))
	}
	if m := o.wait(t, "error"); m.Code != "busy" {
		t.Fatal(m)
	}
}

func FuzzSessionInput(f *testing.F) {
	f.Add([]byte(`{"type":"start","mode":"conversation"}`), []byte{1, 2, 3, 4})
	f.Fuzz(func(t *testing.T, control, sound []byte) {
		s := NewSession(context.Background(), &heard{}, 300, func(Out) {})
		defer s.Close()
		s.Control(control)
		s.Audio(sound)
		s.Control([]byte(`{"type":"end"}`))
	})
}
