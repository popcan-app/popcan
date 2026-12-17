package audio

import (
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func stereoFile(t *testing.T, left, right []int16) (*os.File, int64) {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "a.wav"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	w, err := NewStereoWAV(f, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	both := make([]int16, 0, 2*len(left))
	for i := range left {
		both = append(both, left[i], right[i])
	}
	if err := w.Write(both); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	st, _ := f.Stat()
	return f, st.Size()
}

func TestSoundKeepsTheSidesApart(t *testing.T) {
	left, right := Tone(300, 5000, 0.5, 0), Tone(700, 5000, 0.9, 3)
	f, size := stereoFile(t, left, right)
	s, err := Open(f, size)
	if err != nil || s.Channels != 2 || s.Frames != 5000 {
		t.Fatalf("%+v %v", s, err)
	}
	if l, err := s.Read(0, 100, 50); err != nil || !slices.Equal(l, left[100:150]) {
		t.Fatal("left", err)
	}
	if r, err := s.Read(1, 4990, 50); err != nil || !slices.Equal(r, right[4990:]) {
		t.Fatal("right at the end", err)
	}
	for _, at := range [][3]int64{{2, 0, 5}, {-1, 0, 5}, {0, 5000, 5}, {0, 1 << 40, 5}, {0, 0, 0}} {
		if got, err := s.Read(int(at[0]), at[1], at[2]); err != nil || len(got) != 0 {
			t.Errorf("%v: %d %v", at, len(got), err)
		}
	}
	levels, err := s.Levels(1)
	if err != nil || len(levels) != 32 || levels[0] < 10000 {
		t.Fatal(levels, err)
	}
	r, n := s.Mono()
	if n != wavHeader+2*5000 {
		t.Fatal(n)
	}
	want := Encoded(Mix(left, right))
	whole := make([]byte, n)
	if got, err := r.ReadAt(whole, 0); err != nil || int64(got) != n || !bytes.Equal(whole, want) {
		t.Fatal("mixed file differs", got, err)
	}
	for range 300 {
		off := rand.Int64N(n)
		p := make([]byte, 1+rand.IntN(300))
		got, err := r.ReadAt(p, off)
		if got != int(min(int64(len(p)), n-off)) || !bytes.Equal(p[:got], want[off:off+int64(got)]) || (got < len(p)) != errors.Is(err, io.EOF) {
			t.Fatal(off, len(p), got, err)
		}
	}
}

func TestOpenTrustsTheFileNotItsHeader(t *testing.T) {
	b := append(header(1, 1<<30), 1, 2, 3, 4, 5)
	s, err := Open(bytes.NewReader(b), int64(len(b)))
	if err != nil || s.Frames != 2 {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := Open(bytes.NewReader(b[:20]), 20); !errors.Is(err, ErrFormat) {
		t.Fatal(err)
	}
}

func FuzzOpen(f *testing.F) {
	f.Add(append(header(1, 2), 1, 2, 3, 4), int64(0))
	f.Add(append(header(2, 4), 1, 2, 3, 4, 5, 6, 7, 8), int64(3))
	f.Add([]byte("RIFF"), int64(44))
	f.Fuzz(func(t *testing.T, b []byte, at int64) {
		s, err := Open(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return
		}
		if s.Frames*int64(2*s.Channels) > int64(len(b)) {
			t.Fatal("longer than the file")
		}
		for ch := range s.Channels {
			if _, err := s.Levels(ch); err != nil {
				t.Fatal(err)
			}
			_, _ = s.Read(ch, at, 100)
		}
		r, n := s.Mono()
		p := make([]byte, 64)
		if got, _ := r.ReadAt(p, at); at >= 0 && at < n && got == 0 {
			t.Fatal("nothing read inside the file")
		}
	})
}

// voice is loud and quiet like syllables.
func voice(samples int) []int16 {
	out := Tone(220, samples, 0.4, 0)
	for i := range out {
		syllable := (i / 160) % 12
		out[i] = int16(int(out[i]) * []int{1, 4, 8, 10, 9, 6, 3, 2, 5, 9, 7, 2}[syllable] / 10)
	}
	return out
}

func levelsOf(parts ...[]int16) []int32 {
	b := Encoded(slices.Concat(parts...))
	s, _ := Open(bytes.NewReader(b), int64(len(b)))
	l, _ := s.Levels(0)
	return l
}

func noise(samples int, loud float64) []int16 {
	r := rand.New(rand.NewPCG(1, 2))
	out := make([]int16, samples)
	for i := range out {
		out[i] = int16(r.NormFloat64() * loud)
	}
	return out
}

func TestSpeech(t *testing.T) {
	const second = SampleRate
	quiet := func(n int) []int16 { return make([]int16, n) }
	beeps := slices.Concat(quiet(second), Tone(1000, second/2, 0.3, 0), quiet(second/2), Tone(1000, second/2, 0.3, 0), quiet(second))
	dual := Mix(Tone(440, 2*second, 0.2, 0), Tone(480, 2*second, 0.2, 0))
	dtmf := Mix(Tone(697, second/4, 0.2, 0), Tone(1209, second/4, 0.2, 0))
	for name, l := range map[string][]int32{
		"nothing": nil, "silence": levelsOf(quiet(5 * second)), "hiss": levelsOf(noise(5*second, 900)), "faint hiss": levelsOf(noise(5*second, 60)),
		"one tone": levelsOf(Tone(425, 5*second, 0.5, 0)), "beeps": levelsOf(beeps), "ringing": levelsOf(quiet(2*second), dual, quiet(4*second), dual),
		"a key": levelsOf(quiet(second), dtmf, quiet(second)), "a click": levelsOf(quiet(second), Tone(900, 400, 0.9, 0), quiet(second)),
		"a burst of hiss": levelsOf(quiet(second), noise(second, 2000), quiet(second)),
	} {
		if got := Speech(l); len(got) != 0 {
			t.Errorf("%s was taken for speech: %v", name, got)
		}
	}
	got := Speech(levelsOf(quiet(second), voice(second), quiet(second), voice(second/2), quiet(second)))
	if len(got) != 2 || got[0].From < 48 || got[0].From > 54 || got[0].To < 94 || got[1].From < 148 {
		t.Fatal(got)
	}
	if got := Speech(levelsOf(noise(second, 100), Mix(voice(second), noise(second, 100)), noise(second, 100))); len(got) == 0 {
		t.Fatal("a voice over a noisy line was missed")
	}
	hello := []int32{368, 1129, 4543, 6402, 6201, 5854, 5339, 4478, 4482, 4695, 6649, 6880, 6647, 6419, 6150, 6072, 4964, 3190, 1256, 291, 30, 9}
	if got := Speech(slices.Concat(make([]int32, 50), hello, make([]int32, 50))); len(got) != 1 {
		t.Fatal("a short hello of an even voice was missed", got)
	}
	if got := Speech(levelsOf(voice(5 * second))); len(got) != 1 || got[0].To-got[0].From < 240 {
		t.Fatal("somebody who never pauses was missed", got)
	}
	if got := Speech(levelsOf(quiet(second), voice(second/4), quiet(second))); len(got) != 1 {
		t.Fatal("a short word was missed", got)
	}
	if got := Speech(levelsOf(quiet(second), Tone(1000, second, 0.3, 0), voice(second), quiet(second))); len(got) != 1 {
		t.Fatal("a voice right after a beep was missed", got)
	}
}
