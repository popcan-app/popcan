package audio

import (
	"encoding/binary"
	"errors"
	"testing"
)

func stereoWAV(rate int, frames [][2]int16) []byte {
	h := headerAt(rate, 2, int64(len(frames)*2))
	for _, f := range frames {
		h = binary.LittleEndian.AppendUint16(h, uint16(f[0]))
		h = binary.LittleEndian.AppendUint16(h, uint16(f[1]))
	}
	return h
}

func TestDecodeWAV(t *testing.T) {
	pcm, rate, err := DecodeWAV(EncodedAt(24000, []int16{1, -2, 3}), 10)
	if err != nil || rate != 24000 || len(pcm) != 3 || pcm[1] != -2 {
		t.Fatalf("mono: %v %d %v", pcm, rate, err)
	}
	pcm, rate, err = DecodeWAV(stereoWAV(16000, [][2]int16{{100, 300}, {-100, -300}}), 10)
	if err != nil || rate != 16000 || len(pcm) != 2 || pcm[0] != 200 || pcm[1] != -200 {
		t.Fatalf("stereo: %v %d %v", pcm, rate, err)
	}
	if _, _, err := DecodeWAV(EncodedAt(8000, make([]int16, 20)), 10); !errors.Is(err, ErrTooLong) {
		t.Fatalf("long: %v", err)
	}
	for _, b := range [][]byte{nil, []byte("RIFF0000WAVE"), []byte("ID3 not a wav")} {
		if _, _, err := DecodeWAV(b, 10); !errors.Is(err, ErrFormat) {
			t.Errorf("%q: %v", b, err)
		}
	}
	odd := EncodedAt(8000, []int16{5, 6})
	odd = append(odd[:36], append([]byte("LIST\x03\x00\x00\x00abc\x00"), odd[36:]...)...)
	if pcm, _, err := DecodeWAV(odd, 10); err != nil || len(pcm) != 2 || pcm[1] != 6 {
		t.Fatalf("skipped chunk: %v %v", pcm, err)
	}
}

func TestResample(t *testing.T) {
	in := make([]int16, 800)
	for i := range in {
		in[i] = int16(i)
	}
	if up := Resample(in, 8000, 16000); len(up) != 1600 || up[2] != 1 || up[3] != 1 {
		t.Fatalf("up: %d %v", len(up), up[:4])
	}
	if down := Resample(in, 48000, 16000); len(down) != 266 {
		t.Fatalf("down: %d", len(down))
	}
	if Resample(nil, 8000, 16000) != nil || Resample(in, 0, 8000) != nil {
		t.Fatal("empty")
	}
}

func FuzzDecodeWAV(f *testing.F) {
	f.Add(EncodedAt(16000, []int16{1, 2, 3}))
	f.Add(stereoWAV(48000, [][2]int16{{1, 2}}))
	f.Fuzz(func(t *testing.T, b []byte) {
		pcm, rate, err := DecodeWAV(b, 1000)
		if err == nil && (len(pcm) > 1000 || rate < 8000 || rate > 48000) {
			t.Fatalf("%d samples at %d", len(pcm), rate)
		}
	})
}
