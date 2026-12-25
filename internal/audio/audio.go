package audio

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"slices"
)

var (
	ErrFormat  = errors.New("audio: unsupported format")
	ErrTooLong = errors.New("audio: too long")
)

const (
	SampleRate = 8000
	MaxPeaks   = 512
)

var (
	ulawTable [256]int16
	alawTable [256]int16
)

func init() {
	for i := range 256 {
		ulawTable[i] = ulawDecode(byte(i))
		alawTable[i] = alawDecode(byte(i))
	}
}

func ulawDecode(u byte) int16 {
	u = ^u
	sign := u & 0x80
	exp := (u >> 4) & 0x07
	mant := u & 0x0f
	v := ((int32(mant) << 3) + 0x84) << exp
	v -= 0x84
	if sign != 0 {
		return int16(-v)
	}
	return int16(v)
}

func alawDecode(a byte) int16 {
	a ^= 0x55
	sign := a & 0x80
	exp := (a >> 4) & 0x07
	mant := int32(a & 0x0f)
	var v int32
	if exp == 0 {
		v = (mant << 4) + 8
	} else {
		v = ((mant << 4) + 0x108) << (exp - 1)
	}
	if sign == 0 {
		return int16(-v)
	}
	return int16(v)
}

func PCMToUlaw(s int16) byte {
	const bias, clip = 0x84, 32635
	v := int32(s)
	sign := byte(0)
	if v < 0 {
		v, sign = -v, 0x80
	}
	v = min(v, clip) + bias
	exp := byte(7)
	for mask := int32(0x4000); v&mask == 0 && exp > 0; mask >>= 1 {
		exp--
	}
	mant := byte(v>>(exp+3)) & 0x0f
	return ^(sign | exp<<4 | mant)
}

func PCMToAlaw(s int16) byte {
	v := int32(s)
	sign := byte(0x80)
	if v < 0 {
		v, sign = -v-1, 0
	}
	v = min(v, 32767)
	var out byte
	if v < 256 {
		out = byte(v >> 4)
	} else {
		exp := byte(1)
		for t := v >> 8; t > 1 && exp < 7; t >>= 1 {
			exp++
		}
		out = exp<<4 | byte(v>>(exp+3))&0x0f
	}
	return (out | sign) ^ 0x55
}

type Codec string

const (
	PCMU Codec = "PCMU"
	PCMA Codec = "PCMA"
)

func Decode(c Codec, in []byte, out []int16) []int16 {
	t := &ulawTable
	if c == PCMA {
		t = &alawTable
	}
	for _, b := range in {
		out = append(out, t[b])
	}
	return out
}

func Encode(c Codec, in []int16, out []byte) []byte {
	enc := PCMToUlaw
	if c == PCMA {
		enc = PCMToAlaw
	}
	for _, s := range in {
		out = append(out, enc(s))
	}
	return out
}

func Convert(from, to Codec, frame []byte) []byte {
	out := make([]byte, len(frame))
	if from == to {
		copy(out, frame)
		return out
	}
	dec := &ulawTable
	enc := PCMToAlaw
	if from == PCMA {
		dec, enc = &alawTable, PCMToUlaw
	}
	for i, b := range frame {
		out[i] = enc(dec[b])
	}
	return out
}

func Silence(c Codec, n int) []byte {
	b := PCMToUlaw(0)
	if c == PCMA {
		b = PCMToAlaw(0)
	}
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}

func Mix(a, b []int16) []int16 {
	n := max(len(a), len(b))
	out := make([]int16, n)
	for i := range n {
		var s int32
		if i < len(a) {
			s += int32(a[i])
		}
		if i < len(b) {
			s += int32(b[i])
		}
		out[i] = int16(max(min(s, math.MaxInt16), math.MinInt16))
	}
	return out
}

func Tone(freq float64, samples int, amplitude float64, phase int) []int16 {
	out := make([]int16, samples)
	amp := max(min(amplitude, 1), 0) * math.MaxInt16
	for i := range out {
		out[i] = int16(amp * math.Sin(2*math.Pi*freq*float64(phase+i)/SampleRate))
	}
	return out
}

// peakSlices is how many slices each bar is made of, so that bars stay even whatever the length.
const peakSlices = 16

// Peaks keeps the loudest sample of equal slices and joins them in pairs when they run out.
type Peaks struct {
	max   []int16
	bars  int
	count int64
	per   int64
}

func NewPeaks(bars int) *Peaks {
	bars = max(min(bars, MaxPeaks), 1)
	return &Peaks{max: make([]int16, bars*peakSlices), bars: bars, per: 1}
}

