package speech

import (
	"math"
	"testing"
)

func tone(ms int, amp float64) []int16 {
	n := ms * Rate / 1000
	out := make([]int16, n)
	for i := range out {
		// A voice is not even: the loudness rises and falls a few times a second.
		env := 0.6 + 0.4*math.Sin(2*math.Pi*4*float64(i)/Rate)
		out[i] = int16(amp * env * math.Sin(2*math.Pi*180*float64(i)/Rate))
	}
	return out
}

func hiss(ms int, amp float64) []int16 {
	n := ms * Rate / 1000
	out := make([]int16, n)
	x := uint32(7)
	for i := range out {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		out[i] = int16((float64(x%2000)/1000 - 1) * amp)
	}
	return out
}

func join(parts ...[]int16) []int16 {
	var out []int16
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestAPhraseEndsAfterThePause(t *testing.T) {
	e := Endpointer{EndMs: 700}
	r := e.Push(join(hiss(500, 60), tone(800, 8000), hiss(600, 60)))
	if !r.Started || len(r.Ended) != 0 || !e.Speaking() {
		t.Fatalf("a pause shorter than EndMs ended the phrase: %+v", r)
	}
	r = e.Push(hiss(200, 60))
	if len(r.Ended) != 1 || e.Speaking() {
		t.Fatalf("the phrase did not end after EndMs: %+v", r)
	}
	got := len(r.Ended[0]) * 1000 / Rate
	if got < 800+600 || got > preRollMs+800+800+frameMs {
		t.Fatalf("the phrase is %d ms", got)
	}
}

func TestSmallPiecesMakeTheSamePhrase(t *testing.T) {
	sound := join(hiss(400, 60), tone(600, 8000), hiss(900, 60))
	whole := Endpointer{EndMs: 500}
	a := whole.Push(sound)
	pieces := Endpointer{EndMs: 500}
	var b Result
	for i := 0; i < len(sound); i += 77 {
		r := pieces.Push(sound[i:min(i+77, len(sound))])
		b.Started = b.Started || r.Started
		b.Ended = append(b.Ended, r.Ended...)
	}
	if len(a.Ended) != 1 || len(b.Ended) != 1 || len(a.Ended[0]) != len(b.Ended[0]) || a.Started != b.Started {
		t.Fatalf("%d %d", len(a.Ended), len(b.Ended))
	}
}

func TestClicksAndRoomNoiseStartNothing(t *testing.T) {
	e := Endpointer{EndMs: 300}
	r := e.Push(join(hiss(1000, 200), tone(20, 9000), hiss(1000, 200)))
	if r.Started || len(r.Ended) != 0 {
		t.Fatalf("%+v", r)
	}
	e.Push(hiss(8000, 1500))
	if e.Speaking() {
		t.Fatal("a room that got louder for good keeps a phrase going")
	}
	if r = e.Push(join(hiss(2000, 1500), tone(40, 9000), hiss(1000, 1500))); len(r.Ended) != 0 {
		t.Fatal("a click in the louder room became a phrase")
	}
}

func TestALongPhraseIsCut(t *testing.T) {
	e := Endpointer{EndMs: 700}
	r := e.Push(tone(MaxPhrase*1000/Rate+500, 8000))
	if len(r.Ended) != 1 || len(r.Ended[0]) != MaxPhrase {
		t.Fatalf("%d", len(r.Ended))
	}
}

func TestResetForgetsThePhrase(t *testing.T) {
	e := Endpointer{EndMs: 300}
	e.Push(tone(500, 8000))
	e.Reset()
	if r := e.Push(hiss(1000, 60)); len(r.Ended) != 0 || e.Speaking() {
		t.Fatal("a reset phrase ended later")
	}
}

func TestHeard(t *testing.T) {
	if Heard(hiss(2000, 80)) || Heard(nil) || Heard(join(hiss(500, 80), tone(60, 8000), hiss(500, 80))) {
		t.Fatal("silence or a click counts as heard")
	}
	if !Heard(join(hiss(300, 80), tone(500, 6000), hiss(300, 80))) {
		t.Fatal("a word was not heard")
	}
}

func FuzzEndpointer(f *testing.F) {
	f.Add([]byte{0, 1, 2, 3}, uint16(700))
	f.Fuzz(func(t *testing.T, b []byte, end uint16) {
		e := Endpointer{EndMs: int(end % 2000)}
		pcm := make([]int16, len(b)/2)
		for i := range pcm {
			pcm[i] = int16(b[2*i]) | int16(b[2*i+1])<<8
		}
		for i := 0; i < 50; i++ {
			for _, p := range e.Push(pcm).Ended {
				if len(p) > MaxPhrase+FrameSamples {
					t.Fatal(len(p))
				}
			}
		}
	})
}
