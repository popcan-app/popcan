package audio

import "encoding/binary"

// DecodeWAV reads a whole RIFF WAV file of 16-bit PCM at any rate from 8 to 48 kHz, one or two channels, as mono
// samples and their rate. Chunks other than fmt and data are skipped; data past the end of the file is not believed.
func DecodeWAV(b []byte, maxSamples int) ([]int16, int, error) {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, 0, ErrFormat
	}
	rate, channels := 0, 0
	for at := 12; at+8 <= len(b); {
		id, size := string(b[at:at+4]), int(binary.LittleEndian.Uint32(b[at+4:]))
		body := at + 8
		if size < 0 || size > len(b)-body {
			size = len(b) - body
		}
		switch id {
		case "fmt ":
			if size < 16 {
				return nil, 0, ErrFormat
			}
			f := b[body:]
			format, bits := binary.LittleEndian.Uint16(f), binary.LittleEndian.Uint16(f[14:])
			channels, rate = int(binary.LittleEndian.Uint16(f[2:])), int(binary.LittleEndian.Uint32(f[4:]))
			if (format != 1 && format != 0xfffe) || bits != 16 || channels < 1 || channels > 2 || rate < 8000 || rate > 48000 {
				return nil, 0, ErrFormat
			}
		case "data":
			if rate == 0 {
				return nil, 0, ErrFormat
			}
			frame := 2 * channels
			n := size / frame
			if n > maxSamples {
				return nil, 0, ErrTooLong
			}
			out := make([]int16, n)
			for i := range out {
				p := body + i*frame
				if channels == 1 {
					out[i] = int16(binary.LittleEndian.Uint16(b[p:]))
					continue
				}
				l, r := int32(int16(binary.LittleEndian.Uint16(b[p:]))), int32(int16(binary.LittleEndian.Uint16(b[p+2:])))
				out[i] = int16((l + r) / 2)
			}
			return out, rate, nil
		}
		at = body + size + size%2
	}
	return nil, 0, ErrFormat
}

// Resample turns mono samples taken from times a second into samples taken to times a second, by straight lines
// between neighbours after a short average when it goes down. It is for speech, not music.
func Resample(in []int16, from, to int) []int16 {
	if from <= 0 || to <= 0 || len(in) == 0 {
		return nil
	}
	if from == to {
		return append([]int16(nil), in...)
	}
	src := in
	if to < from {
		k := from / to
		if k > 1 {
			src = make([]int16, len(in))
			for i := range in {
				var sum int32
				n := int32(0)
				for j := max(i-k/2, 0); j <= min(i+k/2, len(in)-1); j++ {
					sum += int32(in[j])
					n++
				}
				src[i] = int16(sum / n)
			}
		}
	}
	n := int(int64(len(in)) * int64(to) / int64(from))
	out := make([]int16, n)
	for i := range out {
		pos := float64(i) * float64(from) / float64(to)
		j := int(pos)
		frac := pos - float64(j)
		a := float64(src[j])
		b := a
		if j+1 < len(src) {
			b = float64(src[j+1])
		}
		out[i] = int16(a + (b-a)*frac)
	}
	return out
}
