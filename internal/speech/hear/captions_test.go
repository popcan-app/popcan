package hear

import "testing"

func TestCaptionsListenWithoutAStart(t *testing.T) {
	h := &heard{text: "hello there"}
	o := &outbox{}
	s := NewCaptions(t.Context(), h, o.send)
	t.Cleanup(s.Close)
	o.wait(t, "ready")
	for _, f := range frames(join(hiss(500, 60), tone(500, 8000), hiss(700, 60))) {
		s.Audio(f)
	}
	o.wait(t, "speech")
	if m := o.wait(t, "transcript"); m.Text != "hello there" {
		t.Fatalf("%+v", m)
	}
}

func TestALongVoiceIsCutForCaptions(t *testing.T) {
	h := &heard{text: "on and on"}
	o := &outbox{}
	s := NewCaptions(t.Context(), h, o.send)
	t.Cleanup(s.Close)
	for _, f := range frames(join(hiss(500, 60), tone(CaptionMaxMs+3000, 8000))) {
		s.Audio(f)
	}
	o.wait(t, "transcript")
	h.mu.Lock()
	got := len(h.got[0])
	h.mu.Unlock()
	if got > CaptionMaxMs*Rate/1000 {
		t.Fatalf("a caption of %d samples", got)
	}
}