func (p *Peaks) Add(samples []int16) {
	for _, s := range samples {
		if p.count == p.per*int64(len(p.max)) {
			half := len(p.max) / 2
			for i := range half {
				p.max[i] = max(p.max[2*i], p.max[2*i+1])
			}
			clear(p.max[half:])
			p.per *= 2
		}
		if s < 0 {
			s = -max(s, -math.MaxInt16)
		}
		i := p.count / p.per
		p.max[i] = max(p.max[i], s)
		p.count++
	}
}

func (p *Peaks) Values() []float64 {
	used := int((p.count + p.per - 1) / p.per)
	out := make([]float64, min(p.bars, used))
	for i := range out {
		loudest := slices.Max(p.max[i*used/len(out) : (i+1)*used/len(out)])
		out[i] = math.Round(float64(loudest)/math.MaxInt16*1000) / 1000
	}
	return out
}

// WAV writes PCM16. Samples and limits count every channel.
type WAV struct {
	w        io.WriteSeeker
	channels int
	samples  int64
	limit    int64
	err      error
	buf      []byte
}

const wavHeader = 44

func NewWAV(w io.WriteSeeker, maxSamples int64) (*WAV, error) {
	return newWAV(w, 1, maxSamples)
}

// NewStereoWAV takes samples of the left and the right side in turn.
func NewStereoWAV(w io.WriteSeeker, maxSamples int64) (*WAV, error) {
	return newWAV(w, 2, maxSamples)
}

func newWAV(w io.WriteSeeker, channels int, maxSamples int64) (*WAV, error) {
	v := &WAV{w: w, channels: channels, limit: maxSamples}
	if _, err := w.Write(header(channels, 0)); err != nil {
		return nil, err
	}
	return v, nil
}

func header(channels int, samples int64) []byte { return headerAt(SampleRate, channels, samples) }

func headerAt(rate, channels int, samples int64) []byte {
	data := uint32(samples * 2)
	h := make([]byte, wavHeader)
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], 36+data)
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1)
	binary.LittleEndian.PutUint16(h[22:], uint16(channels))
	binary.LittleEndian.PutUint32(h[24:], uint32(rate))
	binary.LittleEndian.PutUint32(h[28:], uint32(rate*2*channels))
	binary.LittleEndian.PutUint16(h[32:], uint16(2*channels))
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], data)
	return h
}

// Encoded is a whole mono WAV file of the samples.
func Encoded(samples []int16) []byte { return EncodedAt(SampleRate, samples) }

// EncodedAt is a whole mono WAV file of samples taken rate times a second.
func EncodedAt(rate int, samples []int16) []byte {
	out := headerAt(rate, 1, int64(len(samples)))
	for _, s := range samples {
		out = binary.LittleEndian.AppendUint16(out, uint16(s))
	}
	return out
}

func (v *WAV) Write(samples []int16) error {
	if v.err != nil {
		return v.err
	}
	if v.samples+int64(len(samples)) > v.limit {
		samples = samples[:max(v.limit-v.samples, 0)]
		v.err = ErrTooLong
	}
	v.buf = v.buf[:0]
	for _, s := range samples {
		v.buf = binary.LittleEndian.AppendUint16(v.buf, uint16(s))
	}
	if _, err := v.w.Write(v.buf); err != nil {
		v.err = err
		return err
	}
	v.samples += int64(len(samples))
	return v.err
}

func (v *WAV) Samples() int64 { return v.samples }

func (v *WAV) Close() error {
	if _, err := v.w.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if _, err := v.w.Write(header(v.channels, v.samples)); err != nil {
		return err
	}
	_, err := v.w.Seek(0, io.SeekEnd)
	return err
}

func checkHeader(h []byte, channels int) bool {
	return string(h[0:4]) == "RIFF" && string(h[8:16]) == "WAVEfmt " && binary.LittleEndian.Uint32(h[16:]) == 16 &&
		binary.LittleEndian.Uint16(h[20:]) == 1 && binary.LittleEndian.Uint16(h[22:]) == uint16(channels) &&
		binary.LittleEndian.Uint32(h[24:]) == SampleRate && binary.LittleEndian.Uint16(h[34:]) == 16 && string(h[36:40]) == "data"
}

func ReadWAV(r io.Reader, maxSamples int64) ([]int16, error) {
	h := make([]byte, wavHeader)
	if _, err := io.ReadFull(r, h); err != nil {
		return nil, ErrFormat
	}
	if !checkHeader(h, 1) {
		return nil, ErrFormat
	}
	n := int64(binary.LittleEndian.Uint32(h[40:]) / 2)
	if n > maxSamples {
		return nil, ErrTooLong
	}
	raw := make([]byte, n*2)
	if _, err := io.ReadFull(r, raw); err != nil {
		return nil, ErrFormat
	}
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(raw[i*2:]))
	}
	return out, nil
}
