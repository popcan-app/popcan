package audio

import (
	"bytes"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestG711RoundTrip(t *testing.T) {
	for i := range 256 {
		b := byte(i)
		if got := PCMToUlaw(ulawTable[b]); ulawTable[got] != ulawTable[b] {
			t.Errorf("ulaw %#x -> %#x", b, got)
		}
		if got := PCMToAlaw(alawTable[b]); got != b {
			t.Errorf("alaw %#x -> %#x", b, got)
		}
	}
}

func TestG711Error(t *testing.T) {
	for _, c := range []Codec{PCMU, PCMA} {
		for s := -32768; s <= 32767; s += 7 {
			in := []int16{int16(s)}
			out := Decode(c, Encode(c, in, nil), nil)
			diff := math.Abs(float64(out[0]) - float64(s))
			if diff > math.Max(40, math.Abs(float64(s))/14) {
				t.Fatalf("%s %d -> %d", c, s, out[0])
			}
		}
	}
}

func TestKnownValues(t *testing.T) {
	cases := []struct {
		codec Codec
		pcm   int16
		code  byte
	}{
		{PCMU, 0, 0xff},
		{PCMA, 0, 0xd5},
		{PCMU, 32767, 0x80},
		{PCMU, -32768, 0x00},
	}
	for _, c := range cases {
		if got := Encode(c.codec, []int16{c.pcm}, nil)[0]; got != c.code {
			t.Errorf("%s %d: %#x want %#x", c.codec, c.pcm, got, c.code)
		}
	}
	if !bytes.Equal(Silence(PCMU, 3), []byte{0xff, 0xff, 0xff}) {
		t.Error("ulaw silence")
	}
}

func TestConvert(t *testing.T) {
	tone := Tone(440, 160, 0.5, 0)
	u := Encode(PCMU, tone, nil)
	a := Convert(PCMU, PCMA, u)
	back := Decode(PCMA, a, nil)
	for i := range tone {
		if math.Abs(float64(back[i]-tone[i])) > 700 {
			t.Fatalf("sample %d: %d vs %d", i, back[i], tone[i])
		}
	}
	same := Convert(PCMU, PCMU, u)
	same[0] ^= 1
	if u[0] == same[0] {
		t.Error("convert must copy")
	}
}

func TestMixClips(t *testing.T) {
	got := Mix([]int16{30000, -30000, 5}, []int16{30000, -30000})
	if got[0] != math.MaxInt16 || got[1] != math.MinInt16 || got[2] != 5 {
		t.Fatal(got)
	}
}

func TestPeaksSpreadOverTheRealLength(t *testing.T) {
	const bars = 96
	for _, n := range []int{bars, 1000, 8 * SampleRate, 13*SampleRate + 7, 600 * SampleRate} {
		p := NewPeaks(bars)
		pcm := make([]int16, n)
		for i := n / 2; i < n; i++ {
			pcm[i] = -32768
		}
		for len(pcm) > 0 {
			k := min(160, len(pcm))
			p.Add(pcm[:k])
			pcm = pcm[k:]
		}
		got := p.Values()
		if len(got) != bars {
			t.Fatalf("%d samples: %d bars", n, len(got))
		}
		for i, v := range got {
			if i < bars/2-1 && v != 0 || i > bars/2 && v != 1 {
				t.Fatalf("%d samples: bar %d is %v", n, i, v)
			}
		}
	}
	if NewPeaks(bars).Values() == nil || len(NewPeaks(bars).Values()) != 0 {
		t.Fatal("bars of nothing")
	}
	few := NewPeaks(bars)
	few.Add([]int16{0, 5})
	if len(few.Values()) != 2 {
		t.Fatal(few.Values())
	}
	if NewPeaks(1<<20).bars != MaxPeaks {
		t.Fatal("bars not capped")
	}
}

func TestWAV(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "a.wav"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	w, err := NewWAV(f, 300)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Write(Tone(440, 200, 0.3, 0)); err != nil {
		t.Fatal(err)
	}
	if err := w.Write(make([]int16, 200)); !errors.Is(err, ErrTooLong) {
		t.Fatalf("limit: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	got, err := ReadWAV(f, 1000)
	if err != nil || len(got) != 300 {
		t.Fatalf("%d %v", len(got), err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadWAV(f, 10); !errors.Is(err, ErrTooLong) {
		t.Fatal(err)
	}
}

func TestReadWAVRejects(t *testing.T) {
	good := header(1, 4)
	cases := map[string][]byte{
		"empty":     nil,
		"short":     good[:20],
		"stereo":    func() []byte { b := bytes.Clone(good); b[22] = 2; return b }(),
		"rate":      func() []byte { b := bytes.Clone(good); b[24] = 0x44; return b }(),
		"truncated": good,
	}
	for name, b := range cases {
		if _, err := ReadWAV(bytes.NewReader(b), 100); !errors.Is(err, ErrFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzReadWAV(f *testing.F) {
	f.Add(append(header(1, 2), 1, 2, 3, 4))
	f.Add([]byte("RIFF"))
	f.Fuzz(func(t *testing.T, b []byte) {
		s, err := ReadWAV(bytes.NewReader(b), 1000)
		if err == nil && len(s) > 1000 {
			t.Fatal("cap ignored")
		}
	})
}
